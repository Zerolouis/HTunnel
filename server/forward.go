package main

import (
	"context"
	"encoding/binary"
	"golang.org/x/crypto/ssh"
	"golang.org/x/time/rate"
	"io"
	"net"
	"time"
)

type tcpDest struct {
	Host       string
	Port       uint32
	Source     string
	SourcePort uint32
}

func route(allowed []Service, lane, kind string, payload []byte) (Service, bool) {
	var empty Service
	if lane == "" || len(payload) > 512 {
		return empty, false
	}
	var name, protocol string
	switch kind {
	case "direct-tcpip":
		var d tcpDest
		if ssh.Unmarshal(payload, &d) != nil || d.Port != 1 {
			return empty, false
		}
		name = d.Host
		protocol = "tcp"
	case "direct-udp" + suffix:
		var d frame
		if ssh.Unmarshal(payload, &d) != nil {
			return empty, false
		}
		name = d.Text + ".svc"
		protocol = "udp"
	default:
		return empty, false
	}
	for _, s := range allowed {
		if s.Lane == lane && s.Protocol == protocol && s.ID+".svc" == name {
			return s, true
		}
	}
	return empty, false
}
func (s *serviceHost) reserve(id string) bool {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.udp[id] >= s.cfg.Load().Limits.UDP {
		return false
	}
	s.udp[id]++
	return true
}
func (s *serviceHost) release(id string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.udp[id]--
	if s.udp[id] == 0 {
		delete(s.udp, id)
	}
}

type streamAccess struct {
	conn    *ssh.ServerConn
	service Service
	meter   *flowMeter
}

func (a streamAccess) permitted(c *Config, d Device) bool {
	for _, v := range c.visible(d) {
		if v.ID == a.service.ID && v.Lane == a.service.Lane && v.Protocol == a.service.Protocol && v.Target == a.service.Target {
			return true
		}
	}
	return false
}

// Register against the current policy after dialing, before accepting any data.
func (s *serviceHost) track(raw net.Conn, access streamAccess) bool {
	s.lock.Lock()
	defer s.lock.Unlock()
	d, ok := s.sessions[access.conn]
	if !ok || !access.permitted(s.cfg.Load(), d) {
		return false
	}
	if m := access.meter; m != nil {
		s.panel.nextFlow++
		m.row.ID = s.panel.nextFlow
		m.row.GroupName, m.row.Device, m.row.Label = s.cfg.Load().owner(d), d.ID, d.Label
	}
	s.streams[raw] = access
	return true
}
func (s *serviceHost) untrack(raw net.Conn) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.finishLocked(raw, "closed")
}
func (s *serviceHost) finishLocked(raw net.Conn, reason string) {
	if m := s.streams[raw].meter; m != nil {
		r := m.snapshot()
		r.Ended, r.Reason = time.Now().UnixMilli(), reason
		r.RxRate, r.TxRate = 0, 0
		p := s.panel
		if len(p.recent) >= recentLimit {
			p.recent = p.recent[1:]
		}
		p.recent = append(p.recent, r)
	}
	delete(s.streams, raw)
}
func (s *serviceHost) forward(conn *ssh.ServerConn, id string, x Service, ch ssh.NewChannel) {
	if x.Protocol == "udp" {
		if !s.reserve(id) {
			ch.Reject(ssh.ResourceShortage, "busy")
			return
		}
		defer s.release(id)
	}
	began := time.Now()
	backend, e := net.DialTimeout(x.Protocol+"4", x.Target, 3*time.Second)
	if e != nil {
		if s.panel != nil {
			s.panel.log("warning", x.Name, "后端连接失败", x.ID)
		}
		ch.Reject(ssh.ConnectionFailed, "service unavailable")
		return
	}
	defer backend.Close()
	var m *flowMeter
	if s.panel != nil {
		now := time.Now()
		m = &flowMeter{sampled: now, row: connectionRow{Started: now.UnixMilli(),
			Source: conn.RemoteAddr().String(), Entry: conn.LocalAddr().String(), Outbound: backend.LocalAddr().String(),
			Service: x.ID, Name: x.Name, Protocol: x.Protocol, Lane: x.Lane, Target: x.Target}}
		if x.Protocol == "tcp" {
			m.row.DialMicros = now.Sub(began).Microseconds()
		}
	}
	if !s.track(backend, streamAccess{conn, x, m}) {
		ch.Reject(ssh.Prohibited, "not permitted")
		return
	}
	defer s.untrack(backend)
	channel, req, e := ch.Accept()
	if e != nil {
		return
	}
	defer channel.Close()
	go ssh.DiscardRequests(req)
	if x.Protocol == "udp" {
		relayUDP(channel, backend.(*net.UDPConn), s.cfg.Load().Limits.Idle, s.panel, m)
		return
	}
	tcp := backend.(*net.TCPConn)
	fromClient := make(chan struct{})
	go func() {
		defer close(fromClient)
		var dst io.Writer = tcp
		if s.panel != nil {
			dst = measuredWriter{tcp, &s.panel.rx, m, true}
		}
		if _, e := io.Copy(dst, channel); e != nil {
			tcp.Close()
			return
		}
		tcp.CloseWrite()
		tcp.SetReadDeadline(time.Now().Add(30 * time.Second))
	}()
	var dest io.Writer = channel
	if x.Lane == "bulk" {
		dest = quotaWriter{channel, s.bulk}
	}
	if s.panel != nil {
		dest = measuredWriter{dest, &s.panel.tx, m, false}
	}
	if _, e := io.Copy(dest, tcp); e != nil {
		return
	}
	channel.CloseWrite()
	select {
	case <-fromClient:
	case <-time.After(30 * time.Second):
	}
}

