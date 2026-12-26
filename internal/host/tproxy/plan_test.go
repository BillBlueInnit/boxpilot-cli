package tproxy

import (
	"runtime"
	"strings"
	"testing"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
)

func TestPreference(t *testing.T) {
	for _, tt := range []struct {
		tp, tun bool
		want    string
	}{{true, true, "tproxy"}, {true, false, "tproxy"}, {false, true, "tun"}, {false, false, "off"}} {
		caps := Capabilities{TProxy: tt.tp, Tunnel: tt.tun}
		got, e := caps.Resolve("auto")
		if e != nil || got != tt.want {
			t.Fatalf("%+v got %s %v", tt, got, e)
		}
		if _, e = caps.Resolve("tproxy"); (e == nil) != tt.tp {
			t.Fatal("explicit mode silently downgraded")
		}
	}
	if runtime.GOOS == "windows" && Detect(model.Default()).TProxy {
		t.Fatal("Windows cannot use TProxy")
	}
}

func TestDNSAndSSHOrder(t *testing.T) {
	p := Plan{Port: 7893, V6: true, LAN: "br-lan"}
	for _, v := range []struct{ rules, reply, dns, private string }{{p.NFT(), "ct direction reply", "th dport 53", "100.64.0.0/10"}, {p.Restore("-4"), "--ctdir REPLY", "--dport 53", "100.64.0.0/10"}, {p.Restore("-6"), "--ctdir REPLY", "--dport 53", "fc00::/7"}} {
		if !strings.Contains(v.rules, "br-lan") || !strings.Contains(v.rules, "0x1ed4") || !strings.Contains(v.rules, "0x1ed5") || !strings.Contains(v.rules, "7893") {
			t.Fatal(v.rules)
		}
		x, y, z := strings.Index(v.rules, v.reply), strings.Index(v.rules, v.dns), strings.Index(v.rules, v.private)
		if x < 0 || y < x || z < y {
			t.Fatal(v.rules)
		}
	}
	if strings.Contains(p.Restore("-6"), "BROADCAST") {
		t.Fatal("IPv6 does not accept broadcast matching")
	}
	p.LAN = ""
	p.V6 = false
	if strings.Contains(p.NFT(), "tproxy ip6") || !strings.Contains(p.NFT(), "iifname != \"lo\"") {
		t.Fatal("local scope")
	}
}

func TestRejectUnsafeLANName(t *testing.T) {
	p := model.Default()
	p.LANIf = "br0\nbad"
	if p.Validate() == nil {
		t.Fatal("accepted invalid interface")
	}
}
