package main

import (
	"cmp"
	"slices"
	"sync/atomic"
	"time"
)

// Only metadata seen by the server is collected. In particular, source is the
// SSH peer, not the untrusted originator address in a direct-tcpip request.
type connectionRow struct {
	clientRegion
	ID         uint64  `json:"id"`
	GroupName  string  `json:"groupName"`
	Device     string  `json:"device"`
	Label      string  `json:"label"`
	Source     string  `json:"source"`
	Entry      string  `json:"entry"`
	Outbound   string  `json:"outbound"`
	Service    string  `json:"service"`
	Name       string  `json:"name"`
	Protocol   string  `json:"protocol"`
	Lane       string  `json:"lane"`
	Target     string  `json:"target"`
	Started    int64   `json:"started"`
	Ended      int64   `json:"ended"`
	Last       int64   `json:"last"`
	DialMicros int64   `json:"dialMicros"`
	Rx         uint64  `json:"rx"`
	Tx         uint64  `json:"tx"`
	RxRate     float64 `json:"rxRate"`
	TxRate     float64 `json:"txRate"`
	RxPackets  uint64  `json:"rxPackets"`
	TxPackets  uint64  `json:"txPackets"`
	Drops      uint64  `json:"drops"`
	Reason     string  `json:"reason"`
}

// The forwarding goroutines update only atomic counters, never the host lock.
type flowMeter struct {
	row                                 connectionRow
	sampled                             time.Time
	rx, tx, rxPackets, txPackets, drops atomic.Uint64
	last                                atomic.Int64
}

func (m *flowMeter) count(upload bool, n int) {
	if upload {
		m.rx.Add(uint64(n))
		if m.row.Protocol == "udp" {
			m.rxPackets.Add(1)
		}
	} else {
		m.tx.Add(uint64(n))
		if m.row.Protocol == "udp" {
			m.txPackets.Add(1)
		}
	}
	m.last.Store(time.Now().UnixMilli())
}

// sample and snapshot run under host.lock. Rates use actual elapsed time.
func (m *flowMeter) sample(now time.Time) {
	elapsed := now.Sub(m.sampled).Seconds()
	if elapsed <= 0 {
		return
	}
	rx, tx := m.rx.Load(), m.tx.Load()
	m.row.RxRate = float64(rx-m.row.Rx) / elapsed
	m.row.TxRate = float64(tx-m.row.Tx) / elapsed
	m.row.Rx, m.row.Tx, m.sampled = rx, tx, now
}

func (m *flowMeter) snapshot() connectionRow {
	r := m.row
	r.Rx, r.Tx = m.rx.Load(), m.tx.Load()
	r.RxPackets, r.TxPackets, r.Drops = m.rxPackets.Load(), m.txPackets.Load(), m.drops.Load()
	r.Last = m.last.Load()
	return r
}

// Keep short-lived status probes visible without retaining sockets or device credentials.
const recentLimit = 50

func (p *adminPanel) connections() map[string]any {
	h := p.host
	h.lock.Lock()
	active := make([]connectionRow, 0, len(h.streams))
	for _, a := range h.streams {
		if a.meter != nil {
			active = append(active, a.meter.snapshot())
		}
	}
	recent := append([]connectionRow{}, p.recent...)
	sessions := len(h.sessions)
	now := time.Now().UnixMilli()
	h.lock.Unlock()
	p.annotateRegions(active, recent)
	slices.SortFunc(active, func(a, b connectionRow) int { return cmp.Compare(b.ID, a.ID) })
	slices.Reverse(recent)
	return map[string]any{"now": now, "started": p.start.UnixMilli(), "sessions": sessions, "active": active, "recent": recent}
}
