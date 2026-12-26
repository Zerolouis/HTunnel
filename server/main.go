package main

import (
	"flag"
	"fmt"
	"golang.org/x/crypto/ssh"
	"log"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

func must(e error) {
	if e != nil {
		log.Fatal(e)
	}
}

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: tunnelsrv init | serve | group-create --name NAME --apps ID,... | group-export --name NAME [--host HOST --port PORT] | devices | revoke ID")
	}
	if os.Args[1] == "init" {
		initFiles()
		return
	}
	c, e := loadConfig()
	must(e)
	switch os.Args[1] {
	case "devices":
		must(c.State.list())
		return
	case "revoke":
		if len(os.Args) != 3 {
			log.Fatal("missing ID")
		}
		must(c.State.revoke(os.Args[2]))
		return
	case "group-create":
		fs := flag.NewFlagSet("group-create", flag.ExitOnError)
		name := fs.String("name", "", "group name")
		apps := fs.String("apps", "", "comma-separated application IDs")
		fs.Parse(os.Args[2:])
		must(c.saveGroup(PermissionGroup{Name: *name, Apps: strings.Split(*apps, ",")}, 0))
		return
	}
	raw, e := os.ReadFile(c.HostKey)
	must(e)
	signer, e := ssh.ParsePrivateKey(raw)
	must(e)
	if signer.PublicKey().Type() != ssh.KeyAlgoED25519 {
		log.Fatal("expected Ed25519 host key")
	}
	switch os.Args[1] {
	case "serve":
		must(serve(c, signer))
	case "group-export":
		fs := flag.NewFlagSet("group-export", flag.ExitOnError)
		format := fs.String("format", "v2", "v2 (Base64URL) or v1 (legacy)")
		host := fs.String("host", "127.0.0.1", "public hostname")
		port := fs.Int("port", 22222, "public port")
		name := fs.String("name", "", "group name")
		service := fs.String("default-service", "", "optional default service ID")
		fs.Parse(os.Args[2:])
		if *format != "v1" && *format != "v2" {
			log.Fatal("invalid link format")
		}
		if *host == "" || *port < 1 || *port > 65535 {
			log.Fatal("invalid endpoint")
		}
		idx := slices.IndexFunc(c.Groups, func(g PermissionGroup) bool { return g.Name == *name })
		if idx < 0 {
			log.Fatal("unknown group")
		}
		group := c.Groups[idx]
		q := url.Values{"h": {*host}, "p": {strconv.Itoa(*port)}, "fp": {digest(signer.PublicKey().Marshal())}}
		if *service != "" {
			if !slices.Contains(group.Apps, *service) {
				log.Fatal("unknown default service")
			}
			q.Set("s", *service)
		}
		link, err := c.exportURL(q, group.ID)
		must(err)
		fmt.Println(encodeLink(link, *format))
	default:
		log.Fatal("unknown command")
	}
}
