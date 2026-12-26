package core

import (
	"context"
	"errors"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

// Engine owns a single unlocked identity. Socket and reference changes share one
// lock; SSH handshakes, forwarding and all notifications run outside that lock.
type Engine struct {
	mu       sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	profile  Profile
	signer   ssh.Signer
	connect  dialFunc
	manifest Manifest
	lanes    map[string]*lane
	bindings map[string]*binding
	refs     map[string]int
	// Entries exist only for active overrides. Zero follows the source port.
	ports              map[string]int
	failure            string
	tcpSlots, udpSlots chan struct{}
	dropped            atomic.Uint64
	traffic            transferTotals
}
type Endpoint struct {
	ID         string `json:"id"`
	Protocol   string `json:"protocol,omitempty"`
	Lane       string `json:"lane,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Policy     string `json:"portPolicy,omitempty"`
	Health     string `json:"backendHealth,omitempty"`
	Host       string `json:"host,omitempty"`
	Port       int    `json:"port,omitempty"`
	State      string `json:"state"`
	References int    `json:"references"`
}
type LaneStatus struct {
	State      string `json:"state"`
	RTT        int64  `json:"rttMs"`
	Generation int    `json:"generation"`
}
type Snapshot struct {
	Uploaded   uint64                `json:"uploadedBytes"`
	Downloaded uint64                `json:"downloadedBytes"`
	Preferred  string                `json:"preferred,omitempty"`
	State      string                `json:"state"`
	Reason     string                `json:"reason,omitempty"`
	Revision   string                `json:"revision"`
	Services   []Service             `json:"services"`
	Endpoints  []Endpoint            `json:"endpoints"`
	Lanes      map[string]LaneStatus `json:"lanes"`
	UDPFlows   int                   `json:"udpFlows"`
	TCPFlows   int                   `json:"tcpFlows"`
	Dropped    uint64                `json:"udpDropped"`
}
type binding struct {
	ctx     context.Context
	cancel  context.CancelFunc
	service Service
	tcp     net.Listener
	udp     *net.UDPConn
	port    int
}

func (b *binding) close() {
	b.cancel()
	if b.udp != nil {
		b.udp.Close()
	} else {
		b.tcp.Close()
	}
}
func newBinding(ctx context.Context, v Service) (*binding, error) {
	b := &binding{service: v}
	if v.Protocol == "udp" {
		port := v.Port
		if v.Policy == "dynamic" {
			port = 0
		}
		listen := func(n int) (*net.UDPConn, error) {
			return net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: n})
		}
		c, err := listen(port)
		if err != nil && v.Policy == "preferred" {
			c, err = listen(0)
		}
		if err != nil {
			return nil, err
		}
		b.udp = c
		b.port = c.LocalAddr().(*net.UDPAddr).Port
	} else {
		l, err := bind(v)
		if err != nil {
			return nil, err
		}
		b.tcp = l
		b.port = l.Addr().(*net.TCPAddr).Port
	}
	b.ctx, b.cancel = context.WithCancel(ctx)
	return b, nil
}

func Unlock(dir string, pass []byte) (*Engine, error) {
	p, k, err := loadIdentity(dir, pass)
	if err != nil {
		return nil, err
	}
	return newEngine(p, k, tcpDial)
}
func newEngine(p Profile, k ssh.Signer, connect dialFunc) (*Engine, error) {
	s, m, err := openLane(context.Background(), connect, p, k, "game")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{profile: p, signer: k, manifest: m, connect: connect, ctx: ctx, cancel: cancel,
		lanes: map[string]*lane{}, bindings: map[string]*binding{}, refs: map[string]int{},
		tcpSlots: make(chan struct{}, 64), udpSlots: make(chan struct{}, 32)}
	e.mu.Lock()
	e.startLane("game", s)
	e.mu.Unlock()
	return e, nil
}
func (e *Engine) Done() <-chan struct{} { return e.ctx.Done() }
func (e *Engine) Close()                { e.mu.Lock(); defer e.mu.Unlock(); e.closeLocked("CLOSED") }
func (e *Engine) closeLocked(reason string) {
	if e.ctx.Err() != nil {
		return
	}
	e.failure = reason
	e.cancel()
	for _, b := range e.bindings {
		b.close()
	}
	for _, l := range e.lanes {
		l.stop()
	}
	clear(e.bindings)
	clear(e.refs)
	clear(e.lanes)
	e.signer = nil
}
func (e *Engine) find(id string) (Service, bool) {
	for _, v := range e.manifest.Services {
		if v.ID == id {
			return v, true
		}
	}
	return Service{}, false
}
func (e *Engine) startBinding(b *binding) {
	e.bindings[b.service.ID] = b
	if b.udp != nil {
		go e.runUDP(b)
	} else {
		go e.runTCP(b)
	}
}
func (e *Engine) endpoint(id string) Endpoint {
	ep := Endpoint{ID: id, References: e.refs[id], State: "UNAVAILABLE"}
	v, ok := e.find(id)
	if !ok {
		return ep
	}
	ep.Protocol = v.Protocol
	ep.Kind = v.Kind
	ep.Policy = v.Policy
	ep.Health = "unknown"
	ep.Lane = v.Lane
	b := e.bindings[id]
	if b == nil {
		ep.State = "PORT_IN_USE"
		return ep
	}
	ep.Host = "127.0.0.1"
	ep.Port = b.port
	ep.State = "reconnecting"
	if l := e.lanes[v.Lane]; l != nil {
		if l.current != nil {
			ep.State = "ready"
		} else if l.generation == 0 {
			ep.State = "connecting"
		}
	} else if v.Lane == "bulk" {
		ep.State = "standby"
	}
	return ep
}
func (e *Engine) Status() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := Snapshot{State: "online", Reason: e.failure, Revision: e.manifest.Revision, Services: e.manifest.Services, Endpoints: []Endpoint{}, Lanes: map[string]LaneStatus{}, UDPFlows: len(e.udpSlots), TCPFlows: len(e.tcpSlots), Dropped: e.dropped.Load()}
	st.Preferred = e.profile.Preferred
	st.Uploaded, st.Downloaded = e.traffic.upload.Load(), e.traffic.download.Load()
	for _, name := range []string{"game", "voice", "bulk"} {
		v := LaneStatus{State: "idle", RTT: -1}
		if l := e.lanes[name]; l != nil {
			v.Generation = l.generation
			v.RTT = l.rtt
			if l.current != nil {
				v.State = "online"
			} else if l.generation == 0 {
				v.State = "connecting"
			} else {
				v.State = "reconnecting"
			}
		}
		st.Lanes[name] = v
	}
	if e.failure != "" {
		st.State = "stopped"
	} else if st.Lanes["game"].State != "online" {
		st.State = "reconnecting"
	}
	for id := range e.refs {
		st.Endpoints = append(st.Endpoints, e.endpoint(id))
	}
	sort.Slice(st.Endpoints, func(i, j int) bool { return st.Endpoints[i].ID < st.Endpoints[j].ID })
	return st
}
func (e *Engine) Endpoints(ids []string) []Endpoint {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Endpoint, 0, len(ids))
	for _, id := range ids {
		out = append(out, e.endpoint(id))
	}
	return out
}

// Acquire binds required listeners transactionally. Optional failures are reported
// per service. Only successfully acquired IDs can be released by this lease.
func (e *Engine) Acquire(required, optional []string) (owned []string, out []Endpoint, err error) {
	return e.AcquirePorts(required, optional, nil)
}

func mappedService(v Service, ports map[string]int) Service {
	if port, ok := ports[v.ID]; ok {
		if port > 0 {
			v.Port = port
		} else if v.SourcePort > 0 {
			v.Port = v.SourcePort
		}
		v.Policy = "fixed"
	}
	return v
}

func (e *Engine) AcquirePorts(required, optional []string, ports map[string]int) (owned []string, out []Endpoint, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failure != "" {
		return nil, nil, errors.New(e.failure)
	}
	if len(required)+len(optional) > 64 {
		return nil, nil, errors.New("INVALID_PARAMS")
	}
	for id, port := range ports {
		if !idPattern.MatchString(id) || port < 0 || port > 65535 {
			return nil, nil, errors.New("INVALID_PARAMS")
		}
	}
	if len(required)+len(optional) == 0 {
		id := e.profile.Preferred
		if id == "" {
			for _, v := range e.manifest.Services {
				if v.Protocol == "tcp" && v.Lane == "game" {
					id = v.ID
					break
				}
			}
		}
		if id == "" {
			return nil, nil, errors.New("UNAVAILABLE")
		}
		required = []string{id}
	}
	ids := append(append([]string{}, required...), optional...)
	staged := map[string]*binding{}
	defer func() {
		if err != nil {
			for _, b := range staged {
				b.close()
			}
		}
	}()
	seen := map[string]bool{}
	for i, id := range ids {
		if !idPattern.MatchString(id) || seen[id] {
			return nil, nil, errors.New("INVALID_PARAMS")
		}
		seen[id] = true
		v, ok := e.find(id)
		if !ok {
			if i < len(required) {
				return nil, nil, errors.New("UNAVAILABLE")
			}
			continue
		}
		v = mappedService(v, ports)
		if b := e.bindings[id]; b != nil {
			if _, requested := ports[id]; requested && b.port != v.Port {
				if i < len(required) {
					return nil, nil, errors.New("PORT_IN_USE")
				}
				continue
			}
		} else {
			b, bindErr := newBinding(e.ctx, v)
			if bindErr != nil {
				if i < len(required) {
					return nil, nil, errors.New("PORT_IN_USE")
				}
				continue
			}
			staged[id] = b
		}
		owned = append(owned, id)
	}
	if len(owned) == 0 {
		return nil, nil, errors.New("UNAVAILABLE")
	}
	for _, id := range owned {
		if port, ok := ports[id]; ok && e.refs[id] == 0 {
			if e.ports == nil {
				e.ports = map[string]int{}
			}
			e.ports[id] = port
		}
		e.refs[id]++
	}
	for _, b := range staged {
		e.startBinding(b)
	}
	e.adjustLanes()
	for _, id := range ids {
		out = append(out, e.endpoint(id))
	}
	return owned, out, nil
}
func (e *Engine) Release(ids []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range ids {
		if e.refs[id] > 1 {
			e.refs[id]--
			continue
		}
		delete(e.refs, id)
		delete(e.ports, id)
		if b := e.bindings[id]; b != nil {
			b.close()
			delete(e.bindings, id)
		}
	}
	e.adjustLanes()
}
func (e *Engine) reconcile(m Manifest) {
	e.manifest = m
	for id, b := range e.bindings {
		v, ok := e.find(id)
		v = mappedService(v, e.ports)
		if !ok || v.Protocol != b.service.Protocol || v.Lane != b.service.Lane || v.Policy != b.service.Policy || v.Port != b.service.Port {
			b.close()
			delete(e.bindings, id)
		}
	}
	for id := range e.refs {
		if e.bindings[id] != nil {
			continue
		}
		if v, ok := e.find(id); ok {
			if b, err := newBinding(e.ctx, mappedService(v, e.ports)); err == nil {
				e.startBinding(b)
			}
		}
	}
	e.adjustLanes()
}
func (e *Engine) adjustLanes() {
	needed := map[string]bool{}
	for _, b := range e.bindings {
		needed[b.service.Lane] = true
	}
	for _, name := range []string{"voice", "bulk"} {
		l := e.lanes[name]
		if !needed[name] && l != nil {
			l.stop()
			delete(e.lanes, name)
		}
		if needed[name] && l == nil && name == "voice" {
			e.startLane(name, nil)
		}
	}
}
func (e *Engine) runTCP(b *binding) {
	for {
		c, err := b.tcp.Accept()
		if err != nil {
			return
		}
		select {
		case e.tcpSlots <- struct{}{}:
			go func(local *net.TCPConn) {
				defer func() { local.Close(); <-e.tcpSlots }()
				e.mu.Lock()
				if b.ctx.Err() != nil {
					e.mu.Unlock()
					return
				}
				l := e.lanes[b.service.Lane]
				bulk := b.service.Lane == "bulk"
				if l == nil && bulk {
					l = e.startLane("bulk", nil)
				}
				if l == nil {
					e.mu.Unlock()
					return
				}
				l.users++
				s, ready, online, generation := l.current, l.ready, l.online, l.generation
				e.mu.Unlock()
				defer func() {
					e.mu.Lock()
					l.users--
					l.lastUse = time.Now()
					e.mu.Unlock()
				}()
				if s == nil && bulk && generation == 0 {
					select {
					case <-ready:
					case <-l.ctx.Done():
						return
					case <-b.ctx.Done():
						return
					case <-time.After(timeout):
						return
					}
					e.mu.Lock()
					s, online = l.current, l.online
					e.mu.Unlock()
				}
				if s != nil {
					ctx, cancel := context.WithCancel(b.ctx)
					defer cancel()
					stop := context.AfterFunc(online, cancel)
					defer stop()
					s.forward(ctx, local, b.service.ID, &e.traffic)
				}
			}(c.(*net.TCPConn))
		default:
			c.Close()
		}
	}
}
