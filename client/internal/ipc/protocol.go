// Package ipc implements the R0 test endpoint and the independent R3 control endpoint.
package ipc

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"time"
	"unicode/utf8"
)

const MaxFrame = 256 * 1024
const Version = 1
const (
	parseError      = -32700
	invalidRequest  = -32600
	unknownMethod   = -32601
	invalidParams   = -32602
	versionMismatch = -32001
	helloRequired   = -32002
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}
type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}
type rpcError struct {
	Code    int               `json:"code"`
	Message string            `json:"message"`
	Data    map[string]string `json:"data"`
}
type Session struct {
	Instance   string
	handshaken bool
	handle     func(string, json.RawMessage) (any, *rpcError)
}

func readFrame(r io.Reader) ([]byte, error) {
	var n uint32
	if err := binary.Read(r, binary.BigEndian, &n); err != nil {
		return nil, err
	}
	if n == 0 || n > MaxFrame {
		return nil, errors.New("invalid frame length")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}
func writeFrame(w io.Writer, b []byte) error {
	if len(b) == 0 || len(b) > MaxFrame {
		return errors.New("invalid frame length")
	}
	buf := binary.BigEndian.AppendUint32(nil, uint32(len(b)))
	buf = append(buf, b...)
	_, err := io.Copy(w, bytes.NewReader(buf))
	return err
}
func (s *Session) dispatch(b []byte) response {
	var req request
	r := response{JSONRPC: "2.0"}
	fail := func(code int, reason string) response {
		r.Error = &rpcError{Code: code, Message: reason, Data: map[string]string{"reason": reason}}
		return r
	}
	if !utf8.Valid(b) || !json.Valid(b) {
		return fail(parseError, "PARSE_ERROR")
	}
	if json.Unmarshal(b, &req) != nil || req.JSONRPC != "2.0" || req.Method == "" || len(req.ID) == 0 || len(req.ID) > 128 {
		return fail(invalidRequest, "INVALID_REQUEST")
	}
	var id any
	if err := json.Unmarshal(req.ID, &id); err != nil {
		return fail(invalidRequest, "INVALID_REQUEST")
	}
	switch id.(type) {
	case string, float64:
	default:
		return fail(invalidRequest, "INVALID_REQUEST")
	}
	r.ID = req.ID
	if !s.handshaken && req.Method != "hello" {
		return fail(helloRequired, "HELLO_REQUIRED")
	}
	switch req.Method {
	case "hello":
		var v struct {
			Version int `json:"version"`
		}
		if s.handshaken || json.Unmarshal(req.Params, &v) != nil || v.Version <= 0 {
			return fail(invalidParams, "INVALID_PARAMS")
		}
		if v.Version != Version {
			return fail(versionMismatch, "VERSION_MISMATCH")
		}
		s.handshaken = true
		if s.handle != nil {
			r.Result, r.Error = s.handle(req.Method, req.Params)
			return r
		}
		r.Result = map[string]any{"version": Version, "daemonId": s.Instance, "capabilities": []string{"status.get"}}
	case "status.get":
		if s.handle != nil {
			r.Result, r.Error = s.handle(req.Method, req.Params)
			return r
		}
		r.Result = map[string]any{"daemonId": s.Instance, "state": "probe", "endpoints": []any{}}
	default:
		if s.handle != nil {
			r.Result, r.Error = s.handle(req.Method, req.Params)
			return r
		}
		return fail(unknownMethod, "METHOD_NOT_FOUND")
	}
	return r
}
func Serve(c net.Conn, instance string) {
	defer c.Close()
	s := Session{Instance: instance}
	for {
		if err := c.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			return
		}
		frame, err := readFrame(c)
		if err != nil {
			return
		}
		reply := s.dispatch(frame)
		data, err := json.Marshal(reply)
		if err != nil || writeFrame(c, data) != nil {
			return
		}
		if reply.Error != nil {
			return
		}
	}
}
