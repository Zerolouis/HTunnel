package ipc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDeleteProfileRequiresIdleAndConfirmation(t *testing.T) {
	h := newHub(t.TempDir())
	p := &peer{hub: h}
	for _, name := range []string{"Game", "Other"} {
		dir := filepath.Join(h.root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{"profile.json", "device.dpapi", "desktop.json", "instance.txt"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(id string, confirm bool, want string) {
		t.Helper()
		params, _ := json.Marshal(object{"profileId": id, "confirm": confirm})
		_, problem := p.handle("profile.delete", params)
		if problem == nil && want != "" || problem != nil && problem.Message != want {
			t.Fatalf("delete %s: want %s, got %v", id, want, problem)
		}
	}
	check("Game", false, "CONFIRM_REQUIRED")
	h.loading = true
	check("Game", true, "PROFILE_BUSY")
	h.loading = false
	h.profile = "Game"
	h.leases["other"] = &lease{owner: "hmcl"}
	check("game", true, "PROFILE_BUSY")
	check("Game", true, "PROFILE_BUSY")
	check("Other", true, "")
	if _, err := os.Stat(filepath.Join(h.root, "Game", "instance.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(h.root, "Game", "device.dpapi")); err != nil {
		t.Fatal(err)
	}
	delete(h.leases, "other")
	check("Game", true, "")
	check("Game", true, "PROFILE_NOT_FOUND")
	if h.profile != "" {
		t.Fatal("current profile was not cleared")
	}
}

func TestSlowSubscriber(t *testing.T) {
	h := newHub(t.TempDir())
	p := &peer{hub: h, events: make(chan []byte, 8)}
	h.subscribers[p] = true
	// No reads while snapshots are changing. Control operations must not stall.
	for n := 0; n < 100; n++ {
		h.reason = string(rune('a' + n%26))
		h.tick()
	}
	if len(p.events) != 8 {
		t.Fatal("unbounded event stream")
	}
	for seq := 93; seq <= 100; seq++ {
		var msg struct{ Params struct{ Sequence int } }
		if json.Unmarshal(<-p.events, &msg) != nil || msg.Params.Sequence != seq {
			t.Fatal("expected latest snapshots")
		}
	}
}
func TestResumeOwnership(t *testing.T) {
	h := newHub(t.TempDir())
	p := &peer{hub: h}
	p.handle("hello", nil)
	other := &peer{hub: h}
	raw, _ := json.Marshal(object{"resumeToken": p.owner})
	if _, err := other.handle("hello", raw); err == nil {
		t.Fatal("live owner stolen")
	}
	p.disconnect()
	h.expire(time.Now().Add(grace + time.Second))
	if _, err := other.handle("hello", raw); err == nil {
		t.Fatal("expired owner accepted")
	}
}
