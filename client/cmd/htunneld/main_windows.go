// "run" hosts the user daemon; "serve" and "probe" retain the R0 test endpoint.
package main

import (
	"context"
	"crypto/rand"
	"flag"
	"fmt"
	"htunnel.local/client/internal/ipc"
	"net"
	"os"
	"os/signal"
	"strconv"
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "run" {
		f := flag.NewFlagSet("run", flag.ExitOnError)
		profiles := f.String("profiles", "", "absolute profile directory for an isolated run")
		auto := f.Bool("auto", false, "exit when idle")
		f.Parse(args[1:])
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()
		if err := ipc.ServeDaemon(ctx, *profiles, *auto); err != nil {
			fmt.Fprintln(os.Stderr, "daemon failed:", err)
			os.Exit(2)
		}
		return
	}
	if len(args) == 4 && args[0] == "probe" {
		pid, err := strconv.ParseUint(args[2], 10, 32)
		if err == nil {
			err = ipc.Probe(args[1], uint32(pid), args[3])
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(args) != 1 || args[0] != "serve" {
		fmt.Fprintln(os.Stderr, "usage: htunneld run [--auto] | serve | probe CASES PID INSTANCE")
		os.Exit(1)
	}
	l, name, err := ipc.Listen()
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot acquire named pipe:", err)
		os.Exit(2)
	}
	defer l.Close()
	instance := rand.Text()
	fmt.Println("READY", name, os.Getpid(), instance)
	slots := make(chan struct{}, 16)
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
			go func(conn net.Conn) {
				defer func() { <-slots }()
				if ipc.VerifyClient(conn) != nil {
					conn.Close()
					return
				}
				ipc.Serve(conn, instance)
			}(c)
		default:
			c.Close()
		}
	}
}
