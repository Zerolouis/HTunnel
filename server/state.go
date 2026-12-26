package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	bolt "go.etcd.io/bbolt"
	"golang.org/x/crypto/ssh"
)

var denied = errors.New("not authorized")
var b64 = base64.RawURLEncoding

func randomID(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return b64.EncodeToString(b)
}
func digest(b []byte) string { sum := sha256.Sum256(b); return b64.EncodeToString(sum[:]) }

type Device struct {
	Group string `json:",omitempty"`
	ID    string

	Label string

	Public  string
	Revoked bool
}
type Store string

func (s Store) transaction(write bool, fn func(*bolt.Tx) error) error {
	db, err := bolt.Open(string(s), 0600, &bolt.Options{Timeout: 2 * time.Second})
	if err != nil {
		return err
	}
	defer db.Close()
	if write {
		return db.Update(fn)
	}
	return db.View(fn)
}
func get(tx *bolt.Tx, table, id string, dst any) error {
	b := tx.Bucket([]byte(table))
	if b == nil {
		return denied
	}
	x := b.Get([]byte(id))
	if x == nil {
		return denied
	}
	return json.Unmarshal(x, dst)
}
func put(tx *bolt.Tx, table, id string, src any) error {
	b, err := tx.CreateBucketIfNotExists([]byte(table))
	if err != nil {
		return err
	}
	x, err := json.Marshal(src)
	if err != nil {
		return err
	}
	return b.Put([]byte(id), x)
}

func (s Store) device(id string) (d Device, err error) {
	err = s.transaction(false, func(tx *bolt.Tx) error { return get(tx, "devices", id, &d) })
	if d.Revoked || d.Group == "" {
		err = denied
	}
	return
}

// Concurrent retries with the same key must recover the same device.
func (s Store) redeem(hash, label, raw string, c *Config) (d Device, err error) {
	key, comment, opts, rest, e := ssh.ParseAuthorizedKey([]byte(raw))
	if e != nil || key.Type() != ssh.KeyAlgoED25519 || comment != "" || len(rest) != 0 || len(opts) != 0 || len(label) > 64 || !bytes.Equal(bytes.TrimSpace(ssh.MarshalAuthorizedKey(key)), []byte(raw)) {
		return d, denied
	}
	pub := b64.EncodeToString(key.Marshal())
	err = s.transaction(true, func(tx *bolt.Tx) error {
		id, err := c.registrationGroup(tx, hash)
		if err != nil {
			return err
		}
		if b := tx.Bucket([]byte("keys")); b != nil && b.Get([]byte(pub)) != nil {
			var prior string
			if get(tx, "keys", pub, &prior) != nil || get(tx, "devices", prior, &d) != nil || d.Group != id || d.Revoked || d.Public != pub {
				return denied
			}
			return nil
		}
		d = Device{ID: "dev-" + randomID(16), Group: id, Label: label, Public: pub}
		if e := put(tx, "keys", pub, d.ID); e != nil {
			return e
		}
		return put(tx, "devices", d.ID, d)
	})
	return
}
func (s Store) revoke(id string) error {
	return s.transaction(true, func(tx *bolt.Tx) error {
		var d Device
		if err := get(tx, "devices", id, &d); err != nil {
			return err
		}
		d.Revoked = true
		return put(tx, "devices", id, d)
	})
}
func (s Store) list() error {
	return s.transaction(false, func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("devices"))
		if b == nil {
			return nil
		}
		return b.ForEach(func(k, v []byte) error {
			var d Device
			if e := json.Unmarshal(v, &d); e != nil {
				return e
			}
			if d.Group == "" {
				return nil
			}
			fmt.Printf("%s group=%q label=%q revoked=%t\n", d.ID, d.Group, d.Label, d.Revoked)
			return nil
		})
	})
}
func initFiles() {
	for _, p := range []string{"host_ed25519.key", "config.yaml", "state.db"} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			log.Fatal("init requires an empty configuration directory")
		}
	}
	_, k, err := ed25519.GenerateKey(rand.Reader)
	must(err)
	block, err := ssh.MarshalPrivateKey(k, "HTunnel")
	must(err)
	for _, x := range []struct {
		name string
		data []byte
	}{{"host_ed25519.key", pem.EncodeToMemory(block)}, {"config.yaml", example}} {
		f, err := os.OpenFile(x.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		must(err)
		_, err = f.Write(x.data)
		must(err)
		must(f.Close())
	}
}
func (s Store) active(snapshot map[*ssh.ServerConn]Device, out map[string]bool) error {
	return s.transaction(false, func(tx *bolt.Tx) error {
		for _, d := range snapshot {
			if _, seen := out[d.ID]; seen {
				continue
			}
			var v Device
			out[d.ID] = get(tx, "devices", d.ID, &v) == nil && !v.Revoked && d.Public == v.Public && d.Group != "" && d.Group == v.Group
		}
		return nil
	})
}
