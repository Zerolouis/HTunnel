//go:build cgo && (android || ios)

package main

// #include <stdlib.h>
import "C"
import (
	"encoding/json"
	"htunnel.local/client/internal/uicontrol"
	"sync"
	"unsafe"
)

var gate sync.Mutex
var ui uicontrol.Controller

//export HTRequest
func HTRequest(s *C.char) *C.char {
	gate.Lock()
	defer gate.Unlock()
	data, _ := json.Marshal(ui.Request([]byte(C.GoString(s))))
	return C.CString(string(data))
}

//export HTFree
func HTFree(s *C.char) { C.free(unsafe.Pointer(s)) }
func main()            {}
