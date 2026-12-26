package core

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type lane struct {
	name              string
	ctx               context.Context
	cancel            context.CancelFunc
	current           *Session
	online            context.Context
	offline           context.CancelFunc
	ready             chan struct{}
	generation, users int
	lastUse           time.Time
	rtt               int64
}

func openLane(ctx context.Context, connect dialFunc, p Profile, k ssh.Signer, name string) (*Session, Manifest, error) {
	// Each dial receives the hostname, so reconnecting re-resolves DDNS.
	s, err := dialWith(ctx, connect, p, p.Device, ssh.PublicKeys(k))
	if err != nil {
		return nil, Manifest{}, err
	}
	stop := context.AfterFunc(ctx, func() { s.raw.Close() })
	defer stop()
	m, err := s.laneManifest(name)
	if err != nil {
		s.Close()
		return nil, m, err
	}
	return s, m, nil
}
func Failure(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, errKey):
		return "UNLOCK_FAILED"
	case errors.Is(err, errInvite):
		return "INVALID_INVITE"
	case strings.Contains(err.Error(), "HOST_KEY_MISMATCH"):
		return "HOST_KEY_MISMATCH"
	case strings.Contains(err.Error(), "unable to authenticate"):
		return "AUTH_DENIED"
	case strings.Contains(err.Error(), "invalid manifest") || strings.Contains(err.Error(), "manifest rejected"):
		return "INVALID_MANIFEST"
	case strings.Contains(err.Error(), "profile already"):
		return "PROFILE_EXISTS"
	case strings.Contains(err.Error(), "invalid or missing profile"):
		return "PROFILE_NOT_FOUND"
	case strings.Contains(err.Error(), "register rejected"):
		return "REGISTRATION_REJECTED"
	case strings.Contains(err.Error(), "passphrase must"):
		return "WEAK_PASSPHRASE"
	}
	return "CONNECTION_FAILED"
}
func (l *lane) stop() {
	l.cancel()
	if l.current != nil {
		l.current.raw.Close()
	}
}
func (e *Engine) startLane(name string, initial *Session) *lane {
	ctx, cancel := context.WithCancel(e.ctx)
	l := &lane{name: name, ctx: ctx, cancel: cancel, current: initial, ready: make(chan struct{}), rtt: -1, lastUse: time.Now()}
	e.lanes[name] = l
	if initial != nil {
		l.online, l.offline = context.WithCancel(l.ctx)
		l.generation++
		close(l.ready)
	}
	go e.supervise(l, initial, e.signer)
	return l
}
func retryDelay(attempt int) time.Duration {
	upper := min(15, 1<<min(attempt, 4))
	return time.Duration(upper) * (900*time.Millisecond + time.Duration(rand.IntN(101))*time.Millisecond)
}

// Called under the engine lock, including on retries when no heartbeat can run.
func (e *Engine) retireIdleBulk(l *lane) bool {
	if l.name != "bulk" || l.users != 0 || time.Since(l.lastUse) < 60*time.Second || e.lanes[l.name] != l {
		return false
	}
	delete(e.lanes, l.name)
	l.stop()
	return true
}

// Each lane has exactly one owner of SSH global requests and one reconnect loop.
func (e *Engine) supervise(l *lane, s *Session, k ssh.Signer) {
	attempt := 0
	for l.ctx.Err() == nil {
		if s == nil {
			e.mu.Lock()
			retired := e.retireIdleBulk(l)
			e.mu.Unlock()
			if retired {
				return
			}
			next, m, err := openLane(l.ctx, e.connect, e.profile, k, l.name)
			e.mu.Lock()
			if l.ctx.Err() != nil {
				e.mu.Unlock()
				if next != nil {
					next.Close()
				}
				return
			}
			if err != nil {
				reason := Failure(err)
				if reason != "CONNECTION_FAILED" {
					e.closeLocked(reason)
					e.mu.Unlock()
					return
				}
			} else {
				s = next
				l.current = s
				l.online, l.offline = context.WithCancel(l.ctx)
				l.generation++
				if l.name == "game" {
					e.reconcile(m)
				}
				close(l.ready)
			}
			e.mu.Unlock()
		}
		if s != nil {
			since := time.Now()
			e.monitor(l, s)
			s.Close()
			e.mu.Lock()
			if l.ctx.Err() != nil {
				e.mu.Unlock()
				return
			}
			l.current = nil
			l.offline()
			l.ready = make(chan struct{})
			l.rtt = -1
			s = nil
			e.mu.Unlock()
			if time.Since(since) > 10*time.Second {
				attempt = 0
			}
		}
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(retryDelay(attempt)):
		}
		attempt++
	}
}
func (e *Engine) monitor(l *lane, s *Session) {
	done := make(chan struct{})
	go func() { s.client.Wait(); close(done) }()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-done:
			return
		case <-ticker.C:
			e.mu.Lock()
			if e.retireIdleBulk(l) {
				e.mu.Unlock()
				return
			}
			e.mu.Unlock()
			t := time.Now()
			revision, err := s.Ping()
			if err != nil {
				return
			}
			e.mu.Lock()
			l.rtt = time.Since(t).Milliseconds()
			refresh := l.name == "game" && e.manifest.Revision != revision
			e.mu.Unlock()
			if refresh {
				m, err := s.manifest()
				if err != nil {
					return
				}
				e.mu.Lock()
				if l.ctx.Err() == nil {
					e.reconcile(m)
				}
				e.mu.Unlock()
			}
		}
	}
}
