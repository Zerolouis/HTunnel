package core

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
)

var profileName = regexp.MustCompile(`^[a-zA-Z0-9_\p{Han}-]{1,40}$`)

func ValidProfileName(id string) bool {
	return profileName.MatchString(id) && filepath.IsLocal(id)
}

// DeleteProfile is called under the controller lock after all leases are gone.
// Detach the directory first so a concurrent re-import cannot lose its new key.
// Only delete regular files owned by the client, never a directory tree.
func DeleteProfile(root, id string) error {
	if !ValidProfileName(id) {
		return errors.New("INVALID_PARAMS")
	}
	missing := errors.New("PROFILE_NOT_FOUND")
	failed := errors.New("PROFILE_IO")
	st, err := os.Lstat(root)
	if os.IsNotExist(err) {
		return missing
	}
	if err != nil || !st.IsDir() {
		return failed
	}
	parent, err := os.OpenRoot(root)
	if err != nil {
		return failed
	}
	defer parent.Close()
	st, err = parent.Lstat(id)
	if os.IsNotExist(err) {
		return missing
	}
	if err != nil || !st.IsDir() {
		return failed
	}
	files, err := fs.ReadDir(parent.FS(), id)
	if err != nil {
		return failed
	}
	found := false
	for _, file := range files {
		switch file.Name() {
		case "profile.json":
			found = true
		case "device.key", "device.dpapi", "desktop.json":
		case "instance.txt":
			// The Windows HMCL integration stores the selected game instance ID.
			if runtime.GOOS != "windows" {
				return errors.New("PROFILE_EXTRA_FILES")
			}
		default:
			return errors.New("PROFILE_EXTRA_FILES")
		}
		if !file.Type().IsRegular() {
			return failed
		}
	}
	if !found {
		return missing
	}
	// A leading dot excludes this entry from enumeration and registration.
	detached := ".deleting-" + rand.Text()
	if parent.Rename(id, detached) != nil {
		return failed
	}
	for i, file := range files {
		if err := parent.Remove(filepath.Join(detached, file.Name())); err != nil {
			if i == 0 {
				// No data was removed. Restore the original entry if still free.
				if _, e := parent.Lstat(id); os.IsNotExist(e) {
					_ = parent.Rename(detached, id)
				}
			}
			return failed
		}
	}
	if parent.Remove(detached) != nil {
		return failed
	}
	return nil
}
