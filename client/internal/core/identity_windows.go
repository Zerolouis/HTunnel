package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/windows"
)

// Protect only the Ed25519 seed. No invitation or reusable passphrase is stored.
func protectSeed(data []byte, seal bool) ([]byte, error) {
	if len(data) == 0 || len(data) > 16384 {
		return nil, errKey
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, errKey
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	raw := unsafe.Slice(out.Data, out.Size)
	defer clear(raw)
	return append([]byte(nil), raw...), nil
}

func saveSeed(dir string, seed []byte) error {
	defer clear(seed)
	ciphertext, err := protectSeed(seed, true)
	if err != nil {
		return err
	}
	return publish(filepath.Join(dir, "device.dpapi"), ciphertext)
}

func systemKey(dir string, create bool) (ssh.Signer, error) {
	path := filepath.Join(dir, "device.dpapi")
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && create {
		if _, err = os.Lstat(filepath.Join(dir, "device.key")); !errors.Is(err, os.ErrNotExist) {
			return nil, errKey
		}
		seed := make([]byte, ed25519.SeedSize)
		rand.Read(seed)
		if err = saveSeed(dir, seed); err != nil {
			return nil, err
		}
		st, err = os.Lstat(path)
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > 16384 {
		return nil, errKey
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errKey
	}
	seed, err := protectSeed(data, false)
	defer clear(seed)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errKey
	}
	return ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(seed))
}

// Migrate only on an explicit request. Preserve the original encrypted key for rollback.
func Migrate(dir string, pass []byte) error {
	if len(pass) == 0 {
		return errKey
	}
	path := filepath.Join(dir, "device.key")
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 16384 {
		return errKey
	}
	if _, err = os.Stat(filepath.Join(dir, "profile.json")); err != nil {
		return errKey
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return errKey
	}
	defer clear(data)
	raw, err := ssh.ParseRawPrivateKeyWithPassphrase(data, pass)
	if err != nil {
		return errKey
	}
	k, ok := raw.(*ed25519.PrivateKey)
	if !ok || len(*k) != ed25519.PrivateKeySize {
		return errKey
	}
	defer clear(*k)
	return saveSeed(dir, k.Seed())
}
