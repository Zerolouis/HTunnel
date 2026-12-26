package core

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestOfflineBulkExpiresBeforeRedial(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := &lane{name: "bulk", ctx: ctx, cancel: cancel, lastUse: time.Now().Add(-time.Minute), users: 1}
	e := &Engine{lanes: map[string]*lane{"bulk": l}}
	if e.retireIdleBulk(l) {
		t.Fatal("active download retired")
	}
	l.users = 0
	e.supervise(l, nil, nil)
	if ctx.Err() == nil || e.lanes["bulk"] != nil {
		t.Fatal("offline bulk still active")
	}
}

func TestBoundedQueue(t *testing.T) {
	q := queue{wake: make(chan struct{}, 1)}
	for i := 0; i < 40; i++ {
		q.push(datagram{frame: []byte{byte(i)}})
	}
	if len(q.items) != 32 || q.pop().frame[0] != 8 {
		t.Fatal("expected 32 newest complete datagrams")
	}
	for i := 0; i < 6; i++ {
		q.push(datagram{frame: make([]byte, 16386)})
	}
	if q.size != 3*16386 || len(q.items) != 3 {
		t.Fatal("frame byte budget")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := q.next(ctx); ok {
		t.Fatal("packet replay after close")
	}
}
func TestReconnectBackoff(t *testing.T) {
	for n, v := range []int{1, 2, 4, 8, 15, 15, 15} {
		d := retryDelay(n)
		if d < time.Duration(v)*900*time.Millisecond || d > time.Duration(v)*time.Second {
			t.Fatal(d)
		}
	}
}
func testSigner(t *testing.T) ssh.Signer {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Resolve a synthetic name to two loopback listeners in turn, without changing
// the machine's DNS configuration. A third server uses a different host key.
func TestAddressChangeAndPin(t *testing.T) {
	device, host := testSigner(t), testSigner(t)
	fingerprint := sha256.Sum256(host.PublicKey().Marshal())
	p := Profile{Host: "test.invalid", Port: 22222, FP: base64.RawURLEncoding.EncodeToString(fingerprint[:]), Device: "test"}
	listen := func(addr string, key ssh.Signer) net.Listener {
		l, err := net.Listen("tcp4", addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		config := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if m.User() != "test" || !bytes.Equal(k.Marshal(), device.PublicKey().Marshal()) {
				return nil, errors.New("bad identity")
			}
			return &ssh.Permissions{}, nil
		}}
		config.AddHostKey(key)
		go func() {
			raw, err := l.Accept()
			if err != nil {
				return
			}
			defer raw.Close()
			server, _, reqs, err := ssh.NewServerConn(raw, config)
			if err != nil {
				return
			}
			defer server.Close()
			for req := range reqs {
				if req.Type != "manifest"+suffix {
					req.Reply(false, nil)
					continue
				}
				m := Manifest{Version: 1, Revision: "same", Services: []Service{{ID: "game", Protocol: "tcp", Lane: "game", Port: 25565, Policy: "dynamic"}}}
				data, _ := json.Marshal(m)
				req.Reply(true, ssh.Marshal(struct{ Text string }{string(data)}))
			}
		}()
		return l
	}
	a := listen("127.0.0.1:0", host)
	b := listen("127.0.0.2:0", host)
	c := listen("127.0.0.1:0", testSigner(t))
	endpoints := []net.Listener{a, b, c}
	var target, calls atomic.Int32
	connect := func(ctx context.Context, network, addr string) (net.Conn, error) {
		calls.Add(1)
		if addr != net.JoinHostPort(p.Host, strconv.Itoa(p.Port)) {
			return nil, errors.New("cached address")
		}
		return tcpDial(ctx, network, endpoints[target.Load()].Addr().String())
	}
	e, err := newEngine(p, device, connect)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	_, eps, err := e.Acquire([]string{"game"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	drop := func(index int32) {
		target.Store(index)
		e.mu.Lock()
		defer e.mu.Unlock()
		e.lanes["game"].current.raw.Close()
	}
	drop(1)
	start := time.Now()
	for e.Status().Lanes["game"].Generation < 2 {
		if time.Since(start) > 5*time.Second {
			t.Fatal("failed to re-resolve")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if e.Status().Endpoints[0].Port != eps[0].Port {
		t.Fatal("port changed")
	}
	t.Log("loopback address changed; recovered in", time.Since(start))
	drop(2)
	select {
	case <-e.Done():
	case <-time.After(6 * time.Second):
		t.Fatal("pin change should stop retry")
	}
	if e.Status().Reason != "HOST_KEY_MISMATCH" || calls.Load() != 3 || len(e.Status().Endpoints) != 0 {
		t.Fatalf("unsafe final state: %+v", e.Status())
	}
}
