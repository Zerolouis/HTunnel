package main

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

// The initial token digest is the permanent group ID, independent of later rotations.
type PermissionGroup struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Apps    []string `json:"apps"`
	Enabled bool     `json:"enabled"`
}

var groupName = regexp.MustCompile(`^[a-zA-Z0-9_\p{Han}-]{1,40}$`)
var reservedName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])$`)

func (c *Config) checkGroups() error {
	if len(c.Groups) > 512 {
		return errors.New("权限组数量超出限制")
	}
	names, ids := map[string]bool{}, map[string]bool{}
	for _, p := range c.Groups {
		name := strings.ToLower(p.Name)
		if !groupName.MatchString(p.Name) || reservedName.MatchString(name) || names[name] || !tokenPattern.MatchString(p.ID) || ids[p.ID] {
			return errors.New("权限组名称须唯一，限 1–40 个汉字、字母、数字、下划线或短横线，请避开系统保留名")
		}
		names[name], ids[p.ID] = true, true
		if p.Apps == nil || p.Enabled && len(p.Apps) == 0 {
			return errors.New("请至少选择一个应用")
		}
		seen := map[string]bool{}
		for _, id := range p.Apps {
			if seen[id] || !slices.ContainsFunc(c.Services, func(s Service) bool { return s.ID == id }) {
				return errors.New("应用重复或不存在，删除应用前请先从权限组中移除")
			}
			seen[id] = true
		}
	}
	return nil
}

func (c *Config) group(id string) (PermissionGroup, bool) {
	for _, p := range c.Groups {
		if p.ID == id {
			return p, true
		}
	}
	return PermissionGroup{}, false
}
func (c *Config) permits(d Device) bool {
	p, ok := c.group(d.Group)
	return ok && p.Enabled
}
func (c *Config) owner(d Device) string {
	if p, ok := c.group(d.Group); ok {
		return p.Name
	}
	return "已移除权限组"
}

// Only an explicit authenticated export reads the reusable bearer credential.
// Token records alone confer no access without an enabled group in policy.
func (p *adminPanel) shareLink(c *Config, id string) (string, error) {
	q, e := p.endpoint()
	if e != nil {
		return "", e
	}
	return c.exportURL(q, id)
}
func (c *Config) exportURL(q url.Values, id string) (string, error) {
	if !c.permits(Device{Group: id}) {
		return "", errors.New("权限组不存在或已停用")
	}
	var token string
	err := c.State.transaction(false, func(tx *bolt.Tx) error {
		l, e := readGroupLink(tx, id)
		if e != nil {
			return e
		}
		if l.expired(time.Now().Unix()) {
			return errLinkExpired
		}
		token = l.Token
		return nil
	})
	if err != nil {
		return "", err
	}
	return groupURL(q, token), nil
}
func encodeLink(link, format string) string {
	if format == "v1" {
		return link
	}
	return "htunnel://v2/" + b64.EncodeToString([]byte(link))
}
func groupURL(q url.Values, token string) string {
	q.Set("i", token)
	return "htunnel://v1?" + q.Encode()
}

// Caller holds policyLock. A failed policy write cannot activate a token.
func (c *Config) saveGroup(in PermissionGroup, ttl int64) error {
	next := *c
	next.Groups = slices.Clone(c.Groups)
	create := in.ID == ""
	var token string
	if create {
		token = randomID(32)
		in.ID = digest([]byte(token))
		in.Enabled = true
		next.Groups = append(next.Groups, in)
	} else {
		idx := slices.IndexFunc(next.Groups, func(v PermissionGroup) bool { return v.ID == in.ID })
		if idx < 0 {
			return errors.New("权限组不存在")
		}
		next.Groups[idx] = in
	}
	if err := next.checkGroups(); err != nil {
		return err
	}
	if create {
		info, err := validity(ttl, time.Now().Unix())
		if err != nil {
			return err
		}
		if err := c.State.transaction(true, func(tx *bolt.Tx) error { return put(tx, "groupTokens", in.ID, groupLink{info, token}) }); err != nil {
			return errors.New("无法保存配置密钥")
		}
	}
	if err := savePolicy(&next); err != nil {
		if create {
			_ = c.State.transaction(true, func(tx *bolt.Tx) error { return tx.Bucket([]byte("groupTokens")).Delete([]byte(in.ID)) })
		}
		return err
	}
	return nil
}
