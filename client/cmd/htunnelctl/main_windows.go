// Windows R3 CLI. Only the daemon holds device keys and application sockets.
package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/term"
	"htunnel.local/client/internal/core"
	"htunnel.local/client/internal/ipc"
)

type object = map[string]any

var input = bufio.NewReaderSize(os.Stdin, 8192)

func secret(prompt string) (string, error) {
	var b []byte
	var err error
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprint(os.Stderr, prompt, ": ")
		b, err = term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
	} else {
		b, err = input.ReadSlice('\n')
	}
	defer clear(b)
	if err != nil {
		return "", errors.New("unable to read secret")
	}
	return string(bytes.TrimRight(b, "\r\n")), nil
}

type view struct {
	Profile string        `json:"profileId"`
	Tunnel  core.Snapshot `json:"tunnel"`
	Leases  []struct {
		ID string `json:"leaseId"`
	} `json:"leases"`
}

func run() error {
	args := os.Args[1:]
	usage := errors.New("usage: htunnel import PROFILE | list [PROFILE] | start PROFILE [SERVICE ...] | attach PROFILE PID [SERVICE ...] | status | watch | stop-all --confirm")
	if len(args) == 0 {
		return usage
	}
	switch args[0] {
	case "status", "watch":
		if len(args) != 1 {
			return usage
		}
	case "list":
		if len(args) > 2 {
			return usage
		}
	case "import":
		if len(args) != 2 {
			return usage
		}
	case "start":
		if len(args) < 2 {
			return usage
		}
	case "attach":
		if len(args) < 3 {
			return usage
		}
	case "stop-all":
		if len(args) != 2 || args[1] != "--confirm" {
			return usage
		}
	default:
		return usage
	}
	c, err := ipc.Connect()
	if err != nil {
		return err
	}
	defer c.Close()
	printCall := func(method string, params object) error {
		var result json.RawMessage
		if err := c.Call(method, params, &result); err != nil {
			return err
		}
		fmt.Println(string(result))
		return nil
	}
	switch args[0] {
	case "status":
		return printCall("status.get", object{})
	case "watch":
		if err = printCall("events.subscribe", object{}); err != nil {
			return err
		}
		for {
			b, err := c.Next()
			if err != nil {
				return err
			}
			fmt.Println(string(b))
		}
	case "stop-all":
		return printCall("session.stopAll", object{"confirm": true})
	case "list":
		if len(args) == 1 {
			return printCall("profile.list", object{})
		}
	case "import":
		invite, err := secret("Invitation")
		if err != nil {
			return err
		}
		return printCall("profile.import", object{"profileId": args[1], "invite": invite})
	}
	profile := args[1]
	var state view
	if err = c.Call("status.get", object{}, &state); err != nil {
		return err
	}
	if state.Profile != profile {
		if len(state.Leases) > 0 {
			return errors.New("PROFILE_BUSY")
		}
		pass := ""
		var profiles struct{ Legacy []string }
		if err = c.Call("profile.list", object{}, &profiles); err != nil {
			return err
		}
		for _, id := range profiles.Legacy {
			if strings.EqualFold(id, profile) {
				pass, err = secret("Legacy device passphrase")
				if err != nil {
					return err
				}
				break
			}
		}
		if err = c.Call("profile.unlock", object{"profileId": profile, "passphrase": pass}, nil); err != nil {
			return err
		}
	}
	if args[0] == "list" {
		return printCall("status.get", object{})
	}
	services := args[2:]
	var pid uint64
	var birth windows.Filetime
	if args[0] == "attach" {
		pid, err = strconv.ParseUint(args[2], 10, 32)
		if err != nil {
			return usage
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			return err
		}
		defer windows.CloseHandle(h)
		var exit, kernel, user windows.Filetime
		if err = windows.GetProcessTimes(h, &birth, &exit, &kernel, &user); err != nil {
			return err
		}
		services = args[3:]
	}
	var lease struct {
		ID        string `json:"leaseId"`
		Endpoints []core.Endpoint
	}
	if err = c.Call("session.acquire", object{"requestId": rand.Text(), "profileId": profile, "required": services}, &lease); err != nil {
		return err
	}
	release := func() { c.Call("session.release", object{"leaseId": lease.ID}, nil) }
	for _, ep := range lease.Endpoints {
		fmt.Printf("BOUND %s %s %s:%d %s\n", ep.ID, ep.Protocol, ep.Host, ep.Port, ep.State)
	}
	if args[0] == "attach" {
		if err = c.Call("session.attachProcess", object{"leaseId": lease.ID, "pid": pid, "startedAtMs": birth.Nanoseconds() / 1e6}, nil); err != nil {
			release()
			return err
		}
		fmt.Println("ATTACHED", pid)
		return nil
	}
	defer release()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	defer signal.Stop(stop)
	var snapshot json.RawMessage
	if err = c.Call("events.subscribe", object{}, &snapshot); err != nil {
		return err
	}
	// Keep the pipe open for the lifetime of this request; exit on revocation.
	updates := make(chan json.RawMessage)
	done := make(chan struct{})
	defer func() {
		close(done)
		c.InterruptRead()
		for range updates {
		}
	}()
	go func() {
		defer close(updates)
		for {
			b, err := c.Next()
			if err != nil {
				return
			}
			select {
			case updates <- b:
			case <-done:
				return
			}
		}
	}()
	previous := ""
	announced := false
	for {
		var v view
		if err = json.Unmarshal(snapshot, &v); err != nil {
			return err
		}
		held := false
		for _, item := range v.Leases {
			if item.ID == lease.ID {
				held = true
			}
		}
		if !held {
			return fmt.Errorf("session ended: %s", v.Tunnel.Reason)
		}
		own := []core.Endpoint{}
		usable := true
		for _, ep := range lease.Endpoints {
			found := false
			for _, mapped := range v.Tunnel.Endpoints {
				if mapped.ID == ep.ID {
					own = append(own, mapped)
					found = mapped.State == "ready" || mapped.State == "standby"
				}
			}
			usable = usable && found
		}
		if usable && !announced {
			fmt.Println("READY")
			announced = true
		}
		data, _ := json.Marshal(own)
		if string(data) != previous {
			fmt.Println("ENDPOINTS", string(data))
			previous = string(data)
		}
		select {
		case <-stop:
			return nil
		case raw, ok := <-updates:
			if !ok {
				return errors.New("daemon disconnected")
			}
			snapshot = raw
		}
	}
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "FAILED", err)
		os.Exit(1)
	}
}
