//go:build !windows || portable

package uicontrol

import (
	"crypto/rand"
	"encoding/json"
	"htunnel.local/client/internal/core"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// One foreground app owns the portable engine. No externally reachable IPC listener.
type Controller struct {
	engine                    *core.Engine
	root, id, lease, instance string
	expires                   time.Time
}
type obj = map[string]any

func (c *Controller) Close() {
	if c.engine != nil {
		c.engine.Close()
	}
	c.engine = nil
	c.id, c.lease = "", ""
}
func (c *Controller) call(r request) Reply {
	var p struct {
		ProfileID, Invite, LeaseID string
		Required                   []string
		Ports                      map[string]int
		Confirm                    bool
	}
	if !filepath.IsAbs(r.Root) || json.Unmarshal(r.Params, &p) != nil {
		return fail("INVALID_PARAMS")
	}
	if c.root == "" {
		c.root = r.Root
		c.instance = rand.Text()
	}
	if c.root != r.Root {
		return fail("INVALID_PARAMS")
	}
	if c.engine != nil {
		select {
		case <-c.engine.Done():
			c.Close()
		default:
		}
		if c.lease == "" && time.Now().After(c.expires) {
			c.Close()
		}
	}
	switch r.Method {
	case "profile.list":
		names := []string{}
		entries, err := os.ReadDir(c.root)
		if err != nil && !os.IsNotExist(err) {
			return fail("PROFILE_IO")
		}
		for _, v := range entries {
			if !core.ValidProfileName(v.Name()) || !v.IsDir() {
				continue
			}
			if f, e := os.Lstat(filepath.Join(c.root, v.Name(), "profile.json")); e == nil && f.Mode().IsRegular() {
				names = append(names, v.Name())
			}
		}
		return ok(obj{"profiles": names, "legacy": []string{}})
	case "profile.delete":
		if !p.Confirm {
			return fail("CONFIRM_REQUIRED")
		}
		current := strings.EqualFold(c.id, p.ProfileID)
		if current && c.lease != "" {
			return fail("PROFILE_BUSY")
		}
		if current {
			c.Close()
		}
		if err := core.DeleteProfile(c.root, p.ProfileID); err != nil {
			return fail(err.Error())
		}
		return ok(obj{"deleted": true})
	case "profile.import", "profile.unlock":
		if !core.ValidProfileName(p.ProfileID) || len(r.Secret) < 32 || len(r.Secret) > 256 {
			return fail("INVALID_PARAMS")
		}
		path := filepath.Join(c.root, p.ProfileID)
		if st, e := os.Lstat(path); e == nil && !st.IsDir() {
			return fail("PROFILE_IO")
		}
		secret := []byte(r.Secret)
		defer clear(secret)
		if r.Method == "profile.import" {
			_, err := core.Register(path, p.Invite, secret)
			if err != nil {
				return fail(core.Failure(err))
			}
			return ok(obj{"profileId": p.ProfileID})
		}
		if c.lease != "" {
			return fail("PROFILE_BUSY")
		}
		c.Close()
		e, err := core.Unlock(path, secret)
		if err != nil {
			return fail(core.Failure(err))
		}
		c.engine, c.id, c.expires = e, p.ProfileID, time.Now().Add(30*time.Second)
		return ok(e.Status())
	case "session.acquire":
		if c.engine == nil || c.id != p.ProfileID {
			return fail("LOCKED")
		}
		if c.lease != "" {
			return fail("PROFILE_BUSY")
		}
		if len(p.Required) == 0 {
			return fail("INVALID_PARAMS")
		}
		ports := map[string]int{}
		for _, s := range c.engine.Status().Services {
			ports[s.ID] = p.Ports[s.ID]
		}
		_, ep, err := c.engine.AcquirePorts(p.Required, nil, ports)
		if err != nil {
			return fail(err.Error())
		}
		c.lease = rand.Text()
		return ok(obj{"leaseId": c.lease, "endpoints": ep})
	case "session.release", "session.stopAll":
		if (r.Method == "session.stopAll" && !p.Confirm) || (r.Method == "session.release" && p.LeaseID != c.lease) {
			return fail("NOT_OWNER")
		}
		c.Close()
		return ok(obj{"released": true})
	case "status.get":
		state := core.Snapshot{State: "locked"}
		leases := []obj{}
		if c.engine != nil {
			state = c.engine.Status()
		}
		if c.lease != "" {
			leases = append(leases, obj{"leaseId": c.lease})
		}
		return ok(obj{"profileId": c.id, "tunnel": state, "leases": leases, "daemonId": c.instance})
	}
	return fail("METHOD_NOT_FOUND")
}
