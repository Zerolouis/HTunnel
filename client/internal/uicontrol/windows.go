//go:build windows && !portable

package uicontrol

import (
	"encoding/json"
	"htunnel.local/client/internal/ipc"
	"regexp"
)

type Controller struct{ conn *ipc.Control }

var reason = regexp.MustCompile("^[A-Z_]{2,60}$")

func (c *Controller) Close() {
	if c.conn != nil {
		c.conn.Close()
		c.conn = nil
	}
}
func (c *Controller) call(r request) Reply {
	if c.conn == nil {
		conn, err := ipc.ConnectDesktop()
		if err != nil {
			if err.Error() == "UNTRUSTED" {
				return fail("UNTRUSTED")
			}
			return fail("OFFLINE")
		}
		c.conn = conn
	}
	var result json.RawMessage
	if err := c.conn.Call(r.Method, r.Params, &result); err != nil {
		if reason.MatchString(err.Error()) {
			return fail(err.Error())
		}
		c.Close()
		return fail("OFFLINE")
	}
	return ok(result)
}
