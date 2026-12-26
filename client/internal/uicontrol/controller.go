package uicontrol

import "encoding/json"

type request struct {
	Method       string
	Params       json.RawMessage
	Root, Secret string
}
type Reply struct {
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

func fail(code string) Reply { return Reply{Error: code} }
func ok(result any) Reply    { return Reply{Result: result} }
func (c *Controller) Request(raw []byte) Reply {
	var r request
	if len(raw) > 262144 || json.Unmarshal(raw, &r) != nil {
		return fail("INVALID_PARAMS")
	}
	switch r.Method {
	case "profile.list", "profile.import", "profile.unlock", "profile.migrate", "profile.delete", "session.acquire", "session.release", "status.get", "session.stopAll":
		return c.call(r)
	}
	return fail("METHOD_NOT_FOUND")
}
