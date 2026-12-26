package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"golang.org/x/crypto/ssh"
	"golang.org/x/time/rate"
	"io"
	"log"
	"net"
	"net/netip"

	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const suffix = "@htunnel.example"

type serviceHost struct {
	policyLock  sync.Mutex
	panel       *adminPanel
	cfg         atomic.Pointer[Config]
	sessions    map[*ssh.ServerConn]Device
	streams     map[net.Conn]streamAccess
	lastWarning bool
	udp         map[string]int
	lock        sync.Mutex
	bulk        *rate.Limiter
}

func newHost(c *Config) *serviceHost {
	s := &serviceHost{sessions: map[*ssh.ServerConn]Device{}, streams: map[net.Conn]streamAccess{}, udp: map[string]int{}, bulk: rate.NewLimiter(rate.Limit(c.Limits.Mbps*125000), 65536)}
	s.cfg.Store(c)
	return s
}
func (s *serviceHost) add(conn *ssh.ServerConn, d Device) bool {
	s.lock.Lock()
	defer s.lock.Unlock()
	c := s.cfg.Load()
	if !c.permits(d) {
		return false
	}
	n := 0
	for _, dev := range s.sessions {
		if dev.ID == d.ID {
			n++
		}
	}
	if n >= c.Limits.Sessions || len(s.sessions) >= 128 {
		return false
	}
	s.sessions[conn] = d
	if s.panel != nil {
		s.panel.log("online", c.owner(d), "设备已连接", d.ID)
	}
	return true
}
func (s *serviceHost) remove(conn *ssh.ServerConn) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.panel != nil {
		d := s.sessions[conn]
		s.panel.log("offline", s.cfg.Load().owner(d), "连接已关闭", d.ID)
	}
	delete(s.sessions, conn)
	for raw, a := range s.streams {
		if a.conn == conn {
			raw.Close()
			s.finishLocked(raw, "session")
		}
	}
}

// Re-evaluate active devices even when only the local device database changes.
func (s *serviceHost) refresh() {
	s.policyLock.Lock()
	defer s.policyLock.Unlock()
	s.refreshLocked()
}

func (s *serviceHost) refreshLocked() {
	old := s.cfg.Load()
	next, e := loadConfig()
	if e != nil || !reloadable(old, next) {
		if !s.lastWarning {
			log.Print("configuration rejected or restart required; retaining previous snapshot")
			if s.panel != nil {
				s.panel.log("warning", "系统", "配置未生效，请检查文件或重启服务", "")
			}
		}
		s.lastWarning = true
		next = old
	} else {
		s.lastWarning = false
	}
	s.lock.Lock()
	if next.Revision != old.Revision {
		if next.Limits.Mbps != old.Limits.Mbps {
			s.bulk.SetLimit(rate.Limit(next.Limits.Mbps * 125000))
		}
		s.cfg.Store(next)
		for raw, access := range s.streams {
			if !access.permitted(next, s.sessions[access.conn]) {
				raw.Close()
				s.finishLocked(raw, "policy")
			}
		}
		log.Print("updated access policy")
	}
	snapshot := make(map[*ssh.ServerConn]Device, len(s.sessions))
	for conn, d := range s.sessions {
		snapshot[conn] = d
	}
	s.lock.Unlock()
	if len(snapshot) == 0 {
		return
	}
	active := map[string]bool{}
	e = next.State.active(snapshot, active)
	if e != nil {
		log.Print("cannot read device state")
		clear(active)
	}
	for conn, d := range snapshot {
		if !active[d.ID] || !next.permits(d) {
			conn.Close()
		}
	}
}
func (s *serviceHost) settings(signer ssh.Signer) *ssh.ServerConfig {
	cfg := &ssh.ServerConfig{MaxAuthTries: 3, ServerVersion: "SSH-2.0-HTunnel_0.2"}
	cfg.PasswordCallback = func(meta ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if meta.User() != "enroll" || len(pw) != 43 {
			return nil, denied
		}
		hash := digest(pw)
		c := s.cfg.Load()
		if err := c.State.transaction(false, func(tx *bolt.Tx) error { _, err := c.registrationGroup(tx, hash); return err }); err != nil {
			return nil, denied
		}
		return &ssh.Permissions{Extensions: map[string]string{"linkHash": hash}}, nil
	}
	cfg.PublicKeyCallback = func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if key.Type() != ssh.KeyAlgoED25519 || len(meta.User()) > 64 || meta.User() == "enroll" {
			return nil, denied
		}
		c := s.cfg.Load()
		d, e := c.State.device(meta.User())
		if e != nil || !c.permits(d) || d.Public != b64.EncodeToString(key.Marshal()) {
			return nil, denied
		}
		return &ssh.Permissions{Extensions: map[string]string{"device": d.ID}}, nil
	}
	cfg.Ciphers = []string{"aes128-gcm@openssh.com", "chacha20-poly1305@openssh.com", "aes256-gcm@openssh.com"}
	cfg.AddHostKey(signer)
	return cfg
}

type request struct {
	Version int    `json:"v"`
	Label   string `json:"label"`
	Key     string `json:"publicKey"`
	Lane    string `json:"lane"`
	Nonce   string `json:"nonce"`
}
type frame struct{ Text string }

