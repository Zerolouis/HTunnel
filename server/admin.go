package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	bolt "go.etcd.io/bbolt"
	"golang.org/x/crypto/ssh"
	"golang.org/x/time/rate"
)

//go:embed webdist
var webUI embed.FS

type measuredWriter struct {
	io.Writer
	total  *atomic.Uint64
	meter  *flowMeter
	upload bool
}

func (w measuredWriter) Write(b []byte) (int, error) {
	n, e := w.Writer.Write(b)
	if n > 0 {
		w.total.Add(uint64(n))
		w.meter.count(w.upload, n)
	}
	return n, e
}

type event struct {
	Time   int64  `json:"time"`
	Kind   string `json:"kind"`
	Actor  string `json:"actor"`
	Text   string `json:"text"`
	Detail string `json:"detail"`
}
type sample struct {
	Time int64   `json:"time"`
	Rx   float64 `json:"rx"`
	Tx   float64 `json:"tx"`
}
type adminPanel struct {
	regions            []byte
	host               *serviceHost
	public, pin, token string
	start              time.Time
	limiter            *rate.Limiter
	rx, tx             atomic.Uint64
	mu                 sync.Mutex
	history            []sample
	events             []event
	last               map[string]int64
	// Protected by host.lock, not mu.
	nextFlow uint64
	recent   []connectionRow
}

func (p *adminPanel) log(kind, actor, text, detail string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now().Unix()
	if kind == "online" || kind == "offline" {
		p.last[detail] = now
	}
	p.events = append(p.events, event{now, kind, actor, text, detail})
	if len(p.events) > 250 {
		p.events = p.events[1:]
	}
}
func (p *adminPanel) measure() {
	last := p.start
	var rx, tx uint64
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for t := range ticker.C {
		p.host.lock.Lock()
		now := time.Now()
		for _, stream := range p.host.streams {
			if stream.meter != nil {
				stream.meter.sample(now)
			}
		}
		p.host.lock.Unlock()
		a, b := p.rx.Load(), p.tx.Load()
		elapsed := t.Sub(last).Seconds()
		p.mu.Lock()
		p.history = append(p.history, sample{t.Unix(), float64(a-rx) / elapsed, float64(b-tx) / elapsed})
		if len(p.history) > 1800 {
			p.history = p.history[1:]
		}
		p.mu.Unlock()
		rx, tx, last = a, b, t
	}
}
func adminTarget(target string) bool {
	addr, err := netip.ParseAddrPort(os.Getenv("HTUNNEL_ADMIN"))
	dest, err2 := netip.ParseAddrPort(target)
	return err == nil && err2 == nil && addr == dest
}

