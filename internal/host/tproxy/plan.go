// Package tproxy produces a reproducible network plan. It never flushes shared tables.
package tproxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
)

type Plan struct {
	NAT     []string `json:"nat,omitempty"`
	Backend string   `json:"backend"`
	Port    int      `json:"port"`
	V6      bool     `json:"ipv6"`
	LAN     string   `json:"lan_interface,omitempty"`
	Table   int      `json:"table"`
}

const Bypass = 0x1ed4

const Capture = 0x1ed5

const prefix = "bp_cli"

type Capabilities struct {
	TProxy    bool   `json:"tproxy"`
	Tunnel    bool   `json:"tun"`
	Reason    string `json:"tproxy_detail"`
	TunReason string `json:"tun_detail"`
	Plan      Plan   `json:"plan"`
}

func (c Capabilities) Prefer() string {
	if c.TProxy {
		return "tproxy"
	}
	if c.Tunnel {
		return "tun"
	}
	return "off"
}

func (c Capabilities) Resolve(access string) (string, error) {
	if access == "auto" {
		return c.Prefer(), nil
	}
	if access == "tun" && !c.Tunnel {
		return "", fmt.Errorf("TUN unavailable: %s", c.TunReason)
	}
	if access == "tproxy" && !c.TProxy {
		return "", fmt.Errorf("TProxy unavailable: %s", c.Reason)
	}
	return access, nil
}

func run(input, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = strings.NewReader(input)
	b, e := cmd.CombinedOutput()
	if e != nil {
		return string(b), fmt.Errorf("%s %s: %w %s", bin, strings.Join(args, " "), e, strings.TrimSpace(string(b)))
	}
	return string(b), nil
}

func Detect(p model.Profile) Capabilities {
	c := Capabilities{Reason: "Linux required", TunReason: "TUN not supported on this platform"}
	switch runtime.GOOS {
	case "windows":
		c.Tunnel, c.TunReason = tunAvailable()
		return c
	case "freebsd", "openbsd":
		c.Tunnel = os.Geteuid() == 0
		c.TunReason = "requires a privileged sing-box process"
		if c.Tunnel {
			c.TunReason = "privileged"
		}
		return c
	case "linux":
	default:
		return c
	}
	c.Tunnel, c.TunReason = tunAvailable()
	plan := Plan{Port: p.Transparent, V6: p.IPv6, LAN: p.LANIf, Table: 20165}
	c.Plan = plan
	if e := p.Validate(); e != nil {
		c.Reason = e.Error()
		return c
	}
	if plan.LAN != "" {
		if i, e := net.InterfaceByName(plan.LAN); e != nil || i.Flags&net.FlagLoopback != 0 {
			c.Reason = "LAN interface not available"
			return c
		}
	}
	if !admin() {
		c.Reason = "requires CAP_NET_ADMIN in this network namespace"
		return c
	}
	for _, af := range plan.families() {
		if _, e := run("", "ip", af, "rule", "show"); e != nil {
			c.Reason = e.Error()
			return c
		}
	}
	plan.Backend = "nft"
	if _, err := run(plan.NFT(), "nft", "--check", "-f", "-"); err != nil {
		plan.Backend = "iptables"
		for _, af := range plan.families() {
			bin := xt(af)
			if _, e := run(plan.Restore(af), bin+"-restore", "--test", "--noflush"); e != nil {
				c.Reason = fmt.Sprintf("nft: %v; %s: %v", err, bin, e)
				return c
			}
		}
	}
	for _, af := range plan.families() {
		if _, e := run("", xt(af), "-t", "nat", "-S", "OUTPUT"); e == nil {
			plan.NAT = append(plan.NAT, af)
		}
	}
	c.TProxy = true
	c.Plan = plan
	c.Reason = plan.Backend + " ready"
	return c
}

func (p Plan) families() []string {
	if p.V6 {
		return []string{"-4", "-6"}
	}
	return []string{"-4"}
}

func xt(af string) string {
	if af == "-6" {
		return "ip6tables"
	}
	return "iptables"
}

func cidrs(v6 bool) []string {
	if v6 {
		return strings.Fields("::1/128 fc00::/7 fe80::/10 ff00::/8")
	}
	return strings.Fields("0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 224.0.0.0/4 240.0.0.0/4")
}

