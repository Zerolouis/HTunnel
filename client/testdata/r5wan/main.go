// Test-only Linux driver for the same core used by the Windows daemon.
package main

import (
	"bufio"
	"fmt"
	"os"
	"time"

	"htunnel.local/client/internal/core"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "WAN driver failed")
		os.Exit(1)
	}
}

func run() error {
	in := bufio.NewScanner(os.Stdin)
	if !in.Scan() {
		return fmt.Errorf("missing passphrase")
	}
	pass := in.Bytes()
	engine, err := core.Unlock("profile", pass)
	clear(pass)
	if err != nil {
		return err
	}
	defer engine.Close()
	ids, eps, err := engine.Acquire(os.Args[1:], nil)
	if err != nil {
		return err
	}
	defer engine.Release(ids)
	for _, ep := range eps {
		fmt.Printf("BOUND %s %s 127.0.0.1:%d\n", ep.ID, ep.Protocol, ep.Port)
	}
	deadline := time.Now().Add(12 * time.Second)
	for {
		online := true
		lanes := engine.Status().Lanes
		for _, ep := range eps {
			// Bulk connects on the first download, after the idle sample.
			if ep.Lane != "bulk" && lanes[ep.Lane].State != "online" {
				online = false
			}
		}
		if online {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("lane timeout")
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Println("READY")
	in.Scan()
	return nil
}
