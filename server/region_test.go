package main

import (
	"net/netip"
	"os"
	"testing"
)

func TestRegionFormatting(t *testing.T) {
	for raw, want := range map[string]string{
		"中国|浙江省|杭州市|电信|CN":                 "杭州电信",
		"中国|北京市|北京市|中国移动|CN":               "北京移动",
		"中国|广东省|0|联通|CN":                   "广东联通",
		"中国|浙江省|宁波市|0|CN":                  "宁波",
		"Japan|Tokyo|Tokyo|Example ISP|JP": "Tokyo Example ISP",
		"0|0|0|0|0":                        "归属地未知",
		"bad data":                         "归属地未知",
	} {
		if got := formatRegion(raw).Network; got != want {
			t.Errorf("%q => %q", raw, got)
		}
	}
	for addr, want := range map[string]string{
		"::ffff:10.20.0.2": "局域网", "127.0.0.1": "本机回环", "100.64.1.2": "运营商共享地址", "8.8.8.8": "未加载地址库",
	} {
		if got := locateClient(nil, netip.MustParseAddr(addr)); got.Network != want {
			t.Errorf("%v => %v", addr, got)
		}
	}
}

func TestConnectionRegions(t *testing.T) {
	p := setupPanel(t)
	p.recent = []connectionRow{{Source: "10.20.0.42:45000"}}
	row := panelRequest(t, p, "connections", nil, "", 200)["recent"].([]any)[0].(map[string]any)
	if row["network"] != "局域网" {
		t.Fatal(row)
	}
	if err := os.WriteFile("truncated.xdb", make([]byte, 524550), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadRegions("truncated.xdb"); err == nil {
		t.Fatal("bad database accepted")
	}
}

func TestOfflineRegionData(t *testing.T) {
	path := os.Getenv("HTUNNEL_TEST_XDB")
	if path == "" {
		t.Skip("set HTUNNEL_TEST_XDB to the documented IPv4 snapshot")
	}
	b, err := loadRegions(path)
	if err != nil {
		t.Fatal(err)
	}
	p := adminPanel{regions: b}
	active := []connectionRow{{Source: "8.8.8.8:2000"}}
	recent := []connectionRow{{Source: "8.8.8.8:2100"}}
	p.annotateRegions(active, recent)
	if active[0].Network == "" || active[0].Region == "" || active[0].clientRegion != recent[0].clientRegion {
		t.Fatalf("unexpected IP metadata: %+v", active[0].clientRegion)
	}
}