func (p Plan) NFT() string {
	var b strings.Builder
	fmt.Fprintf(&b, "table inet %s {\n", prefix)
	for _, pre := range []bool{true, false} {
		if pre {
			b.WriteString(" chain pre {\n type filter hook prerouting priority mangle; policy accept;\n")
			if p.LAN == "" {
				b.WriteString(" iifname != \"lo\" return\n")
			} else {
				fmt.Fprintf(&b, " iifname != { \"lo\", %q } return\n", p.LAN)
			}
		} else {
			b.WriteString(" chain out {\n type route hook output priority mangle; policy accept;\n")
		}
		b.WriteString(" meta mark 0x1ed4 return\n ct direction reply return\n meta l4proto != { tcp, udp } return\n ip daddr 127.0.0.0/8 return\n ip6 daddr ::1 return\n")
		if pre {
			b.WriteString(" meta mark != 0x1ed5 fib daddr type { local, broadcast, anycast, multicast } return\n")
		} else {
			b.WriteString(" fib daddr type { local, broadcast, anycast, multicast } return\n")
		}
		for _, af := range p.families() {
			family, ip, addr := "ipv4", "ip", "127.0.0.1"
			if af == "-6" {
				family, ip, addr = "ipv6", "ip6", "[::1]"
			}
			action := "meta mark set 0x1ed5 accept"
			if pre {
				action = fmt.Sprintf("tproxy %s to %s:%d ", ip, addr, p.Port) + action
			}
			match := " meta nfproto " + family + " meta l4proto { tcp, udp } "
			fmt.Fprintf(&b, "%sth dport 53 %s\n %s daddr { %s } return\n%s%s\n", match, action, ip, strings.Join(cidrs(af == "-6"), ", "), match, action)
		}
		b.WriteString(" }\n")
	}
	b.WriteString("}\n")
	return b.String()
}

// Restore uses private chains, including a NAT exemption for our two marks.
func (p Plan) Restore(af string) string {
	var b strings.Builder
	b.WriteString("*mangle\n:BPCLI_OUT - [0:0]\n:BPCLI_PRE - [0:0]\n")
	ip, loop := "127.0.0.1", "127.0.0.0/8"
	if af == "-6" {
		ip, loop = "::1", "::1/128"
	}
	for _, chain := range []string{"BPCLI_OUT", "BPCLI_PRE"} {
		add := func(rule string) { fmt.Fprintf(&b, "-A %s %s\n", chain, rule) }
		add("-m mark --mark 0x1ed4 -j RETURN")
		add("-m conntrack --ctdir REPLY -j RETURN")
		add("-d " + loop + " -j RETURN")
		extra := ""
		if chain == "BPCLI_PRE" {
			extra = "-m mark ! --mark 0x1ed5 "
		}
		types := "LOCAL,BROADCAST,ANYCAST,MULTICAST"
		if af == "-6" {
			types = "LOCAL,ANYCAST,MULTICAST"
		}
		add(extra + "-m addrtype --dst-type " + types + " -j RETURN")
		for _, dns := range []bool{true, false} {
			if !dns {
				for _, cidr := range cidrs(af == "-6") {
					add("-d " + cidr + " -j RETURN")
				}
			}
			for _, proto := range []string{"tcp", "udp"} {
				rule := "-p " + proto + " "
				if dns {
					rule += "--dport 53 "
				}
				if chain == "BPCLI_PRE" {
					add(rule + fmt.Sprintf("-j TPROXY --on-ip %s --on-port %d --tproxy-mark 0x1ed5", ip, p.Port))
				} else {
					add(rule + "-j MARK --set-mark 0x1ed5")
					add(rule + "-j ACCEPT")
				}
			}
		}
	}
	b.WriteString("-A PREROUTING -i lo -j BPCLI_PRE\n")
	if p.LAN != "" {
		fmt.Fprintf(&b, "-A PREROUTING -i %s -j BPCLI_PRE\n", p.LAN)
	}
	b.WriteString("-A OUTPUT -j BPCLI_OUT\nCOMMIT\n")
	return b.String()
}

func (p Plan) CheckFree() error {
	for _, af := range p.families() {
		rules, e := run("", "ip", af, "rule", "show")
		if e != nil {
			return e
		}
		table := fmt.Sprint(p.Table)
		if strings.Contains(rules, "0x1ed5") || strings.Contains(rules, "0x1ed4") || strings.Contains(rules, table) {
			return errors.New("mark or policy priority conflict")
		}
		routes, e := run("", "ip", af, "route", "show", "table", "all")
		if e != nil {
			return e
		}
		if strings.Contains(routes, "table "+table) {
			return errors.New("policy table in use")
		}
		if slices.Contains(p.NAT, af) {
			v, e := run("", xt(af), "-t", "nat", "-S", "OUTPUT")
			if e != nil {
				return e
			}
			if strings.Contains(v, "boxpilot-cli") {
				return errors.New("unowned NAT exemption exists")
			}
		}
		if p.Backend == "iptables" {
			v, e := run("", xt(af), "-t", "mangle", "-S")
			if e != nil {
				return e
			}
			if strings.Contains(v, "BPCLI_") {
				return errors.New("iptables chains already exist")
			}
		}
	}
	if p.Backend == "nft" {
		out, e := run("", "nft", "list", "tables")
		if e != nil {
			return e
		}
		if strings.Contains(out, "table inet "+prefix) {
			return errors.New("nft table already exists")
		}
	}
	return nil
}
