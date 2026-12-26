package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

const suffix = "@htunnel.example"
const timeout = 10 * time.Second

type Service struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Protocol   string `json:"protocol"`
	Lane       string `json:"lane"`
	Port       int    `json:"defaultLocalPort"`
	SourcePort int    `json:"sourcePort,omitempty"`
	Policy     string `json:"portPolicy"`
}
type Manifest struct {
	Version  int       `json:"schemaVersion"`
	Revision string    `json:"revision"`
	Cluster  string    `json:"clusterName"`
	Services []Service `json:"services"`
}
type Session struct {
	client    *ssh.Client
	raw       net.Conn
	preferred string
}

func (s *Session) Close() error { return s.client.Close() }

type dialFunc func(context.Context, string, string) (net.Conn, error)

var tcpDial = (&net.Dialer{Timeout: timeout}).DialContext

func dial(p Profile, user string, auth ssh.AuthMethod) (*Session, error) {
	return dialWith(context.Background(), tcpDial, p, user, auth)
}
func dialWith(ctx context.Context, connect dialFunc, p Profile, user string, auth ssh.AuthMethod) (*Session, error) {
	config := &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{auth}, HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			sum := sha256.Sum256(k.Marshal())
			if base64.RawURLEncoding.EncodeToString(sum[:]) != p.FP {
				return errors.New("HOST_KEY_MISMATCH")
			}
			return nil
		}}
	addr := net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	raw, err := connect(ctx, "tcp4", addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	raw.SetDeadline(time.Now().Add(timeout))
	conn, channels, requests, err := ssh.NewClientConn(raw, addr, config)
	if err != nil {
		raw.Close()
		return nil, err
	}
	raw.SetDeadline(time.Time{})
	return &Session{client: ssh.NewClient(conn, channels, requests), raw: raw}, nil
}

// Control calls are serialized by the session owner. A timed-out session is discarded.
func (s *Session) request(op string, body, out any, limit int) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	type frame struct{ Text string }
	if err = s.raw.SetDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	defer s.raw.SetDeadline(time.Time{})
	ok, response, err := s.client.SendRequest(op+suffix, true, ssh.Marshal(frame{string(b)}))
	if err != nil {
		return err
	}
	var r frame
	if !ok || len(response) > limit+4 || ssh.Unmarshal(response, &r) != nil || !utf8.ValidString(r.Text) || json.Unmarshal([]byte(r.Text), out) != nil {
		return fmt.Errorf("%s rejected or invalid response", op)
	}
	return nil
}
func (s *Session) manifest() (Manifest, error) {
	return s.laneManifest("game")
}
func (s *Session) laneManifest(lane string) (Manifest, error) {
	var m Manifest
	if err := s.request("manifest", map[string]any{"v": 1, "lane": lane}, &m, 24576); err != nil {
		return m, err
	}
	return m, m.validate()
}
func (m Manifest) validate() error {
	if m.Version != 1 || m.Revision == "" || m.Services == nil || len(m.Services) > 64 {
		return errors.New("invalid manifest")
	}
	seen := map[string]bool{}
	for _, v := range m.Services {
		if !idPattern.MatchString(v.ID) || seen[v.ID] || v.Port < 1 || v.Port > 65535 || v.SourcePort < 0 || v.SourcePort > 65535 ||
			(v.Protocol != "tcp" && v.Protocol != "udp") || (v.Protocol == "udp" && v.Lane == "bulk") || (v.Lane != "game" && v.Lane != "voice" && v.Lane != "bulk") ||
			(v.Policy != "preferred" && v.Policy != "fixed" && v.Policy != "dynamic") {
			return errors.New("invalid manifest service")
		}
		seen[v.ID] = true
	}
	return nil
}
func (s *Session) Ping() (string, error) {
	nonce := rand.Text()
	var r struct{ Nonce, Revision string }
	if err := s.request("ping", map[string]any{"v": 1, "nonce": nonce}, &r, 4096); err != nil {
		return "", err
	}
	if r.Nonce != nonce || r.Revision == "" {
		return "", errors.New("bad ping response")
	}
	return r.Revision, nil
}
func (s *Session) Select(m Manifest, id string) (Service, error) {
	if id == "" {
		id = s.preferred
	}
	for _, v := range m.Services {
		if (id == "" || v.ID == id) && v.Lane == "game" && v.Protocol == "tcp" {
			return v, nil
		}
	}
	return Service{}, errors.New("no authorized game TCP service matches selection")
}
func bind(v Service) (net.Listener, error) {
	port := v.Port
	if v.Policy == "dynamic" {
		port = 0
	}
	listen := func(port int) (net.Listener, error) {
		return net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	}
	l, err := listen(port)
	if err != nil && v.Policy == "preferred" {
		return listen(0)
	}
	return l, err
}

// Serve keeps one SSH lane alive. R1 fails closed on loss of authority or transport.
func (s *Session) Serve(ctx context.Context, m Manifest, id string, ready func(Service, int)) error {
	v, err := s.Select(m, id)
	if err != nil {
		return err
	}
	l, err := bind(v)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer l.Close()
	stop := context.AfterFunc(ctx, func() { s.Close(); l.Close() })
	defer stop()
	done := make(chan error, 2)
	go func() { done <- s.client.Wait() }()
	go func() {
		slots := make(chan struct{}, 64)
		for {
			local, e := l.Accept()
			if e != nil {
				done <- e
				return
			}
			select {
			case slots <- struct{}{}:
				go func() { defer func() { <-slots }(); s.forward(ctx, local.(*net.TCPConn), v.ID, &transferTotals{}) }()
			default:
				local.Close()
			}
		}
	}()
	ready(v, l.Addr().(*net.TCPAddr).Port)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("SSH connection or listener closed")
		case <-ticker.C:
			rev, e := s.Ping()
			if e != nil {
				return e
			}
			if rev != m.Revision {
				m, e = s.manifest()
				if e != nil {
					return e
				}
				now, e := s.Select(m, v.ID)
				if e != nil || now != v {
					return errors.New("service changed or withdrawn")
				}
			}
		}
	}
}

// Count successfully written payloads only, excluding SSH and UDP framing.
type transferTotals struct{ upload, download atomic.Uint64 }
type meteredWriter struct {
	io.Writer
	total *atomic.Uint64
}

func (w meteredWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.total.Add(uint64(n))
	return n, err
}

// Both directions carry EOF independently. Closing one side immediately can truncate replies.
func (s *Session) forward(ctx context.Context, local *net.TCPConn, id string, totals *transferTotals) {
	defer local.Close()
	stop := context.AfterFunc(ctx, func() { local.Close() })
	defer stop()
	// ssh.Client.DialContext encodes the logical host verbatim in direct-tcpip.
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	remote, err := s.client.DialContext(dialCtx, "tcp", id+".svc:1")
	cancel()
	if err != nil {
		return
	}
	defer remote.Close()
	half, ok := remote.(interface{ CloseWrite() error })
	if !ok {
		return
	}
	results := make(chan error, 2)
	go func() {
		_, e := io.Copy(meteredWriter{remote, &totals.upload}, local)
		if e == nil {
			e = half.CloseWrite()
		}
		results <- e
	}()
	go func() {
		_, e := io.Copy(meteredWriter{local, &totals.download}, remote)
		if e == nil {
			e = local.CloseWrite()
		}
		results <- e
	}()
	select {
	case <-ctx.Done():
		return
	case e := <-results:
		if e != nil {
			return
		}
	}
	select {
	case <-ctx.Done():
	case <-results:
	case <-time.After(30 * time.Second):
	}
}
