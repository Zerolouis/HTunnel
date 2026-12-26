package main

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

func TestLinkLifecycle(t *testing.T) {
	p := setupPanel(t)
	panelRequest(t, p, "group", map[string]any{"name": "test", "apps": []string{"voice"}, "ttlSeconds": 86400}, p.host.cfg.Load().Revision, 200)
	c := p.host.cfg.Load()
	id := c.Groups[0].ID
	export := func(format string, code int) string {
		out := panelRequest(t, p, "group-export", map[string]string{"id": id, "format": format}, c.Revision, code)
		link, _ := out["link"].(string)
		return link
	}
	info := func() map[string]any {
		return panelRequest(t, p, "state", nil, "", 200)["links"].(map[string]any)[id].(map[string]any)
	}
	first := info()
	if first["ttlSeconds"] != float64(86400) || int64(first["expiresAt"].(float64)) < time.Now().Unix()+86390 {
		t.Fatal("ttl ignored")
	}
	original := export("v1", 200)
	decoded, err := b64.DecodeString(strings.TrimPrefix(export("v2", 200), "htunnel://v2/"))
	if err != nil || string(decoded) != original {
		t.Fatal("encoded link mismatch")
	}
	if first["expiresAt"] != info()["expiresAt"] {
		t.Fatal("export renewed expiry")
	}
	d, err := c.State.redeem(id, "dev", key(t), c)
	if err != nil {
		t.Fatal(err)
	}
	change := func(route string, version any, ttl int64, status int) {
		panelRequest(t, p, route, map[string]any{"id": id, "version": version, "ttlSeconds": ttl}, c.Revision, status)
	}
	change("group-expiry", first["version"], -1, 400)
	change("group-expiry", first["version"], 0, 200)
	if info()["expiresAt"] != float64(0) || export("v1", 200) != original {
		t.Fatal("expected permanent, unchanged token")
	}
	change("group-reset", first["version"], 60, 409)
	change("group-reset", info()["version"], 60, 200)
	current := export("v1", 200)
	if current == original || info()["ttlSeconds"] != float64(60) {
		t.Fatal("rotation")
	}
	if _, err := c.State.redeem(id, "old", key(t), c); err == nil {
		t.Fatal("old handshake completed")
	}
	u, _ := url.Parse(current)
	token := u.Query().Get("i")
	state, _ := json.Marshal(panelRequest(t, p, "state", nil, "", 200))
	if bytes.Contains(state, []byte(token)) {
		t.Fatal("token leaked")
	}
	c, err = loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	hash := digest([]byte(token))
	next, err := c.State.redeem(hash, "new", key(t), c)
	if err != nil || next.Group != d.Group || !c.permits(d) {
		t.Fatal("lost stable group")
	}
	if err := c.State.transaction(true, func(tx *bolt.Tx) error {
		l, err := readGroupLink(tx, id)
		if err != nil {
			return err
		}
		l.Expires = time.Now().Unix()
		return put(tx, "groupTokens", id, l)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.State.redeem(hash, "late", key(t), c); err == nil {
		t.Fatal("expired link used")
	}
	export("v2", 400)
	change("group-expiry", info()["version"], 0, 400)
	change("group-reset", info()["version"], 0, 200)
	if _, err := c.State.redeem(hash, "late", key(t), c); err == nil {
		t.Fatal("expired token revived")
	}
	if !c.permits(d) || !c.permits(next) || len(c.visible(d)) != 1 {
		t.Fatal("device lost access")
	}
}

func TestOriginalTokenUpgrade(t *testing.T) {
	c := config(t)
	token := randomID(32)
	id := digest([]byte(token))
	c.Groups[0].ID = id
	if err := c.State.transaction(true, func(tx *bolt.Tx) error { return put(tx, "groupTokens", id, token) }); err != nil {
		t.Fatal(err)
	}
	if err := c.changeLink(id, "original", 0, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.State.redeem(id, "old", key(t), c); err == nil {
		t.Fatal("legacy link still works")
	}
	if _, err := c.exportURL(url.Values{}, id); err != nil {
		t.Fatal(err)
	}
}
