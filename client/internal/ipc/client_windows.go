package ipc

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

// Control is a sequential JSON-RPC client. After subscribing, use Next for events.
type Control struct {
	conn net.Conn
	id   int
}

func (c *Control) Close()         { c.conn.Close() }
func (c *Control) InterruptRead() { c.conn.SetReadDeadline(time.Now()) }
func (c *Control) Call(method string, params any, result any) error {
	c.id++
	b, err := json.Marshal(object{"jsonrpc": "2.0", "id": c.id, "method": method, "params": params})
	if err != nil {
		return err
	}
	defer clear(b)
	c.conn.SetDeadline(time.Now().Add(40 * time.Second))
	defer c.conn.SetDeadline(time.Time{})
	if err = writeFrame(c.conn, b); err != nil {
		return err
	}
	for {
		raw, err := readFrame(c.conn)
		if err != nil {
			return err
		}
		var r struct {
			ID     int
			Error  *rpcError
			Result json.RawMessage
			Method string
		}
		if err = json.Unmarshal(raw, &r); err != nil {
			return err
		}
		if r.Method != "" {
			continue
		}
		if r.ID != c.id {
			return errors.New("mismatched reply")
		}
		if r.Error != nil {
			return errors.New(r.Error.Data["reason"])
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(r.Result, result)
	}
}
func (c *Control) Next() (json.RawMessage, error) {
	raw, err := readFrame(c.conn)
	if err != nil {
		return nil, err
	}
	var r struct {
		Params json.RawMessage
		Method string
	}
	if json.Unmarshal(raw, &r) != nil || r.Method != "status.changed" {
		return nil, errors.New("unexpected event")
	}
	return r.Params, nil
}

func Connect() (*Control, error) {
	return connectControl(false)
}

// ConnectDesktop also accepts the exact same daemon packaged with HMCL.
// The command-line client intentionally stays restricted to its own directory.
func ConnectDesktop() (*Control, error) {
	return connectControl(true)
}

func connectControl(shared bool) (*Control, error) {
	sid, err := userSID()
	if err != nil {
		return nil, err
	}
	name := controlName(sid)
	timeout := 3 * time.Second
	conn, err := winio.DialPipe(name, &timeout)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		exe, err2 := os.Executable()
		if err2 != nil {
			return nil, err2
		}
		path := filepath.Join(filepath.Dir(exe), "htunneld.exe")
		cmd := exec.Command(path, "run", "--auto")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW}
		if err = cmd.Start(); err != nil {
			return nil, err
		}
		cmd.Process.Release()
		end := time.Now().Add(5 * time.Second)
		for {
			time.Sleep(60 * time.Millisecond)
			conn, err = winio.DialPipe(name, &timeout)
			if err == nil || !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || time.Now().After(end) {
				break
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if err = verifyImage(conn, true, 0, shared); err != nil {
		conn.Close()
		return nil, err
	}
	c := &Control{conn: conn}
	var hello struct {
		Version  int
		DaemonID string
	}
	if err = c.Call("hello", object{"version": Version}, &hello); err != nil {
		conn.Close()
		return nil, err
	}
	if hello.Version != Version || hello.DaemonID == "" {
		conn.Close()
		return nil, errors.New("incompatible daemon")
	}
	return c, nil
}
