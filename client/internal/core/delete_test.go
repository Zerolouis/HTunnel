package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteLocalProfile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "联机")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"profile.json", "desktop.json", "device.key", "device.dpapi", "other.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"", ".", "..", "../联机", "联机/foo", dir, "联机"} {
		if err := DeleteProfile(root, id); err == nil {
			t.Fatal("accepted unsafe or non-client contents", id)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "device.key")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "other.txt")); err != nil {
		t.Fatal(err)
	}
	if err := DeleteProfile(root, "联机"); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal("cannot reuse name", err)
	}
}
