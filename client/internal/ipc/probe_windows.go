package ipc

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
)

func Probe(path string, pid uint32, instance string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var hello string
	count := 0
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if len(fields) != 3 {
			return errors.New("invalid case")
		}
		if fields[0] == "hello" {
			hello = fields[2]
		}
		c, err := connect(pid)
		if err != nil {
			return err
		}
		err = runCase(c, fields, hello, instance)
		c.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", fields[0], err)
		}
		count++
	}
	fmt.Println("PASS Go", count)
	return nil
}
func runCase(c net.Conn, f []string, hello, instance string) error {
	if f[1] == "close" {
		size, _ := strconv.Atoi(f[2])
		if err := binary.Write(c, binary.BigEndian, uint32(size)); err != nil {
			return err
		}
		if f[0] == "truncated" {
			_, err := c.Write([]byte{1})
			return err
		}
		var b [1]byte
		if n, err := c.Read(b[:]); n != 0 || !errors.Is(err, io.EOF) {
			return fmt.Errorf("expected EOF got %v", err)
		}
		return nil
	}
	var wire bytes.Buffer
	multi := f[0] == "status" || f[0] == "unknown"
	if multi {
		writeFrame(&wire, []byte(hello))
	}
	writeFrame(&wire, []byte(f[2]))
	if f[0] == "fragment" {
		for _, v := range wire.Bytes() {
			if _, err := c.Write([]byte{v}); err != nil {
				return err
			}
		}
	} else if _, err := io.Copy(c, &wire); err != nil {
		return err
	}
	check := func(code string, raw string) error {
		b, err := readFrame(c)
		if err != nil {
			return err
		}
		var r struct {
			JSONRPC string
			ID      any
			Error   *rpcError
			Result  struct {
				DaemonID string
				Version  int
				State    string
			}
		}
		if err = json.Unmarshal(b, &r); err != nil {
			return err
		}
		if r.JSONRPC != "2.0" {
			return errors.New("bad version")
		}
		if code != "0" {
			if r.Error == nil || strconv.Itoa(r.Error.Code) != code || r.Error.Data["reason"] == "" {
				return errors.New("wrong error")
			}
			return nil
		}
		var req struct {
			ID     any
			Method string
		}
		if json.Unmarshal([]byte(raw), &req) != nil || r.ID != req.ID || r.Error != nil || r.Result.DaemonID != instance {
			return errors.New("invalid reply")
		}
		if req.Method == "hello" && r.Result.Version != 1 || req.Method == "status.get" && r.Result.State != "probe" {
			return errors.New("unexpected result")
		}
		return nil
	}
	if multi {
		if err := check("0", hello); err != nil {
			return err
		}
	}
	return check(f[1], f[2])
}