type quotaWriter struct {
	out   io.Writer
	limit *rate.Limiter
}

func (w quotaWriter) Write(data []byte) (int, error) {
	if e := w.limit.WaitN(context.Background(), len(data)); e != nil {
		return 0, e
	}
	return w.out.Write(data)
}

const maxPacket = 16384

type datagram struct {
	stamp time.Time
	frame []byte
}

func readDatagram(r io.Reader, buf []byte) ([]byte, error) {
	var size [2]byte
	if _, e := io.ReadFull(r, size[:]); e != nil {
		return nil, e
	}
	n := int(binary.BigEndian.Uint16(size[:]))
	if n > maxPacket || n > len(buf) {
		return nil, io.ErrShortBuffer
	}
	_, e := io.ReadFull(r, buf[:n])
	return buf[:n], e
}
func relayUDP(channel ssh.Channel, udp *net.UDPConn, idle time.Duration, panel *adminPanel, m *flowMeter) {
	udp.SetReadDeadline(time.Now().Add(idle))
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer udp.Close()
		buf := make([]byte, maxPacket)
		for {
			packet, e := readDatagram(channel, buf)
			if e != nil {
				return
			}
			if _, e = udp.Write(packet); e != nil {
				return
			}
			if panel != nil {
				panel.rx.Add(uint64(len(packet)))
				m.count(true, len(packet))
			}
			udp.SetReadDeadline(time.Now().Add(idle))
		}
	}()
	// The queue owns complete frames. A partially written frame is never evicted.
	input := make(chan datagram)
	ready := make(chan datagram)
	go func() {
		defer close(ready)
		queue := []datagram{}
		queued := 0
		drop := func() { queued -= len(queue[0].frame); queue[0] = datagram{}; queue = queue[1:] }
		for {
			var out chan datagram
			var first datagram
			if len(queue) > 0 {
				first = queue[0]
				out = ready
			}
			select {
			case <-done:
				return
			case item := <-input:
				for len(queue) >= 32 || queued+len(item.frame) > 65536 {
					drop()
					if m != nil {
						m.drops.Add(1)
					}
				}
				queue = append(queue, item)
				queued += len(item.frame)
			case out <- first:
				drop()
			}
		}
	}()
	go func() {
		defer udp.Close()
		for item := range ready {
			if time.Since(item.stamp) > 100*time.Millisecond {
				if m != nil {
					m.drops.Add(1)
				}
				continue
			}
			if n, e := channel.Write(item.frame); e != nil || n != len(item.frame) {
				return
			}
			if panel != nil {
				panel.tx.Add(uint64(len(item.frame) - 2))
				m.count(false, len(item.frame)-2)
			}
		}
	}()
	buf := make([]byte, maxPacket+3)
	for {
		n, e := udp.Read(buf[2:])
		if e != nil {
			return
		}
		if n > maxPacket {
			if m != nil {
				m.drops.Add(1)
			}
			continue
		}
		udp.SetReadDeadline(time.Now().Add(idle))
		binary.BigEndian.PutUint16(buf, uint16(n))
		input <- datagram{time.Now(), append([]byte(nil), buf[:n+2]...)}
	}
}
