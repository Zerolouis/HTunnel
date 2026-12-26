package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

// Profile matches Java Alpha's profile.json. Never store an invitation in this type.
type Profile struct {
	Host      string `json:"host"`
	Port      int    `json:"port"`
	FP        string `json:"fp"`
	Preferred string `json:"preferred,omitempty"`
	Device    string `json:"deviceId,omitempty"`
}

var (
	idPattern     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,46}[a-z0-9])?$`)
	devicePattern = regexp.MustCompile(`^dev-[A-Za-z0-9_-]{22}$`)
	block         = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	label         = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	digits        = regexp.MustCompile(`^[0-9]{1,5}$`)
	errInvite     = errors.New("invalid invitation")
	errKey        = errors.New("cannot unlock encrypted Ed25519 device key")
)

func (p Profile) valid() bool {
	if len(p.Host) > 253 || p.Port < 1 || p.Port > 65535 || !block.MatchString(p.FP) || p.Preferred != "" && !idPattern.MatchString(p.Preferred) {
		return false
	}
	if ip := net.ParseIP(p.Host); ip != nil {
		return ip.To4() != nil && !strings.Contains(p.Host, ":")
	}
	parts := strings.Split(p.Host, ".")
	for _, v := range parts {
		if !label.MatchString(v) {
			return false
		}
	}
	return strings.Trim(parts[len(parts)-1], "0123456789") != ""
}
func parseInvite(raw string) (Profile, string, error) {
	var p Profile
	if len(raw) > 2048 || strings.ContainsAny(raw, "\r\n\t") {
		return p, "", errInvite
	}
	if payload, ok := strings.CutPrefix(raw, "htunnel://v2/"); ok {
		decoded, err := base64.RawURLEncoding.Strict().DecodeString(payload)
		if err != nil {
			return p, "", errInvite
		}
		raw = string(decoded)
	}
	if !strings.HasPrefix(raw, "htunnel://v1?") || strings.ContainsAny(raw, "#\r\n\t") {
		return p, "", errInvite
	}
	q, err := url.ParseQuery(strings.TrimPrefix(raw, "htunnel://v1?"))
	if err != nil {
		return p, "", errInvite
	}
	for k, v := range q {
		if len(v) != 1 || (k != "h" && k != "p" && k != "fp" && k != "i" && k != "s") || v[0] == "" {
			return p, "", errInvite
		}
	}
	if !digits.MatchString(q.Get("p")) || !block.MatchString(q.Get("i")) {
		return p, "", errInvite
	}
	port, _ := strconv.Atoi(q.Get("p"))
	p = Profile{Host: q.Get("h"), Port: port, FP: q.Get("fp"), Preferred: q.Get("s")}
	if !p.valid() {
		return Profile{}, "", errInvite
	}
	return p, q.Get("i"), nil
}

// Publish a complete file without overwriting a concurrent registration.
func publish(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".htunnel-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Link(f.Name(), path)
}
func key(dir string, pass []byte, create bool) (ssh.Signer, error) {
	path := filepath.Join(dir, "device.key")
	if len(pass) == 0 {
		return systemKey(dir, create)
	}
	if create {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			if !utf8.Valid(pass) || utf8.RuneCount(pass) < 10 {
				return nil, errors.New("passphrase must contain at least 10 characters")
			}
			_, private, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				return nil, err
			}
			b, err := ssh.MarshalPrivateKeyWithPassphrase(private, "HTunnel", pass)
			clear(private)
			if err != nil {
				return nil, err
			}
			if err = publish(path, pem.EncodeToMemory(b)); err != nil {
				return nil, err
			}
		}
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16384 {
		return nil, errKey
	}
	buf, err := os.ReadFile(path)
	if err != nil {
		return nil, errKey
	}
	defer clear(buf)
	s, err := ssh.ParsePrivateKeyWithPassphrase(buf, pass)
	if err != nil || s.PublicKey().Type() != ssh.KeyAlgoED25519 {
		return nil, errKey
	}
	return s, nil
}
func Register(dir, raw string, pass []byte) (Profile, error) {
	p, token, err := parseInvite(raw)
	if err != nil {
		return Profile{}, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return Profile{}, err
	}
	path := filepath.Join(dir, "profile.json")
	if _, err = os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return Profile{}, errors.New("profile already exists or inaccessible")
	}
	signer, err := key(dir, pass, true)
	if err != nil {
		return Profile{}, err
	}
	c, err := dial(p, "enroll", ssh.Password(token))
	if err != nil {
		return Profile{}, err
	}
	defer c.Close()
	// Give the administrator a platform label without sending the machine or login name.
	platform := runtime.GOOS + " / " + runtime.GOARCH
	request := map[string]any{"v": 1, "label": platform, "publicKey": strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))}
	var reply struct {
		Device string `json:"deviceId"`
	}
	if err = c.request("register", request, &reply, 4096); err != nil {
		return Profile{}, err
	}
	if !devicePattern.MatchString(reply.Device) {
		return Profile{}, errors.New("invalid registration response")
	}
	p.Device = reply.Device
	data, err := json.Marshal(p)
	if err != nil {
		return Profile{}, err
	}
	return p, publish(path, data)
}
func loadIdentity(dir string, pass []byte) (Profile, ssh.Signer, error) {
	var p Profile
	data, err := os.ReadFile(filepath.Join(dir, "profile.json"))
	if err != nil || len(data) > 8192 || json.Unmarshal(data, &p) != nil || !p.valid() || !devicePattern.MatchString(p.Device) {
		return Profile{}, nil, errors.New("invalid or missing profile")
	}
	signer, err := key(dir, pass, false)
	return p, signer, err
}
func Open(dir string, pass []byte) (*Session, Manifest, error) {
	var m Manifest
	p, signer, err := loadIdentity(dir, pass)
	if err != nil {
		return nil, m, err
	}
	c, err := dial(p, p.Device, ssh.PublicKeys(signer))
	if err != nil {
		return nil, m, err
	}
	c.preferred = p.Preferred
	m, err = c.manifest()
	if err != nil {
		c.Close()
		return nil, m, err
	}
	return c, m, nil
}