func (s *serviceHost) startPanel(signer ssh.Signer) error {
	addr := os.Getenv("HTUNNEL_ADMIN")
	if addr == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" || !validAddr(addr) {
		return errors.New("HTUNNEL_ADMIN requires 127.0.0.1:port")
	}
	for _, service := range s.cfg.Load().Services {
		if adminTarget(service.Target) {
			return errors.New("cannot forward admin port")
		}
	}
	assets, err := fs.Sub(webUI, "webdist/build")
	if err != nil {
		return err
	}
	if _, err = fs.Stat(assets, "index.html"); err != nil {
		return errors.New("admin UI missing: run npm ci and npm run build in server/admin before go build")
	}
	fi, err := os.Lstat("admin.token")
	if err != nil || !fi.Mode().IsRegular() || (runtime.GOOS != "windows" && fi.Mode().Perm()&0077 != 0) || fi.Size() > 128 {
		return errors.New("admin.token missing or not private (0600)")
	}
	raw, err := os.ReadFile("admin.token")
	if err != nil {
		return err
	}
	token := strings.TrimSpace(string(raw))
	if !tokenPattern.MatchString(token) {
		return errors.New("admin.token must contain a 32-byte base64url key")
	}
	listener, err := net.Listen("tcp4", addr)
	if err != nil {
		return err
	}
	p := &adminPanel{host: s, public: os.Getenv("HTUNNEL_PUBLIC_ADDR"), pin: digest(signer.PublicKey().Marshal()), token: token, start: time.Now(), limiter: rate.NewLimiter(1, 8), last: make(map[string]int64)}
	p.regions, err = loadRegions("ip2region_v4.xdb")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("offline IP region lookup disabled: %v", err)
	}
	s.panel = p
	p.log("system", "系统", "隧道服务已启动", "")
	server := &http.Server{Handler: p.handler(http.FileServerFS(assets)), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	go p.measure()
	go func() {
		if e := server.Serve(listener); e != nil && !errors.Is(e, http.ErrServerClosed) {
			log.Print("admin listener stopped: ", e)
		}
	}()
	return nil
}
func fail(w http.ResponseWriter, status int, reason string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": reason})
}
func (p *adminPanel) handler(files http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		host, _, err := net.SplitHostPort(r.Host)
		origin := r.Header.Get("Origin")
		if err != nil || (host != "127.0.0.1" && host != "localhost") || (origin != "" && origin != "http://"+r.Host) {
			fail(w, 403, "只允许本机同源访问")
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			if r.URL.Path != "/" && !strings.HasPrefix(r.URL.Path, "/assets/") {
				http.NotFound(w, r)
				return
			}
			files.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+p.token)) != 1 {
			if !p.limiter.Allow() {
				fail(w, 429, "尝试过于频繁，请稍后重试")
				return
			}
			fail(w, 401, "管理密钥不正确")
			return
		}
		if r.Method == "GET" && r.URL.Path == "/api/connections" {
			_ = json.NewEncoder(w).Encode(p.connections())
			return
		}
		if r.Method == "GET" && r.URL.Path == "/api/state" {
			state, err := p.snapshot()
			if err != nil {
				fail(w, 503, "读取设备库失败，请稍后重试")
				return
			}
			_ = json.NewEncoder(w).Encode(state)
			return
		}
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			fail(w, 405, "不支持的操作")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 256*1024)
		p.mutate(w, r)
	})
}

type adminDevice struct {
	Group     string `json:"group"`
	ID        string `json:"id"`
	GroupName string `json:"groupName"`
	Label     string `json:"label"`
	Revoked   bool   `json:"revoked"`
	Sessions  int    `json:"sessions"`
	Last      int64  `json:"last"`
}
type adminService struct {
	Service
	TargetAddr  string `json:"target"`
	Connections int    `json:"connections"`
}

