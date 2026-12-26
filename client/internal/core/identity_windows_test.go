package core

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDPAPIRegistrationAndMigration(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		dir := t.TempDir()
		var pass []byte
		if legacy {
			pass = []byte("test-only-passphrase")
		}
		s, err := key(dir, pass, true)
		if err != nil {
			t.Fatal(err)
		}
		if legacy {
			if err = os.WriteFile(filepath.Join(dir, "profile.json"), []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			if Migrate(dir, []byte("invalid")) == nil {
				t.Fatal("wrong password accepted")
			}
			if _, err = key(dir, nil, false); err == nil {
				t.Fatal("locked legacy key accepted")
			}
			if err = Migrate(dir, pass); err != nil {
				t.Fatal(err)
			}
		}
		again, err := key(dir, nil, false)
		if err != nil || !bytes.Equal(s.PublicKey().Marshal(), again.PublicKey().Marshal()) {
			t.Fatal("device identity changed")
		}
		path := filepath.Join(dir, "device.dpapi")
		data, err := os.ReadFile(path)
		if err != nil || len(data) < 64 || legacy && bytes.Contains(data, pass) {
			t.Fatal("invalid protected key")
		}
		data[len(data)-1] ^= 1
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = key(dir, nil, true); err == nil {
			t.Fatal("corrupt identity silently replaced")
		}
	}
}
