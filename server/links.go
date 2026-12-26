package main

import (
	"encoding/json"
	"errors"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Link metadata is safe to show in the panel. Keep the bearer out of snapshots.
type linkInfo struct {
	Version string `json:"version"`
	TTL     int64  `json:"ttlSeconds"`
	Expires int64  `json:"expiresAt"`
}
type groupLink struct {
	linkInfo
	Token string
}

var errLinkRange = errors.New("链接有效期超出范围")
var errLinkChanged = errors.New("链接已变更，请刷新后重试")
var errLinkExpired = errors.New("链接已过期，请重置链接")
var errLinkMissing = errors.New("无法读取配置密钥，请检查设备库")

func (l linkInfo) expired(now int64) bool {
	return l.Expires != 0 && now >= l.Expires
}

func validity(seconds, now int64) (linkInfo, error) {
	// Keep Unix timestamps representable by the calendar UI (up to year 9999).
	if seconds < 0 || seconds > 253402300799-now {
		return linkInfo{}, errLinkRange
	}
	info := linkInfo{Version: randomID(16), TTL: seconds}
	if seconds > 0 {
		info.Expires = now + seconds
	}
	return info, nil
}

func readGroupLink(tx *bolt.Tx, id string) (groupLink, error) {
	var raw json.RawMessage
	var l groupLink
	if get(tx, "groupTokens", id, &raw) != nil || len(raw) == 0 {
		return l, errLinkMissing
	}
	// Before link rotation, the value was a token string and the ID its digest.
	if raw[0] == '"' {
		if json.Unmarshal(raw, &l.Token) != nil || digest([]byte(l.Token)) != id {
			return l, errLinkMissing
		}
		l.Version = "original"
	} else if json.Unmarshal(raw, &l) != nil || l.Version == "" || l.TTL < 0 || (l.TTL == 0) != (l.Expires == 0) {
		return l, errLinkMissing
	}
	if !tokenPattern.MatchString(l.Token) {
		return l, errLinkMissing
	}
	return l, nil
}

// The group ID remains stable. A reverse lookup is only needed after rotation.
// Repeat the check inside the registration transaction to close the gap between
// SSH authentication and the register request.
func (c *Config) registrationGroup(tx *bolt.Tx, hash string) (string, error) {
	id := hash
	if !c.permits(Device{Group: id}) {
		if get(tx, "linkIndex", hash, &id) != nil || !c.permits(Device{Group: id}) {
			return "", denied
		}
	}
	l, err := readGroupLink(tx, id)
	if err != nil || l.expired(time.Now().Unix()) || digest([]byte(l.Token)) != hash {
		return "", denied
	}
	return id, nil
}

func (c *Config) changeLink(id, version string, ttl int64, reset bool) error {
	if _, ok := c.group(id); !ok {
		return errors.New("权限组不存在")
	}
	return c.State.transaction(true, func(tx *bolt.Tx) error {
		l, err := readGroupLink(tx, id)
		if err != nil {
			return err
		}
		if version != l.Version {
			return errLinkChanged
		}
		now := time.Now().Unix()
		if !reset && l.expired(now) {
			return errLinkExpired
		}
		info, err := validity(ttl, now)
		if err != nil {
			return err
		}
		if reset {
			if index := tx.Bucket([]byte("linkIndex")); index != nil {
				if err := index.Delete([]byte(digest([]byte(l.Token)))); err != nil {
					return err
				}
			}
			l.Token = randomID(32)
			if err := put(tx, "linkIndex", digest([]byte(l.Token)), id); err != nil {
				return err
			}
		}
		l.linkInfo = info
		return put(tx, "groupTokens", id, l)
	})
}
