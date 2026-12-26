package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"os"
	"strings"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
	"golang.org/x/time/rate"
)

func setupPanel(t *testing.T) *adminPanel {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := os.WriteFile("config.yaml", example, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	p := &adminPanel{host: newHost(c), public: "1.1.1.1:22222", token: randomID(32), pin: randomID(32), start: time.Now(), limiter: rate.NewLimiter(1, 8), last: map[string]int64{}}
	p.host.panel = p
	return p
}

func panelRequest(t *testing.T, p *adminPanel, path string, body any, rev string, want int) map[string]any {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	method := "POST"
	if body == nil {
		method = "GET"
	}
	r := httptest.NewRequest(method, "http://127.0.0.1:18765/api/"+path, bytes.NewReader(data))
	r.Header.Set("Authorization", "Bearer "+p.token)
	r.Header.Set("If-Match", rev)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://"+r.Host)
	w := httptest.NewRecorder()
	p.handler(http.NotFoundHandler()).ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s: got %d, want %d", path, w.Code, want)
	}
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestPanelAuth(t *testing.T) {
	p := setupPanel(t)
	t.Setenv("HTUNNEL_ADMIN", "0.0.0.0:18765")
	if p.host.startPanel(nil) == nil {
		t.Fatal("allowed nonlocal panel")
	}
	for _, x := range []struct {
		host, origin, auth string
		code               int
	}{
		{"example.org:18765", "", "Bearer " + p.token, 403},
		{"localhost:18765", "http://localhost:8080", "Bearer " + p.token, 403},
		{"127.0.0.1:18765", "", "", 401},
		{"127.0.0.1:18765", "", "Bearer wrong", 401},
	} {
		r := httptest.NewRequest("GET", "http://"+x.host+"/api/state", nil)
		r.Header.Set("Origin", x.origin)
		r.Header.Set("Authorization", x.auth)
		w := httptest.NewRecorder()
		p.handler(http.NotFoundHandler()).ServeHTTP(w, r)
		if w.Code != x.code || strings.Contains(w.Body.String(), p.token) {
			t.Fatalf("unexpected response %d", w.Code)
		}
	}
}

func TestPanelPolicy(t *testing.T) {
	p := setupPanel(t)
	s := panelRequest(t, p, "state", nil, "", 200)
	rev := s["revision"].(string)
	policy := map[string]any{"services": s["services"], "maxSessions": 2, "mbps": 42}
	svc := s["services"].([]any)[0].(map[string]any)
	if svc["target"] != "127.0.0.1:25565" {
		t.Fatal("missing target")
	}
	svc["target"] = "8.8.8.8:1234"
	panelRequest(t, p, "policy", policy, rev, 400)
	t.Setenv("HTUNNEL_ADMIN", "127.0.0.1:18765")
	svc["target"] = "127.0.0.1:18765"
	panelRequest(t, p, "policy", policy, rev, 400)
	svc["target"] = "192.168.1.20:25565"
	panelRequest(t, p, "policy", policy, rev, 200)
	panelRequest(t, p, "policy", policy, rev, 409)
	backup, e := os.ReadFile("config.yaml.bak")
	if e != nil || !bytes.Equal(backup, example) {
		t.Fatal("original policy not preserved")
	}
	c := p.host.cfg.Load()
	if c.Revision == rev || c.Services[0].Target != svc["target"] || c.Limits.Sessions != 2 || p.host.bulk.Limit() != 42*125000 {
		t.Fatal("live policy not applied")
	}
	policy["users"] = []any{}
	panelRequest(t, p, "policy", policy, c.Revision, 400)
	if e := os.WriteFile("config.yaml", example, 0600); e != nil {
		t.Fatal(e)
	}
	panelRequest(t, p, "policy", policy, c.Revision, 409)
}

func TestLegacyAccessRemoved(t *testing.T) {
	p := setupPanel(t)
	c := p.host.cfg.Load()
	for _, route := range []string{"invite", "cancel", "profile", "profile-link"} {
		panelRequest(t, p, route, map[string]string{}, c.Revision, 404)
	}
	id := randomID(32)
	err := c.State.transaction(true, func(tx *bolt.Tx) error {
		if err := put(tx, "devices", "old", map[string]string{"User": "alice", "ID": "old", "Profile": id}); err != nil {
			return err
		}
		return put(tx, "invites", id, map[string]any{"User": "alice", "Expires": time.Now().Add(time.Hour).Unix()})
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.State.device("old"); err == nil || c.permits(Device{}) {
		t.Fatal("legacy device authorized")
	}
	if _, err := c.State.redeem(id, "old", key(t), c); err == nil {
		t.Fatal("legacy token accepted")
	}
	s := panelRequest(t, p, "state", nil, "", 200)
	if len(s["devices"].([]any)) != 0 || s["users"] != nil || s["invites"] != nil || s["profiles"] != nil {
		t.Fatal("legacy data leaked")
	}
}
