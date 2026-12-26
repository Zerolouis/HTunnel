package ipc

import (
	"bytes"
	"encoding/binary"
	"testing"
	"testing/iotest"
)

func TestFrameStream(t *testing.T) {
	var stream bytes.Buffer
	data := bytes.Repeat([]byte("a"), MaxFrame)
	for _, b := range [][]byte{data, []byte("second")} {
		if err := writeFrame(&stream, b); err != nil {
			t.Fatal(err)
		}
	}
	r := iotest.OneByteReader(&stream)
	for _, b := range [][]byte{data, []byte("second")} {
		got, e := readFrame(r)
		if e != nil || !bytes.Equal(got, b) {
			t.Fatal("frame boundary lost")
		}
	}
	for _, bad := range [][]byte{{0}, {0, 0, 0, 0}, {0, 0, 0, 3, 1}, binary.BigEndian.AppendUint32(nil, MaxFrame+1)} {
		if _, err := readFrame(bytes.NewReader(bad)); err == nil {
			t.Fatal("invalid frame accepted")
		}
	}
}
func TestHandshake(t *testing.T) {
	s := Session{Instance: "test"}
	if r := s.dispatch([]byte{0xff}); r.Error == nil || r.Error.Code != parseError {
		t.Fatal("invalid UTF8")
	}
	hello := []byte(`{"jsonrpc":"2.0","id":42,"method":"hello","params":{"version":1}}`)
	if r := s.dispatch(hello); r.Error != nil || string(r.ID) != "42" {
		t.Fatal("missing handshake")
	}
	if r := s.dispatch(hello); r.Error == nil {
		t.Fatal("accepted duplicate handshake")
	}
}
