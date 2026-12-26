package main

import (
	"errors"
	"io"
	"net/netip"
	"os"
	"strings"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
)

// The optional database belongs to the admin panel, never the forwarding path.
func loadRegions(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const maxSize = 32 << 20
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= xdb.XdbBufferMinBytes || info.Size() > maxSize {
		return nil, errors.New("invalid region database size")
	}
	b := make([]byte, info.Size())
	if _, err = io.ReadFull(f, b); err != nil {
		return nil, err
	}
	h, err := xdb.LoadHeaderFromBuff(b)
	if err != nil {
		return nil, err
	}
	v, err := xdb.VersionFromHeader(h)
	if err != nil || v != xdb.IPv4 || h.Version != xdb.Structure30 ||
		h.RuntimePtrBytes != 4 || h.IndexPolicy != xdb.VectorIndexPolicy ||
		h.StartIndexPtr < xdb.XdbBufferMinBytes || h.EndIndexPtr < h.StartIndexPtr ||
		int64(h.EndIndexPtr)+int64(v.SegmentIndexSize) > int64(len(b)) {
		return nil, errors.New("expected a complete IPv4 v3 region database")
	}
	return b, nil
}

type clientRegion struct {
	Network string `json:"network"`
	Region  string `json:"region"`
}

func formatRegion(raw string) clientRegion {
	parts := strings.Split(raw, "|")
	if len(parts) != 5 {
		return clientRegion{Network: "归属地未知"}
	}
	// ip2region v3: country | province | city | ISP | ISO code.
	var fields []string
	for i, s := range parts[:4] {
		s = strings.TrimSpace(s)
		if s == "0" || s == "未知" || s == "-" {
			s = ""
		}
		parts[i] = s
		if s != "" && (len(fields) == 0 || s != fields[len(fields)-1]) {
			fields = append(fields, s)
		}
	}
	if len(fields) == 0 {
		return clientRegion{Network: "归属地未知"}
	}
	full := strings.Join(fields, " · ")
	place := parts[2]
	if place == "" {
		place = parts[1]
	}
	if place == "" {
		place = parts[0]
	}
	isp := parts[3]
	if parts[4] == "CN" || parts[0] == "中国" {
		place = strings.TrimSuffix(strings.TrimSuffix(place, "市"), "省")
		switch isp {
		case "中国移动", "中国电信", "中国联通", "中国广电":
			isp = strings.TrimPrefix(isp, "中国")
		}
		switch isp {
		case "移动", "电信", "联通", "广电", "铁通", "教育网":
			return clientRegion{place + isp, full}
		}
	}
	return clientRegion{strings.TrimSpace(place + " " + isp), full}
}

var sharedNetwork = netip.MustParsePrefix("100.64.0.0/10")

func locateClient(search *xdb.Searcher, ip netip.Addr) clientRegion {
	ip = ip.Unmap()
	switch {
	case !ip.IsValid():
		return clientRegion{Network: "归属地未知"}
	case ip.IsLoopback():
		return clientRegion{Network: "本机回环"}
	case ip.IsPrivate():
		return clientRegion{Network: "局域网"}
	case sharedNetwork.Contains(ip):
		return clientRegion{Network: "运营商共享地址"}
	case ip.IsLinkLocalUnicast():
		return clientRegion{Network: "链路本地"}
	case !ip.IsGlobalUnicast() || !ip.Is4():
		return clientRegion{Network: "归属地未知"}
	case search == nil:
		return clientRegion{Network: "未加载地址库"}
	}
	raw, err := search.Search(ip.AsSlice())
	if err != nil {
		return clientRegion{Network: "归属地未知"}
	}
	return formatRegion(raw)
}

// Each request has its own searcher (mutable IO counters). Only the immutable
// buffer is shared. Look up each peer once after releasing the host lock.
func (p *adminPanel) annotateRegions(groups ...[]connectionRow) {
	var search *xdb.Searcher
	if len(p.regions) > 0 {
		search, _ = xdb.NewWithBuffer(xdb.IPv4, p.regions)
	}
	seen := make(map[netip.Addr]clientRegion)
	for _, rows := range groups {
		for i := range rows {
			addr, _ := netip.ParseAddrPort(rows[i].Source)
			ip := addr.Addr()
			loc, ok := seen[ip]
			if !ok {
				loc = locateClient(search, ip)
				seen[ip] = loc
			}
			rows[i].clientRegion = loc
		}
	}
}
