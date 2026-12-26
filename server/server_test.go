package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	bolt "go.etcd.io/bbolt"
	"golang.org/x/crypto/ssh"
	"path/filepath"
	"strings"
	"testing"
)

func key(t *testing.T) string {
	p, _, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	k, e := ssh.NewPublicKey(p)
	if e != nil {
		t.Fatal(e)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}
func config(t *testing.T) *Config {
	c, e := parseConfig(example)
	if e != nil {
		t.Fatal(e)
	}
	c.State = Store(filepath.Join(t.TempDir(), "test.db"))
	c.Groups = []PermissionGroup{{ID: randomID(32), Name: "test", Apps: []string{"mc-main"}, Enabled: true}}
	return c
}
func TestAtomicRedemption(t *testing.T) {
	c := config(t)
	token := randomID(32)
	id := digest([]byte(token))
	c.Groups[0].ID = id
	if err := c.State.transaction(true, func(tx *bolt.Tx) error { return put(tx, "groupTokens", id, token) }); err != nil {
		t.Fatal(err)
	}
	k := key(t)
	keys := []string{k, k}
	results := make(chan Device, 2)
	for _, k := range keys {
		go func() {
			d, e := c.State.redeem(id, "test", k, c)
			if e != nil {
				d = Device{}
			}
			results <- d
		}()
	}
	a, b := <-results, <-results
	if a.ID == "" || a.ID != b.ID {
		t.Fatal("same key registered twice")
	}
	if e := c.State.revoke(a.ID); e != nil {
		t.Fatal(e)
	}
	if _, e := c.State.device(a.ID); e == nil {
		t.Fatal("revoked")
	}
	for _, k := range keys {
		if _, e := c.State.redeem(id, "test", k, c); e == nil {
			t.Fatal("re-enrolled")
		}
	}
}
func TestRouting(t *testing.T) {
	c := config(t)
	d := Device{Group: c.Groups[0].ID}
	allowed := c.visible(d)
	if len(allowed) != 1 {
		t.Fatal("access list")
	}
	raw, _ := json.Marshal(allowed)
	if bytes.Contains(raw, []byte("127.0.0.1")) || bytes.Contains(raw, []byte("groups")) {
		t.Fatal("backend leaked")
	}
	good := ssh.Marshal(&tcpDest{Host: "mc-main.svc", Port: 1})
	for _, test := range []struct {
		lane, kind string
		data       []byte
		ok         bool
	}{
		{"game", "direct-tcpip", good, true},
		{"voice", "direct-tcpip", good, false},
		{"", "direct-tcpip", good, false},
		{"game", "session", good, false},
		{"game", "direct-tcpip", append(good, 0), false},
		{"game", "direct-tcpip", ssh.Marshal(&tcpDest{Host: "mc-main.svc", Port: 25565}), false},
		{"game", "direct-tcpip", ssh.Marshal(&tcpDest{Host: "127.0.0.1", Port: 1}), false},
		{"voice", "direct-udp" + suffix, ssh.Marshal(&frame{"voice"}), false},
	} {
		if _, ok := route(allowed, test.lane, test.kind, test.data); ok != test.ok {
			t.Errorf("route: %s %s", test.lane, test.kind)
		}
	}
	c.Groups[0].Apps = append(c.Groups[0].Apps, "voice")
	if _, ok := route(c.visible(d), "voice", "direct-udp"+suffix, ssh.Marshal(&frame{"voice"})); !ok {
		t.Fatal("valid UDP denied")
	}
	c.Groups[0].Enabled = false
	if len(c.visible(d)) != 0 {
		t.Fatal("disabled group")
	}
}
func TestFrame(t *testing.T) {
	buf := make([]byte, maxPacket)
	for _, test := range []struct {
		data []byte
		n    int
	}{{[]byte{0, 0}, 0}, {[]byte{0, 1, 1, 0, 0}, 1}, {[]byte{0, 2, 1}, -1}, {[]byte{64, 1}, -1}, {[]byte{0}, -1}, {append([]byte{64, 0}, buf...), maxPacket}} {
		p, e := readDatagram(bytes.NewReader(test.data), buf)
		if (e == nil) != (test.n >= 0) || e == nil && len(p) != test.n {
			t.Errorf("unexpected size %d error %v", len(p), e)
		}
	}
}
func TestConfiguration(t *testing.T) {
	for _, pair := range [][2]string{{"lane: game", "lane: unknown"}, {"id: voice", "id: mc-main"}, {"127.0.0.1:25565", "unknown:25565"}, {"max_channels_per_session: 64", "max_channels_per_session: 0"}, {"protocol: udp", "protocol: other"}} {
		if _, e := parseConfig(bytes.ReplaceAll(example, []byte(pair[0]), []byte(pair[1]))); e == nil {
			t.Errorf("did not reject %s", pair[1])
		}
	}
}
