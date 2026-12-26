package main

import (
	"golang.org/x/crypto/ssh"
	"testing"
)

func TestAllowed(t *testing.T) {
	for _, d := range []destination{{"127.0.0.1", 45201, "", 0}, {"127.0.0.1", 22, "", 0}, {"localhost", 45201, "", 0}, {"10.23.42.1", 45201, "", 0}} {
		data := ssh.Marshal(&d)
		if allowed(data) != (d.Host == "127.0.0.1" && d.Port == 45201) || allowed(data[:len(data)-1]) || allowed(append(data, 0)) {
			t.Fail()
		}
	}
}