func (p *adminPanel) snapshot() (map[string]any, error) {
	h := p.host
	online := map[string]int{}
	active := map[string]int{}
	h.lock.Lock()
	c := h.cfg.Load()
	for _, d := range h.sessions {
		online[d.ID]++
	}
	for _, stream := range h.streams {
		active[stream.service.ID]++
	}
	n := len(h.sessions)
	h.lock.Unlock()
	devices := []adminDevice{}
	links := map[string]linkInfo{}

	err := c.State.transaction(false, func(tx *bolt.Tx) error {
		for _, group := range c.Groups {
			if l, e := readGroupLink(tx, group.ID); e == nil {
				links[group.ID] = l.linkInfo
			}
		}
		if b := tx.Bucket([]byte("devices")); b != nil {
			if e := b.ForEach(func(k, v []byte) error {
				var d Device
				if err := json.Unmarshal(v, &d); err != nil {
					return err
				}
				if _, ok := c.group(d.Group); !ok {
					return nil
				}
				devices = append(devices, adminDevice{d.Group, d.ID, c.owner(d), d.Label, d.Revoked, online[d.ID], 0})
				return nil
			}); e != nil {
				return e
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	services := []adminService{}
	for _, v := range c.Services {
		services = append(services, adminService{v, v.Target, active[v.ID]})
	}
	p.mu.Lock()
	history := slices.Clone(p.history)
	events := slices.Clone(p.events)
	for i := range devices {
		devices[i].Last = p.last[devices[i].ID]
	}
	p.mu.Unlock()
	slices.Reverse(events)
	groups := append([]PermissionGroup{}, c.Groups...)
	return map[string]any{"revision": c.Revision, "public": p.public, "listen": c.Listen, "started": p.start.Unix(), "now": time.Now().Unix(), "services": services, "groups": groups, "links": links, "devices": devices, "sessions": n, "rx": p.rx.Load(), "tx": p.tx.Load(), "history": history, "events": events, "mbps": c.Limits.Mbps, "maxSessions": c.Limits.Sessions, "maxChannels": c.Limits.Channels, "maxUDP": c.Limits.UDP}, nil
}

func readBody(r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && dec.Decode(new(any)) == io.EOF
}
func (p *adminPanel) mutate(w http.ResponseWriter, r *http.Request) {
	h := p.host
	h.policyLock.Lock()
	defer h.policyLock.Unlock()
	c := h.cfg.Load()
	current, err := loadConfig()
	if err != nil || current.Revision != c.Revision || r.Header.Get("If-Match") != c.Revision {
		fail(w, 409, "配置已变更或未能加载，请刷新后重试")
		return
	}
	result := map[string]string{"message": "已完成"}
	switch r.URL.Path {
	case "/api/group":
		var in struct {
			PermissionGroup
			TTL int64 `json:"ttlSeconds"`
		}
		if !readBody(r, &in) || in.ID != "" && in.TTL != 0 {
			fail(w, 400, "请检查权限组参数")
			return
		}
		if err := c.saveGroup(in.PermissionGroup, in.TTL); err != nil {
			fail(w, 400, err.Error())
			return
		}
		h.refreshLocked()
		action := "已更新权限组"
		if in.ID == "" {
			action = "已创建权限组"
		} else if !in.Enabled {
			action = "已停用权限组"
		}
		p.log("group", "管理员", action, in.Name)
	case "/api/group-reset", "/api/group-expiry":
		var in struct {
			ID      string
			Version string
			TTL     *int64 `json:"ttlSeconds"`
		}
		if !readBody(r, &in) || in.TTL == nil || in.Version == "" {
			fail(w, 400, "请指定链接版本和有效期")
			return
		}
		reset := r.URL.Path == "/api/group-reset"
		if err := c.changeLink(in.ID, in.Version, *in.TTL, reset); err != nil {
			if errors.Is(err, errLinkChanged) {
				fail(w, 409, err.Error())
			} else if errors.Is(err, errLinkMissing) || errors.Is(err, errLinkExpired) || errors.Is(err, errLinkRange) {
				fail(w, 400, err.Error())
			} else {
				fail(w, 400, "无法更新链接，请检查权限组和设备库")
			}
			return
		}
		group, _ := c.group(in.ID)
		action := "已修改链接有效期"
		if reset {
			action = "已重置导入链接"
		}
		p.log("group", "管理员", action, group.Name)
	case "/api/group-export":
		var in struct {
			ID     string
			Format string
		}
		if !readBody(r, &in) || (in.Format != "" && in.Format != "v1" && in.Format != "v2") {
			fail(w, 400, "请选择权限组和有效格式")
			return
		}
		link, err := p.shareLink(c, in.ID)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		result["link"] = encodeLink(link, in.Format)
		group, _ := c.group(in.ID)
		p.log("group", "管理员", "已导出配置文件", group.Name)
	case "/api/policy":
		var in struct {
			Services []adminService `json:"services"`
			Mbps     int            `json:"mbps"`
			Sessions int            `json:"maxSessions"`
		}
		if !readBody(r, &in) || in.Services == nil {
			fail(w, 400, "请检查配置字段")
			return
		}
		next := *c

		next.Services = []Service{}
		next.Limits.Mbps = in.Mbps
		next.Limits.Sessions = in.Sessions
		for _, x := range in.Services {
			v := x.Service
			v.Target = x.TargetAddr

			if adminTarget(v.Target) {
				fail(w, 400, "不能转发管理端口")
				return
			}
			next.Services = append(next.Services, v)
		}
		if err := next.checkGroups(); err != nil {
			fail(w, 400, err.Error())
			return
		}
		if err := savePolicy(&next); err != nil {
			fail(w, 400, err.Error())
			return
		}
		h.refreshLocked()
		p.log("policy", "管理员", "已更新访问配置", fmt.Sprintf("%d 项应用 · %d 个权限组", len(next.Services), len(next.Groups)))
	case "/api/revoke":
		var in struct {
			ID string `json:"id"`
		}
		if !readBody(r, &in) || in.ID == "" {
			fail(w, 400, "缺少记录编号")
			return
		}
		if c.State.revoke(in.ID) != nil {
			fail(w, 409, "无法撤销此设备")
			return
		}
		p.log("device", "管理员", "已撤销设备", in.ID)
		h.refreshLocked()
	default:
		fail(w, 404, "未知操作")
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}
