package core

import (
	"context"
	"encoding/binary"
	"io"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

const maxPacket = 16384

type datagram struct {
	frame []byte
	at    time.Time
}
type queue struct {
	mu    sync.Mutex
	items []datagram
	size  int
	wake  chan struct{}
}

func (q *queue) pop() datagram {
	item := q.items[0]
	q.items[0] = datagram{}
	q.items = q.items[1:]
	q.size -= len(item.frame)
	return item
}
func (q *queue) push(d datagram) uint64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	var drops uint64
	for len(q.items) >= 32 || q.size+len(d.frame) > 65536 {
		q.pop()
		drops++
	}
	q.items = append(q.items, d)
	q.size += len(d.frame)
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return drops
}
func (q *queue) next(ctx context.Context) (datagram, bool) {
	for ctx.Err() == nil {
		q.mu.Lock()
		if len(q.items) > 0 {
			d := q.pop()
			q.mu.Unlock()
			return d, true
		}
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			return datagram{}, false
		case <-q.wake:
		}
	}
	return datagram{}, false
}

type flow struct {
	session *Session
	src     netip.AddrPort
	ctx     context.Context
	cancel  context.CancelFunc
	packets queue
	last    atomic.Int64
}

func (e *Engine) runUDP(b *binding) {
	var flows sync.Map
	// Read the full datagram even on Windows, where a short buffer raises WSAEMSGSIZE.
	buf := make([]byte, 65536)
	for {
		n, addr, err := b.udp.ReadFromUDPAddrPort(buf[2:])
		if err != nil {
			if b.ctx.Err() != nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
			continue
		}
		if n > maxPacket {
			e.dropped.Add(1)
			continue
		}
		e.mu.Lock()
		l := e.lanes[b.service.Lane]
		if b.ctx.Err() != nil || l == nil || l.current == nil {
			e.mu.Unlock()
			e.dropped.Add(1)
			continue
		}
		s, online := l.current, l.online
		e.mu.Unlock()
		old, _ := flows.Load(addr)
		f, _ := old.(*flow)
		if f == nil || f.session != s || f.ctx.Err() != nil {
			if f != nil {
				f.cancel()
			}
			select {
			case e.udpSlots <- struct{}{}:
			default:
				e.dropped.Add(1)
				continue
			}
			ctx, cancel := context.WithCancel(b.ctx)
			f = &flow{session: s, src: addr, ctx: ctx, cancel: cancel, packets: queue{wake: make(chan struct{}, 1)}}
			flows.Store(addr, f)
			go func(f *flow) {
				stop := context.AfterFunc(online, f.cancel)
				defer stop()
				defer func() { f.cancel(); flows.CompareAndDelete(f.src, f); <-e.udpSlots }()
				e.relay(b, f)
			}(f)
		}
		f.last.Store(time.Now().UnixNano())
		binary.BigEndian.PutUint16(buf, uint16(n))
		e.dropped.Add(f.packets.push(datagram{append([]byte(nil), buf[:n+2]...), time.Now()}))
	}
}
func (e *Engine) relay(b *binding, f *flow) {
	// A stalled channel open must not pin a flow indefinitely.
	timer := time.AfterFunc(timeout, func() { f.session.raw.Close() })
	ch, requests, err := f.session.client.OpenChannel("direct-udp"+suffix, ssh.Marshal(struct{ ID string }{b.service.ID}))
	timer.Stop()
	if err != nil {
		return
	}
	defer ch.Close()
	go ssh.DiscardRequests(requests)
	go func() {
		defer f.cancel()
		for {
			d, ok := f.packets.next(f.ctx)
			if !ok {
				return
			}
			if b.service.Lane == "voice" && time.Since(d.at) > 100*time.Millisecond {
				e.dropped.Add(1)
				continue
			}
			if n, err := ch.Write(d.frame); err != nil || n != len(d.frame) {
				return
			}
			e.traffic.upload.Add(uint64(len(d.frame) - 2))
		}
	}()
	go func() {
		defer f.cancel()
		var header [2]byte
		buf := make([]byte, maxPacket)
		for {
			if _, err := io.ReadFull(ch, header[:]); err != nil {
				return
			}
			n := int(binary.BigEndian.Uint16(header[:]))
			if n > len(buf) {
				return
			}
			if _, err := io.ReadFull(ch, buf[:n]); err != nil || f.ctx.Err() != nil {
				return
			}
			f.last.Store(time.Now().UnixNano())
			if _, err = b.udp.WriteToUDPAddrPort(buf[:n], f.src); err != nil {
				return
			}
			e.traffic.download.Add(uint64(n))
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-f.ctx.Done():
			return
		case now := <-tick.C:
			if now.Sub(time.Unix(0, f.last.Load())) >= 90*time.Second {
				return
			}
		}
	}
}
