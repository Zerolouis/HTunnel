package main

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestConnectionSnapshots(t *testing.T) {
	p := setupPanel(t)
	w := httptest.NewRecorder()
	p.handler(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest("GET", "http://localhost:18765/api/connections", nil))
	if w.Code != 401 {
		t.Fatal("missing authentication")
	}
	h := p.host
	raw, other := net.Pipe()
	defer raw.Close()
	defer other.Close()
	m := &flowMeter{row: connectionRow{Protocol: "tcp", ID: 1}, sampled: time.Now()}
	h.streams[raw] = streamAccess{meter: m}
	var out bytes.Buffer
	writer := measuredWriter{&out, &p.rx, m, true}
	writer.Write([]byte("private payload"))
	m.count(false, 128)
	m.sample(m.sampled.Add(time.Second))
	s := panelRequest(t, p, "connections", nil, "", 200)
	a := s["active"].([]any)[0].(map[string]any)
	if a["rxRate"] != float64(out.Len()) || a["txRate"] != float64(128) || a["last"] == float64(0) || a["rxPackets"] != float64(0) || p.rx.Load() != uint64(out.Len()) {
		t.Fatal(a)
	}
	m.sample(m.sampled.Add(time.Second))
	if m.snapshot().TxRate != 0 {
		t.Fatal("stale rate")
	}
	h.untrack(raw)
	h.untrack(raw)
	if len(p.recent) != 1 || p.recent[0].Ended == 0 {
		t.Fatal("expected one finished connection")
	}
	for id := 2; id <= recentLimit+2; id++ {
		meter := &flowMeter{row: connectionRow{ID: uint64(id), Protocol: "udp"}}
		meter.count(true, 0)
		meter.count(false, 7)
		meter.drops.Add(1)
		h.streams[raw] = streamAccess{meter: meter}
		h.untrack(raw)
	}
	snapshot := p.connections()
	recent := snapshot["recent"].([]connectionRow)
	if len(snapshot["active"].([]connectionRow)) != 0 || len(recent) != recentLimit || recent[0].ID != recentLimit+2 || recent[recentLimit-1].ID != 3 || recent[0].RxPackets != 1 || recent[0].TxPackets != 1 || recent[0].Drops != 1 {
		t.Fatal("unexpected recent records")
	}
}
