package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// ServeDaemon has its own pipe; the original R0 probe can never receive credentials.
func ServeDaemon(ctx context.Context, root string, auto bool) error {
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		root = filepath.Join(home, ".htunnel", "profiles")
	}
	if !filepath.IsAbs(root) {
		return fmt.Errorf("profile root must be absolute")
	}
	l, name, err := listen(true)
	if err != nil {
		return err
	}
	defer l.Close()
	h := newHub(root)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var connections atomic.Int32
	var wg sync.WaitGroup
	defer func() {
		cancel()
		l.Close()
		wg.Wait()
		h.mu.Lock()
		h.stop("SHUTDOWN")
		h.mu.Unlock()
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		since := time.Now()
		for {
			select {
			case <-ctx.Done():
				l.Close()
				return
			case <-ticker.C:
				if !h.tick() || connections.Load() > 0 {
					since = time.Now()
				}
				if auto && time.Since(since) > 10*time.Second {
					l.Close()
					return
				}
			}
		}
	}()
	fmt.Println("READY", name, os.Getpid(), h.instance)
	for {
		c, err := l.Accept()
		if err != nil {
			return nil
		}
		if connections.Load() >= 32 {
			c.Close()
			continue
		}
		connections.Add(1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer connections.Add(-1)
			defer c.Close()
			if VerifyClient(c) != nil {
				return
			}
			h.servePeer(ctx, c)
		}()
	}
}

func (h *Hub) servePeer(ctx context.Context, c net.Conn) {
	p := &peer{hub: h, events: make(chan []byte, 8)}
	defer p.disconnect()
	s := Session{Instance: h.instance, handle: p.handle}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	closeOnStop := context.AfterFunc(ctx, func() { c.Close() })
	defer closeOnStop()
	// Write notifications independently from the engine. A stalled pipe has a
	// deadline and a bounded queue, never a lock on traffic or other clients.
	var writer sync.Mutex
	send := func(data []byte) error {
		writer.Lock()
		defer writer.Unlock()
		if err := c.SetWriteDeadline(time.Now().Add(3 * time.Second)); err != nil {
			return err
		}
		return writeFrame(c, data)
	}
	subscribed := false
	for {
		if !s.handshaken {
			c.SetReadDeadline(time.Now().Add(5 * time.Second))
		} else {
			c.SetReadDeadline(time.Time{})
		}
		frame, err := readFrame(c)
		if err != nil {
			return
		}
		reply := s.dispatch(frame)
		clear(frame)
		data, err := json.Marshal(reply)
		if err != nil || send(data) != nil {
			return
		}
		if !s.handshaken || p.owner == "" {
			return
		}
		if !subscribed {
			h.mu.Lock()
			subscribed = h.subscribers[p]
			h.mu.Unlock()
			if subscribed {
				go func() {
					for {
						select {
						case <-ctx.Done():
							return
						case b := <-p.events:
							if send(b) != nil {
								cancel()
								return
							}
						}
					}
				}()
			}
		}
	}
}
