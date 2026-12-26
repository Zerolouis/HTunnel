package ipc

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"golang.org/x/sys/windows"
	"htunnel.local/client/internal/core"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type object = map[string]any

const grace = 5 * time.Second
const unusedUnlock = 30 * time.Second

var capabilities = []string{"profile.list", "profile.import", "profile.unlock", "profile.migrate", "profile.delete", "session.acquire", "session.release", "session.attachProcess", "session.stopAll", "status.get", "events.subscribe"}

// A lease belongs to one resumable pipe client. PID and creation time are checked
// once at handoff. We retain a waitable handle so PID reuse cannot extend a lease.
type lease struct {
	id, owner, request      string
	ids, required, optional []string
	initial                 []core.Endpoint
	handle                  windows.Handle
	pid                     uint32
}

func processHandle(pid uint32, started int64) (windows.Handle, error) {
	if pid == 0 || pid == uint32(os.Getpid()) || started <= 0 {
		return 0, errors.New("invalid process")
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return 0, err
	}
	ok := false
	defer func() {
		if !ok {
			windows.CloseHandle(h)
		}
	}()
	var t windows.Token
	if err = windows.OpenProcessToken(h, windows.TOKEN_QUERY, &t); err != nil {
		return 0, err
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	if err != nil {
		return 0, err
	}
	sid, err := userSID()
	if err != nil || u.User.Sid.String() != sid {
		return 0, errors.New("wrong user")
	}
	var birth, exit, kernel, user windows.Filetime
	if err = windows.GetProcessTimes(h, &birth, &exit, &kernel, &user); err != nil {
		return 0, err
	}
	state, err := windows.WaitForSingleObject(h, 0)
	if err != nil || state != uint32(windows.WAIT_TIMEOUT) || birth.Nanoseconds()/1e6 != started {
		return 0, errors.New("process identity mismatch")
	}
	ok = true
	return h, nil
}

type Hub struct {
	mu                              sync.Mutex
	root, instance, profile, reason string
	engine                          *core.Engine
	leases                          map[string]*lease
	owners                          map[string]time.Time
	subscribers                     map[*peer]bool
	unusedSince                     time.Time
	loading                         bool
	generation                      uint64
	sequence                        uint64
	last                            string
}
type peer struct {
	hub    *Hub
	owner  string
	events chan []byte
}

func newHub(root string) *Hub {
	return &Hub{root: root, instance: rand.Text(), leases: map[string]*lease{}, owners: map[string]time.Time{}, subscribers: map[*peer]bool{}}
}
func problem(reason string) *rpcError {
	code := -32010
	switch reason {
	case "INVALID_PARAMS":
		code = invalidParams
	case "METHOD_NOT_FOUND":
		code = unknownMethod
	case "PROFILE_BUSY":
		code = -32011
	case "UNAVAILABLE", "PORT_IN_USE":
		code = -32012
	case "NOT_OWNER", "PROCESS_MISMATCH", "RESUME_DENIED":
		code = -32013
	case "HOST_KEY_MISMATCH", "AUTH_DENIED", "UNLOCK_FAILED":
		code = -32014
	}
	return &rpcError{Code: code, Message: reason, Data: map[string]string{"reason": reason}}
}
func (h *Hub) path(id string) (string, bool) {
	if !core.ValidProfileName(id) {
		return "", false
	}
	p := filepath.Join(h.root, id)
	if st, err := os.Lstat(p); err == nil && (!st.IsDir() || st.Mode()&os.ModeSymlink != 0) {
		return "", false
	}
	return p, true
}
func (h *Hub) drop(l *lease) {
	delete(h.leases, l.id)
	if l.handle != 0 {
		windows.CloseHandle(l.handle)
	}
	if h.engine != nil {
		h.engine.Release(l.ids)
	}
	if len(h.leases) == 0 {
		h.lockProfile()
	}
}
func (h *Hub) lockProfile() {
	if h.engine != nil {
		h.engine.Close()
	}
	h.engine = nil
	h.profile = ""
	h.unusedSince = time.Time{}
}
func (h *Hub) stop(reason string) {
	h.generation++
	for _, l := range h.leases {
		h.drop(l)
	}
	h.lockProfile()
	h.reason = reason
}
func (p *peer) disconnect() {
	h := p.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subscribers, p)
	if p.owner != "" {
		h.owners[p.owner] = time.Now().Add(grace)
	}
}
func (h *Hub) expire(now time.Time) {
	if h.engine != nil {
		select {
		case <-h.engine.Done():
			h.stop(h.engine.Status().Reason)
		default:
		}
	}
	for _, l := range h.leases {
		if l.handle != 0 {
			state, err := windows.WaitForSingleObject(l.handle, 0)
			if err != nil || state != uint32(windows.WAIT_TIMEOUT) {
				h.drop(l)
			}
		} else if until := h.owners[l.owner]; !until.IsZero() && !now.Before(until) {
			h.drop(l)
		}
	}
	for owner, until := range h.owners {
		if !until.IsZero() && !now.Before(until) {
			delete(h.owners, owner)
		}
	}
	if len(h.leases) == 0 && !h.unusedSince.IsZero() && now.Sub(h.unusedSince) >= unusedUnlock {
		h.lockProfile()
	}
}
func (h *Hub) status() object {
	st := core.Snapshot{State: "locked", Reason: h.reason, Services: []core.Service{}, Endpoints: []core.Endpoint{}}
	if h.engine != nil {
		st = h.engine.Status()
	}
	ids := make([]string, 0, len(h.leases))
	for id := range h.leases {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	leases := []object{}
	for _, id := range ids {
		l := h.leases[id]
		leases = append(leases, object{"leaseId": l.id, "services": l.ids, "pid": l.pid})
	}
	return object{"daemonId": h.instance, "profileId": h.profile, "leases": leases, "tunnel": st}
}
func (h *Hub) tick() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.expire(time.Now())
	view := h.status()
	raw, _ := json.Marshal(view)
	if string(raw) != h.last {
		h.last = string(raw)
		h.sequence++
		view["sequence"] = h.sequence
		msg, _ := json.Marshal(object{"jsonrpc": "2.0", "method": "status.changed", "params": view})
		for p := range h.subscribers {
			select {
			case p.events <- msg:
			default:
				// Replace the oldest update. A sequence gap prompts a fresh status.get.
				select {
				case <-p.events:
				default:
				}
				select {
				case p.events <- msg:
				default:
				}
			}
		}
	}
	return h.engine == nil && len(h.leases) == 0 && !h.loading
}

