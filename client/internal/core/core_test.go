package core

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestInvite(t *testing.T) {
	value := strings.Repeat("A", 43)
	good := "htunnel://v1?h=home.example.org&p=22222&fp=" + value + "&i=" + value + "&s=mc-main"
	p, token, err := parseInvite(good)
	if err != nil || token != value || p.Preferred != "mc-main" || p.Port != 22222 {
		t.Fatal("valid invite rejected")
	}
	encode := func(s string) string { return "htunnel://v2/" + base64.RawURLEncoding.EncodeToString([]byte(s)) }
	v2 := encode(good)
	if got, key, err := parseInvite(v2); err != nil || got != p || key != token {
		t.Fatal("v2 changed registration")
	}
	for _, s := range []string{v2 + "=", v2 + "\n", encode(v2), encode(good + "&i=extra"), encode(good + "\r"), "htunnel://v2/?#", "htunnel://v2/", good + "#", good + "&h=localhost", good + "&unknown=yes", strings.Replace(good, "22222", "0", 1),
		strings.Replace(good, "22222", "65536", 1), strings.Replace(good, "home.", "user@", 1), strings.Replace(good, "mc-main", "a%2fb", 1), strings.Replace(good, "h=", "missing=", 1), strings.Replace(good, "home.", "%00", 1), strings.Repeat("x", 2049)} {
		_, _, err := parseInvite(s)
		if err == nil || strings.Contains(err.Error(), value) {
			t.Fatal("unsafe invite handling")
		}
	}
}
func TestManifest(t *testing.T) {
	v := Service{ID: "mc-main", Protocol: "tcp", Lane: "game", Port: 25565, Policy: "preferred"}
	m := Manifest{Version: 1, Revision: "test", Services: []Service{v}}
	if err := m.validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Service){
		func(s *Service) { s.ID = "host.svc" }, func(s *Service) { s.Port = 65536 },
		func(s *Service) { s.Protocol = "other" }, func(s *Service) { s.Lane = "unknown" }, func(s *Service) { s.Policy = "any" },
	} {
		item := v
		change(&item)
		m.Services = []Service{item}
		if m.validate() == nil {
			t.Fatal("invalid service accepted")
		}
	}
	m.Services = []Service{v, v}
	if m.validate() == nil {
		t.Fatal("duplicate accepted")
	}
	m.Version = 2
	m.Services = []Service{v}
	if m.validate() == nil {
		t.Fatal("version accepted")
	}
}
func TestAtomicNoReplace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	var wg sync.WaitGroup
	ok := make(chan bool, 2)
	for _, b := range []byte{'a', 'b'} {
		wg.Add(1)
		go func() { defer wg.Done(); ok <- publish(path, bytes.Repeat([]byte{b}, 1024)) == nil }()
	}
	wg.Wait()
	if (<-ok) == (<-ok) {
		t.Fatal("expected one writer")
	}
	got, err := os.ReadFile(path)
	if err != nil || len(got) != 1024 || !bytes.Equal(got, bytes.Repeat(got[:1], 1024)) {
		t.Fatal("partial write")
	}
}
func TestDeviceKeyReuse(t *testing.T) {
	dir := t.TempDir()
	if _, err := key(dir, []byte("short"), true); err == nil {
		t.Fatal("short password accepted")
	}
	pass := []byte("test-passphrase")
	first, err := key(dir, pass, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := key(dir, []byte("wrong"), true); err == nil {
		t.Fatal("wrong key accepted")
	}
	again, err := key(dir, pass, true)
	if err != nil || !bytes.Equal(first.PublicKey().Marshal(), again.PublicKey().Marshal()) {
		t.Fatal("key changed on retry")
	}
}
