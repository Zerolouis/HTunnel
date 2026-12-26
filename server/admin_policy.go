package main

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"regexp"

	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

var tokenPattern = regexp.MustCompile("^[A-Za-z0-9_-]{43}$")

func reloadable(old, next *Config) bool {
	for _, service := range next.Services {
		if adminTarget(service.Target) {
			return false
		}
	}
	a, b := old.Limits, next.Limits
	a.Mbps, a.Sessions = b.Mbps, b.Sessions
	return next.Listen == old.Listen && next.State == old.State && next.HostKey == old.HostKey && a == b
}

func replacePolicy(path string, data []byte) error {
	tmp, err := os.CreateTemp(".", ".htunnel-policy-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
func savePolicy(next *Config) error {
	data, err := yaml.Marshal(next)
	if err != nil {
		return errors.New("无法编码配置")
	}
	if _, err = parseConfig(data); err != nil {
		return errors.New("请检查 ID 是否重复、后端是否为内网 IPv4、端口与权限组是否合法")
	}
	stat, err := os.Lstat("config.yaml")
	if err != nil || !stat.Mode().IsRegular() {
		return errors.New("配置文件不可写或为符号链接")
	}
	old, err := os.ReadFile("config.yaml")
	if err != nil || digest(old) != next.Revision {
		return errors.New("配置已变化，请刷新后重试")
	}
	if replacePolicy("config.yaml.bak", old) != nil || replacePolicy("config.yaml", data) != nil {
		return errors.New("无法备份或写入配置")
	}
	return nil
}

func (p *adminPanel) endpoint() (url.Values, error) {
	host, port, err := net.SplitHostPort(p.public)
	n, e := strconv.Atoi(port)
	if err != nil || e != nil || n < 1 || n > 65535 || strings.TrimSpace(host) == "" {
		return nil, errors.New("请先在服务端设置公网域名与端口")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("公网域名无法解析")
	}
	for _, ip := range ips {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() {
			return nil, errors.New("公网域名指向了本地或私有地址")
		}
	}
	return url.Values{"h": {host}, "p": {port}, "fp": {p.pin}}, nil
}