type params struct {
	Version                                                        int
	ResumeToken, ProfileID, Passphrase, Invite, LeaseID, RequestID string
	Required, Optional                                             []string
	PID                                                            uint32
	StartedAtMs                                                    int64
	Confirm                                                        bool
}

func (p *peer) handle(method string, raw json.RawMessage) (any, *rpcError) {
	var a params
	if len(raw) > 0 {
		d := json.NewDecoder(strings.NewReader(string(raw)))
		d.DisallowUnknownFields()
		if d.Decode(&a) != nil {
			return nil, problem("INVALID_PARAMS")
		}
	}
	h := p.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	h.expire(time.Now())
	switch method {
	case "hello":
		if a.ResumeToken != "" {
			until, ok := h.owners[a.ResumeToken]
			if !ok || until.IsZero() || time.Now().After(until) {
				return nil, problem("RESUME_DENIED")
			}
			p.owner = a.ResumeToken
		} else {
			p.owner = rand.Text()
		}
		h.owners[p.owner] = time.Time{}
		return object{"version": Version, "daemonId": h.instance, "capabilities": capabilities, "resumeToken": p.owner}, nil
	case "profile.list":
		entries, err := os.ReadDir(h.root)
		if err != nil && !os.IsNotExist(err) {
			return nil, problem("PROFILE_IO")
		}
		ids := []string{}
		legacy := []string{}
		for _, entry := range entries {
			path, ok := h.path(entry.Name())
			if !ok || !entry.IsDir() {
				continue
			}
			if st, err := os.Lstat(filepath.Join(path, "profile.json")); err == nil && st.Mode().IsRegular() {
				ids = append(ids, entry.Name())
				if _, err := os.Lstat(filepath.Join(path, "device.dpapi")); os.IsNotExist(err) {
					legacy = append(legacy, entry.Name())
				}
			}
		}
		return object{"profiles": ids, "legacy": legacy}, nil
	case "profile.delete":
		if !a.Confirm {
			return nil, problem("CONFIRM_REQUIRED")
		}
		current := strings.EqualFold(h.profile, a.ProfileID)
		if h.loading || (current && len(h.leases) > 0) {
			return nil, problem("PROFILE_BUSY")
		}
		if current {
			h.lockProfile()
		}
		if err := core.DeleteProfile(h.root, a.ProfileID); err != nil {
			return nil, problem(err.Error())
		}
		return object{"deleted": true}, nil
	case "profile.import", "profile.unlock", "profile.migrate":
		path, ok := h.path(a.ProfileID)
		if !ok || len(a.Passphrase) > 4096 || len(a.Invite) > 2048 {
			return nil, problem("INVALID_PARAMS")
		}
		if h.loading {
			return nil, problem("PROFILE_BUSY")
		}
		if method == "profile.unlock" && h.engine != nil {
			if h.profile == a.ProfileID {
				return h.engine.Status(), nil
			}
			if len(h.leases) > 0 {
				return nil, problem("PROFILE_BUSY")
			}
			h.lockProfile()
		}
		h.loading = true
		epoch := h.generation
		h.mu.Unlock()
		pass := []byte(a.Passphrase)
		var e *core.Engine
		var err error
		if method == "profile.migrate" {
			err = core.Migrate(path, pass)
		} else if method == "profile.import" {
			_, err = core.Register(path, a.Invite, pass)
		} else {
			e, err = core.Unlock(path, pass)
		}
		clear(pass)
		h.mu.Lock()
		h.loading = false
		if epoch != h.generation {
			if e != nil {
				e.Close()
			}
			return nil, problem("CANCELLED")
		}
		if err != nil {
			code := core.Failure(err)
			if method == "profile.import" && code == "AUTH_DENIED" {
				code = "REGISTRATION_REJECTED"
			}
			return nil, problem(code)
		}
		if e == nil {
			return object{"profileId": a.ProfileID}, nil
		}
		h.engine = e
		h.profile = a.ProfileID
		h.unusedSince = time.Now()
		h.reason = ""
		return e.Status(), nil
	case "status.get", "events.subscribe":
		if method == "events.subscribe" {
			h.subscribers[p] = true
		}
		v := h.status()
		v["sequence"] = h.sequence
		return v, nil
	case "session.acquire":
		if h.engine == nil {
			return nil, problem("LOCKED")
		}
		if h.profile != a.ProfileID {
			return nil, problem("PROFILE_BUSY")
		}
		if len(a.RequestID) == 0 || len(a.RequestID) > 128 {
			return nil, problem("INVALID_PARAMS")
		}
		for _, l := range h.leases {
			if l.owner == p.owner && l.request == a.RequestID {
				if !slices.Equal(l.required, a.Required) || !slices.Equal(l.optional, a.Optional) {
					return nil, problem("REQUEST_CONFLICT")
				}
				out := slices.Clone(l.initial)
				for _, ep := range h.engine.Endpoints(l.ids) {
					for i := range out {
						if out[i].ID == ep.ID {
							out[i] = ep
							break
						}
					}
				}
				return object{"leaseId": l.id, "endpoints": out}, nil
			}
		}
		if len(h.leases) >= 64 {
			return nil, problem("LEASE_LIMIT")
		}
		var ports map[string]int
		if path, ok := h.path(h.profile); ok {
			if _, err := os.Stat(filepath.Join(path, "device.dpapi")); err == nil {
				// Only read port preferences. The trusted manifest supplies all service IDs.
				var prefs struct{ Ports map[string]int }
				config := filepath.Join(path, "desktop.json")
				if st, err := os.Lstat(config); err == nil {
					if !st.Mode().IsRegular() || st.Size() > 262144 {
						return nil, problem("PROFILE_IO")
					}
					data, err := os.ReadFile(config)
					if err != nil || json.Unmarshal(data, &prefs) != nil {
						return nil, problem("PROFILE_IO")
					}
				} else if !os.IsNotExist(err) {
					return nil, problem("PROFILE_IO")
				}
				ports = map[string]int{}
				for _, s := range h.engine.Status().Services {
					ports[s.ID] = prefs.Ports[s.ID]
				}
			}
		}
		ids, out, err := h.engine.AcquirePorts(a.Required, a.Optional, ports)
		if err != nil {
			return nil, problem(err.Error())
		}
		l := &lease{id: rand.Text(), owner: p.owner, request: a.RequestID, ids: ids, required: a.Required, optional: a.Optional, initial: out}
		h.leases[l.id] = l
		h.unusedSince = time.Time{}
		return object{"leaseId": l.id, "endpoints": out}, nil
	case "session.attachProcess", "session.release":
		l := h.leases[a.LeaseID]
		if l == nil && method == "session.release" {
			return object{"released": false}, nil
		}
		if l == nil || l.owner != p.owner {
			return nil, problem("NOT_OWNER")
		}
		if method == "session.release" {
			h.drop(l)
			return object{"released": true}, nil
		}
		if l.handle != 0 {
			return nil, problem("ALREADY_ATTACHED")
		}
		handle, err := processHandle(a.PID, a.StartedAtMs)
		if err != nil {
			return nil, problem("PROCESS_MISMATCH")
		}
		l.pid = a.PID
		l.handle = handle
		return object{"attached": true}, nil
	case "session.stopAll":
		if !a.Confirm {
			return nil, problem("CONFIRM_REQUIRED")
		}
		h.stop("STOPPED")
		return object{"stopped": true}, nil
	default:
		return nil, problem("METHOD_NOT_FOUND")
	}
}
