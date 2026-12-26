//go:build !windows

package core

import "golang.org/x/crypto/ssh"

func systemKey(string, bool) (ssh.Signer, error) { return nil, errKey }
