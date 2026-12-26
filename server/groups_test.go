package main

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"testing"
)

func TestGroupSharing(t *testing.T) {
	p := setupPanel(t)
	c := p.host.cfg.Load()
	in := PermissionGroup{Name: "周末联机", Apps: []string{"mc-main"}}
	out := panelRequest(t, p, "group", in, c.Revision, 200)
	if _, ok := out["link"]; ok {
		t.Fatal("secret returned on save")
	}
	c = p.host.cfg.Load()
	in = c.Groups[0]
	link := panelRequest(t, p, "group-export", map[string]string{"id": in.ID, "format": "v1"}, c.Revision, 200)["link"].(string)
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	token := u.Query().Get("i")
	if len(token) != 43 || u.Query().Get("fp") != p.pin {
		t.Fatal("invalid file")
	}
	id := digest([]byte(token))
	c = p.host.cfg.Load()
	in = c.Groups[0]
	if in.ID != id || !in.Enabled {
		t.Fatal("unexpected policy")
	}
	if panelRequest(t, p, "group-export", map[string]string{"id": id, "format": "v1"}, c.Revision, 200)["link"] != link {
		t.Fatal("export changed")
	}
	firstKey := key(t)
	first, err := c.State.redeem(id, "first", firstKey, c)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := c.State.redeem(id, "first", firstKey, c)
	if err != nil || first.ID != retry.ID {
		t.Fatal("retry")
	}
	second, err := c.State.redeem(id, "second", key(t), c)
	if err != nil || second.ID == first.ID || !c.permits(first) || !c.permits(second) {
		t.Fatal("second device")
	}
	state := panelRequest(t, p, "state", nil, "", 200)
	snapshot, _ := json.Marshal(state)
	cfg, _ := os.ReadFile("config.yaml")
	if bytes.Contains(snapshot, []byte(token)) || bytes.Contains(cfg, []byte(token)) || len(state["devices"].([]any)) != 2 {
		t.Fatal("secret or wrong records")
	}
	if len(c.visible(first)) != 1 || c.visible(first)[0].ID != "mc-main" {
		t.Fatal("initial scope")
	}
	for _, apps := range [][]string{nil, {"absent"}, {"voice", "voice"}} {
		bad := in
		bad.Apps = apps
		panelRequest(t, p, "group", bad, c.Revision, 400)
	}
	in.Apps = []string{"voice"}
	panelRequest(t, p, "group", in, c.Revision, 200)
	panelRequest(t, p, "group", in, c.Revision, 409)
	c = p.host.cfg.Load()
	if c.visible(first)[0].ID != "voice" || c.visible(second)[0].ID != "voice" {
		t.Fatal("scope change")
	}
	in.Enabled = false
	panelRequest(t, p, "group", in, c.Revision, 200)
	c = p.host.cfg.Load()
	if c.permits(first) || c.permits(second) || len(c.visible(first)) > 0 {
		t.Fatal("disable")
	}
	if _, err = c.State.redeem(id, "third", key(t), c); err == nil {
		t.Fatal("disabled registration")
	}
	panelRequest(t, p, "group-export", map[string]string{"id": id, "format": "v1"}, c.Revision, 400)
	panelRequest(t, p, "revoke", map[string]string{"id": first.ID}, c.Revision, 200)
	in.Enabled = true
	panelRequest(t, p, "group", in, c.Revision, 200)
	c, err = loadConfig()
	if err != nil || !c.permits(second) {
		t.Fatal("re-enable")
	}
	if _, err = c.State.redeem(id, "first", firstKey, c); err == nil {
		t.Fatal("revoked key reused")
	}
}

func TestNoLegacyUsersOrGroups(t *testing.T) {
	p := setupPanel(t)
	c := p.host.cfg.Load()
	in := PermissionGroup{Name: "联机", Apps: []string{"mc-main"}}
	panelRequest(t, p, "group", in, c.Revision, 200)
	c = p.host.cfg.Load()
	d, err := c.State.redeem(c.Groups[0].ID, "client", key(t), c)
	if err != nil || !c.permits(d) || len(c.visible(d)) != 1 {
		t.Fatal("missing direct grant")
	}
	state := panelRequest(t, p, "state", nil, "", 200)
	apps := state["services"].([]any)
	payload := map[string]any{"services": apps[1:], "mbps": 50, "maxSessions": 3}
	panelRequest(t, p, "policy", payload, c.Revision, 400)
	payload["services"] = apps
	panelRequest(t, p, "policy", payload, c.Revision, 200)
	if !p.host.cfg.Load().permits(d) {
		t.Fatal("settings update lost grant")
	}
}
