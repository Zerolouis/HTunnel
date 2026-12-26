package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"golang.org/x/term"
	"htunnel.local/client/internal/core"
)

func main() {
	if err := run(); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "FAILED", err)
		os.Exit(1)
	}
}
func run() error {
	args := os.Args[1:]
	if len(args) < 2 || len(args) > 3 || (args[0] != "import" && args[0] != "list" && args[0] != "start") || (len(args) == 3 && args[0] != "start") {
		return errors.New("usage: htunnel import|list|start PROFILE_DIR [SERVICE_ID for start]")
	}
	r := bufio.NewReaderSize(os.Stdin, 8192)
	read := func(title string) ([]byte, error) {
		if term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Fprint(os.Stderr, title, ": ")
			defer fmt.Fprintln(os.Stderr)
			return term.ReadPassword(int(os.Stdin.Fd()))
		}
		line, err := r.ReadSlice('\n')
		if err != nil {
			return nil, io.ErrUnexpectedEOF
		}
		return []byte(strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")), nil
	}
	var link []byte
	var err error
	if args[0] == "import" {
		link, err = read("Invite")
		if err != nil {
			return err
		}
		defer clear(link)
	}
	pass, err := read("Device passphrase")
	if err != nil {
		return err
	}
	defer clear(pass)
	if args[0] == "import" {
		p, e := core.Register(args[1], string(link), pass)
		if e != nil {
			return e
		}
		fmt.Println("REGISTERED", p.Device)
		return nil
	}
	s, m, err := core.Open(args[1], pass)
	clear(pass)
	if err != nil {
		return err
	}
	defer s.Close()
	if args[0] == "list" {
		if _, err = s.Ping(); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	id := ""
	if len(args) == 3 {
		id = args[2]
	}
	return s.Serve(ctx, m, id, func(v core.Service, port int) {
		fmt.Printf("BOUND %s tcp 127.0.0.1:%d\nREADY\n", v.ID, port)
	})
}
