package ipc

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func userSID() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}
func pipeName(sid string) string { return `\\.\pipe\HTunnel-R0-` + sid }

// go-winio creates its first instance exclusively and rejects network clients.
// DACL + process token check bind both sides to the logged-in user.
func Listen() (net.Listener, string, error) {
	return listen(false)
}
func controlName(sid string) string { return `\\.\pipe\HTunnel-v1-` + sid }
func listen(control bool) (net.Listener, string, error) {
	sid, err := userSID()
	if err != nil {
		return nil, "", err
	}
	name := pipeName(sid)
	if control {
		name = controlName(sid)
	}
	l, err := winio.ListenPipe(name, &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;" + sid + ")",
		InputBufferSize:    65536, OutputBufferSize: 65536,
	})
	return l, name, err
}
func verify(c net.Conn, server bool, expected uint32) error {
	return verifyImage(c, server, expected, false)
}
func digest(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return h.Sum(nil), err
}
func verifyImage(c net.Conn, server bool, expected uint32, shared bool) error {
	fd, ok := c.(interface{ Fd() uintptr })
	if !ok {
		return errors.New("invalid pipe handle")
	}
	var pid uint32
	procID := windows.GetNamedPipeClientProcessId
	if server {
		procID = windows.GetNamedPipeServerProcessId
	}
	if err := procID(windows.Handle(fd.Fd()), &pid); err != nil {
		return err
	}
	if pid == 0 || server && expected != 0 && pid != expected {
		return errors.New("pipe peer PID mismatch")
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(proc)
	var token windows.Token
	if err = windows.OpenProcessToken(proc, windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	sid, err := userSID()
	if err != nil {
		return err
	}
	if sid != user.User.Sid.String() {
		return errors.New("pipe peer SID mismatch")
	}
	if server {
		buf := make([]uint16, 32768)
		n := uint32(len(buf))
		if err = windows.QueryFullProcessImageName(proc, 0, &buf[0], &n); err != nil {
			return err
		}
		path, err := os.Executable()
		if err != nil {
			return err
		}
		if expected == 0 {
			path = filepath.Join(filepath.Dir(path), "htunneld.exe")
		}
		actual := windows.UTF16ToString(buf[:n])
		if shared && strings.EqualFold(filepath.Base(actual), "htunneld.exe") {
			local, a := digest(path)
			peer, b := digest(actual)
			if a == nil && b == nil && string(local) == string(peer) {
				return nil
			}
			return errors.New("UNTRUSTED")
		}
		if !strings.EqualFold(path, actual) {
			return fmt.Errorf("untrusted pipe process image")
		}
	}
	return nil
}
func VerifyClient(c net.Conn) error { return verify(c, false, 0) }
func connect(pid uint32) (net.Conn, error) {
	sid, err := userSID()
	if err != nil {
		return nil, err
	}
	timeout := 3 * time.Second
	c, err := winio.DialPipe(pipeName(sid), &timeout)
	if err != nil {
		return nil, err
	}
	if err = verify(c, true, pid); err != nil {
		c.Close()
		return nil, err
	}
	c.SetDeadline(time.Now().Add(timeout))
	return c, nil
}
