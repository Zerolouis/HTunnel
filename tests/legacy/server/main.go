// Test-only SSH service. It accepts a single principal and one loopback target.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"time"

	"golang.org/x/crypto/ssh"
)

const backend = "127.0.0.1:45201"

type destination struct {
	Host       string
	Port       uint32
	Source     string
	SourcePort uint32
}

func allowed(data []byte) bool {
	var dst destination
	return ssh.Unmarshal(data, &dst) == nil && dst.Host == "127.0.0.1" && dst.Port == 45201
}

func forward(ch ssh.NewChannel) {
	raw, err := net.DialTimeout("tcp4", backend, 3*time.Second)
	if err != nil {
		ch.Reject(ssh.ConnectionFailed, "service unavailable")
		return
	}
	defer raw.Close()
	upstream := raw.(*net.TCPConn)
	stream, req, err := ch.Accept()
	if err != nil {
		return
	}
	defer stream.Close()
	go ssh.DiscardRequests(req)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, err := io.Copy(upstream, stream); err != nil {
			upstream.Close()
			return
		}
		upstream.CloseWrite()
	}()
	if _, err := io.Copy(stream, upstream); err != nil {
		return
	}
	stream.CloseWrite()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
	}
}

func serve(raw net.Conn, cfg *ssh.ServerConfig) {
	defer raw.Close()
	raw.SetDeadline(time.Now().Add(10 * time.Second))
	conn, opens, req, err := ssh.NewServerConn(raw, cfg)
	if err != nil {
		return
	}
	defer conn.Close()
	raw.SetDeadline(time.Now().Add(time.Hour))
	go ssh.DiscardRequests(req)
	slots := make(chan struct{}, 12)
	for ch := range opens {
		if ch.ChannelType() != "direct-tcpip" || !allowed(ch.ExtraData()) {
			ch.Reject(ssh.Prohibited, "not permitted")
			continue
		}
		select {
		case slots <- struct{}{}:
			go func() { defer func() { <-slots }(); forward(ch) }()
		default:
			ch.Reject(ssh.ResourceShortage, "busy")
		}
	}
}

func read(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	return data
}

func main() {
	listen := flag.String("listen", "127.0.0.1:22222", "IPv4 bind endpoint")
	user := flag.String("user", "", "authorized SSH username")
	flag.Parse()
	if *user == "" {
		log.Fatal("missing -user")
	}
	signer, err := ssh.ParsePrivateKey(read("host"))
	if err != nil {
		log.Fatal(err)
	}
	key, _, _, rest, err := ssh.ParseAuthorizedKey(read("authorized"))
	if err != nil || len(bytes.TrimSpace(rest)) != 0 || key.Type() != ssh.KeyAlgoED25519 || signer.PublicKey().Type() != ssh.KeyAlgoED25519 {
		log.Fatal("expected Ed25519 keys")
	}
	cfg := &ssh.ServerConfig{ServerVersion: "SSH-2.0-HTunnelLab_0.1", MaxAuthTries: 3,
		PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if m.User() != *user || !bytes.Equal(k.Marshal(), key.Marshal()) {
				return nil, errors.New("unauthorized")
			}
			return nil, nil
		}}
	cfg.Ciphers = []string{"aes128-gcm@openssh.com", "chacha20-poly1305@openssh.com", "aes256-gcm@openssh.com"}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp4", *listen)
	if err != nil {
		log.Fatal(err)
	}
	defer ln.Close()
	fmt.Println("LISTEN", ln.Addr())
	slots := make(chan struct{}, 8)
	for {
		raw, err := ln.Accept()
		if err != nil {
			log.Fatal(err)
		}
		select {
		case slots <- struct{}{}:
			go func() { defer func() { <-slots }(); serve(raw, cfg) }()
		default:
			raw.Close()
		}
	}
}