func decode(r *ssh.Request) (v request, ok bool) {
	var msg frame
	if !r.WantReply || len(r.Payload) > 4100 || ssh.Unmarshal(r.Payload, &msg) != nil || !utf8.ValidString(msg.Text) {
		return
	}
	dec := json.NewDecoder(bytes.NewBufferString(msg.Text))
	dec.DisallowUnknownFields()
	if dec.Decode(&v) != nil || dec.Decode(new(any)) != io.EOF || v.Version != 1 {
		return
	}
	return v, true
}
func reply(r *ssh.Request, value any, limit int) bool {
	data, e := json.Marshal(value)
	if e != nil || len(data) > limit {
		r.Reply(false, nil)
		return false
	}
	return r.Reply(true, ssh.Marshal(&frame{string(data)})) == nil
}
func (s *serviceHost) enroll(id string, r *ssh.Request) {
	v, ok := decode(r)
	if !ok || r.Type != "register"+suffix {
		r.Reply(false, nil)
		return
	}
	s.policyLock.Lock()
	defer s.policyLock.Unlock()
	c := s.cfg.Load()
	d, e := c.State.redeem(id, v.Label, v.Key, c)
	if e != nil {
		r.Reply(false, nil)
		return
	}
	if s.panel != nil {
		s.panel.log("device", c.owner(d), "设备已登记", d.ID)
	}
	reply(r, map[string]any{"deviceId": d.ID}, 4096)
}

// Only the numeric backend port is disclosed, never the internal target address.
func manifestServices(c *Config, d Device) []manifestService {
	out := []manifestService{}
	for _, v := range c.visible(d) {
		addr, _ := netip.ParseAddrPort(v.Target)
		out = append(out, manifestService{v, addr.Port()})
	}
	return out
}

type manifestService struct {
	Service
	SourcePort uint16 `json:"sourcePort"`
}

func (s *serviceHost) handle(raw net.Conn, settings *ssh.ServerConfig, release func()) {
	defer raw.Close()
	limits := s.cfg.Load().Limits
	raw.SetDeadline(time.Now().Add(limits.Handshake))
	conn, opens, reqs, e := ssh.NewServerConn(raw, settings)
	release()
	if e != nil {
		return
	}
	defer conn.Close()
	raw.SetDeadline(time.Now().Add(15 * time.Second))
	if id := conn.Permissions.Extensions["linkHash"]; id != "" {
		select {
		case r, ok := <-reqs:
			if ok {
				s.enroll(id, r)
			}
		case ch, ok := <-opens:
			if ok {
				ch.Reject(ssh.Prohibited, "register only")
			}
		}
		return
	}
	d, e := s.cfg.Load().State.device(conn.Permissions.Extensions["device"])
	if e != nil || !s.add(conn, d) {
		return
	}
	defer s.remove(conn)
	lane := ""
	slots := make(chan struct{}, limits.Channels)
	ctl := rate.NewLimiter(4, 8)
	for {
		select {
		case r, ok := <-reqs:
			if !ok {
				return
			}
			if !ctl.Allow() {
				return
			}
			v, good := decode(r)
			if !good {
				r.Reply(false, nil)
				continue
			}
			c := s.cfg.Load()
			switch {
			case r.Type == "manifest"+suffix && slices.Contains([]string{"game", "voice", "bulk"}, v.Lane) && (lane == "" || lane == v.Lane):
				if !reply(r, map[string]any{"schemaVersion": 1, "revision": c.Revision, "clusterName": "HTunnel", "services": manifestServices(c, d)}, 24576) {
					return
				}
				lane = v.Lane
			case r.Type == "ping"+suffix && lane != "" && len(v.Nonce) <= 64:
				if !reply(r, map[string]string{"nonce": v.Nonce, "revision": c.Revision}, 4096) {
					return
				}
			default:
				r.Reply(false, nil)
				continue
			}
			raw.SetDeadline(time.Now().Add(50 * time.Second))
		case ch, ok := <-opens:
			if !ok {
				return
			}
			x, ok := route(s.cfg.Load().visible(d), lane, ch.ChannelType(), ch.ExtraData())
			if !ok {
				ch.Reject(ssh.Prohibited, "not permitted")
				continue
			}
			select {
			case slots <- struct{}{}:
				go func() { defer func() { <-slots }(); s.forward(conn, d.ID, x, ch) }()
			default:
				ch.Reject(ssh.ResourceShortage, "busy")
			}
		}
	}
}
func serve(c *Config, signer ssh.Signer) error {
	l, e := net.Listen("tcp4", c.Listen)
	if e != nil {
		return e
	}
	defer l.Close()
	s := newHost(c)
	if err := s.startPanel(signer); err != nil {
		return err
	}
	cfg := s.settings(signer)
	go func() {
		for {
			time.Sleep(time.Second)
			s.refresh()
		}
	}()
	pending := make(chan struct{}, c.Limits.Pending)
	type bucket struct {
		lim  *rate.Limiter
		last time.Time
	}
	perIP := map[string]bucket{}
	fmt.Println("READY", l.Addr())
	for {
		raw, e := l.Accept()
		if e != nil {
			return e
		}
		host, _, _ := net.SplitHostPort(raw.RemoteAddr().String())
		b := perIP[host]
		if b.lim == nil {
			if len(perIP) >= 4096 {
				for k, v := range perIP {
					if time.Since(v.last) > time.Minute {
						delete(perIP, k)
					}
				}
				if len(perIP) >= 4096 {
					raw.Close()
					continue
				}
			}
			b.lim = rate.NewLimiter(2, 16)
		}
		b.last = time.Now()
		perIP[host] = b
		if !b.lim.Allow() {
			raw.Close()
			continue
		}
		select {
		case pending <- struct{}{}:
			go s.handle(raw, cfg, func() { <-pending })
		default:
			raw.Close()
		}
	}
}
