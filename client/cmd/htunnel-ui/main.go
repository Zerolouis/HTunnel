// Local control records only. Forwarded packets never pass through Dart.
package main

import (
	"bufio"
	"encoding/json"
	"htunnel.local/client/internal/uicontrol"
	"os"
)

func main() {
	var ui uicontrol.Controller
	defer ui.Close()
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 4096), 262144)
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		reply := ui.Request(in.Bytes())
		clear(in.Bytes())
		if err := out.Encode(reply); err != nil {
			return
		}
	}
}
