package singbox

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/BillBlueInnit/boxpilot-cli/internal/host/tproxy"
	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
	"github.com/BillBlueInnit/boxpilot-cli/internal/rules"
)

type M = model.Object

func dns(addr, tag, detour string) (M, error) {
	if addr == "local" {
		return M{"type": "local", "tag": tag}, nil
	}
	if !strings.Contains(addr, "://") {
		if net.ParseIP(addr) != nil && strings.Contains(addr, ":") {
			addr = "[" + addr + "]"
		}
		addr = "udp://" + addr
	}
	u, e := url.Parse(addr)
	if e != nil || u.Hostname() == "" || !slices.Contains([]string{"https", "tls", "quic", "udp", "tcp"}, u.Scheme) {
		return nil, errors.New("invalid DNS endpoint")
	}
	d := M{"tag": tag, "type": u.Scheme, "server": u.Hostname()}
	if u.Port() != "" {
		n, _ := strconv.Atoi(u.Port())
		d["server_port"] = n
	}
	if u.Path != "" && u.Scheme == "https" {
		d["path"] = u.Path
	}
	if detour != "" {
		d["detour"] = detour
	}
	if net.ParseIP(u.Hostname()) == nil {
		d["domain_resolver"] = "dns-local"
	}
	return d, nil
}

func Selector(tag string, options []string, p model.Profile) M {
	m := M{"type": "selector", "tag": tag, "outbounds": options, "interrupt_exist_connections": false}
	if slices.Contains(options, p.Selected[tag]) {
		m["default"] = p.Selected[tag]
	}
	return m
}

func Build(p model.Profile, custom, dir, access string, minor int) (M, error) {
	if e := p.Validate(); e != nil {
		return nil, e
	}
	if minor < 12 {
		return nil, errors.New("sing-box 1.12+ required")
	}
	if !slices.Contains([]string{"tun", "off", "tproxy"}, access) {
		return nil, errors.New("resolve access before compilation")
	}
	nodes := p.Nodes()
	if len(nodes) == 0 {
		return nil, errors.New("no enabled nodes")
	}
	text, e := rules.Text(custom)
	if e != nil {
		return nil, e
	}
	owners := map[string]int{}
	for i, r := range p.Routes {
		if r.Exclusive {
			if !strings.HasPrefix(r.Target, "node:") {
				return nil, errors.New("only fixed nodes can be exclusive")
			}
			id := r.Target[5:]
			if _, ok := owners[id]; ok {
				return nil, errors.New("duplicate exclusive node")
			}
			owners[id] = i
		}
	}
	out := []M{{"type": "direct", "tag": "direct"}}
	var ep []M
	available := map[string]bool{"direct": true, "reject": true}
	var all, auto []string
	groups := map[string][]string{}
	for _, n := range nodes {
		if n.ID == "" || n.Out == nil || available[n.ID] {
			return nil, errors.New("invalid node identity")
		}
		m := maps.Clone(n.Out)
		m["tag"] = n.ID
		available[n.ID] = true
		if m["type"] == "wireguard" {
			ep = append(ep, m)
		} else {
			out = append(out, m)
		}
		if _, ok := owners[n.ID]; ok {
			continue
		}
		all = append(all, n.ID)
		if !slices.Contains(p.Exclude, n.ID) {
			auto = append(auto, n.ID)
		}
		groups["sub:"+n.Source] = append(groups["sub:"+n.Source], n.ID)
		for name, pool := range p.Pools {
			if pool.Accept(n) {
				groups["pool:"+name] = append(groups["pool:"+name], n.ID)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		out = append(out, Selector(name, groups[name], p))
		available[name] = true
	}
	var opts []string
	if len(auto) > 0 {
		out = append(out, Selector("Auto", auto, p))
		opts = append(opts, "Auto")
		available["Auto"] = true
	}
	for _, s := range p.Sources {
		if len(groups["sub:"+s.ID]) > 0 {
			opts = append(opts, "sub:"+s.ID)
		}
	}
	opts = append(opts, all...)
	if len(opts) > 0 {
		out = append(out, Selector("Proxy", opts, p))
		available["Proxy"] = true
	}
	listen := "127.0.0.1"
	if p.Share {
		listen = "::"
	}
	ins := []M{{"type": "mixed", "tag": "mixed-in", "listen": listen, "listen_port": p.Port}}
	switch access {
	case "tproxy":
		addr := "127.0.0.1"
		if p.IPv6 {
			addr = "::"
		}
		ins = append(ins, M{"type": "tproxy", "tag": "tproxy-in", "listen": addr, "listen_port": p.Transparent})
	case "tun":
		addresses := []string{"172.19.0.1/30"}
		if p.IPv6 {
			addresses = append(addresses, "fdfe:dcba:9876::1/126")
		}
		t := M{"type": "tun", "tag": "tun-in", "interface_name": "BoxPilotCLI", "address": addresses, "mtu": p.MTU, "auto_route": true, "strict_route": p.Strict}
		if minor < 15 || p.Stack == "system" {
			t["stack"] = p.Stack
		}
		ins = append(ins, t)
	}
	var routes []M
	if len(all) > 0 {
		var users []M
		for i := range 8 {
			tag := fmt.Sprintf("probe-%d", i)
			out = append(out, Selector(tag, all, p))
			users = append(users, M{"username": tag, "password": p.Secret})
			routes = append(routes, M{"inbound": []string{"probe-in"}, "auth_user": []string{tag}, "outbound": tag})
		}
		ins = append(ins, M{"type": "mixed", "tag": "probe-in", "listen": "127.0.0.1", "listen_port": p.Probe, "users": users})
	}
	routes = append(routes, M{"action": "sniff"}, M{"protocol": "dns", "action": "hijack-dns"})
	if p.BlockQUIC {
		routes = append(routes, M{"protocol": "quic", "action": "reject"})
	}
	if !p.UDP {
		routes = append(routes, M{"network": "udp", "outbound": "direct"})
	}
	routes = append(routes, M{"ip_is_private": true, "outbound": "direct"}, M{"clash_mode": "Direct", "outbound": "direct"})
	target := func(r M, dst string, index int) error {
		if dst == "proxy" {
			dst = "Proxy"
		}
		if dst == "block" {
			dst = "reject"
		}
		if strings.HasPrefix(dst, "node:") {
			dst = dst[5:]
		}
		if owner, ok := owners[dst]; ok && owner != index {
			dst = "reject"
		}
		if dst == "reject" || !available[dst] {
			if !available[dst] && dst != "Proxy" && dst != "Auto" && !strings.HasPrefix(dst, "pool:") && !strings.HasPrefix(dst, "sub:") && len(dst) != 20 {
				return fmt.Errorf("unknown rule target %q", dst)
			}
			r["action"] = "reject"
		} else {
			r["outbound"] = dst
		}
		routes = append(routes, r)
		return nil
	}
	_ = target(M{"clash_mode": "Global"}, "Proxy", -1)
	var sets []M
	known := map[string]bool{}
	for _, s := range p.Sets {
		if s.Disabled || s.File == "" {
			continue
		}
		if filepath.Base(s.File) != s.File {
			return nil, errors.New("invalid rule set path")
		}
		path := filepath.Join(dir, "rules", s.File)
		if _, e := os.Stat(path); e != nil {
			return nil, e
		}
		format := "source"
		if strings.HasSuffix(path, ".srs") {
			format = "binary"
		}
		sets = append(sets, M{"type": "local", "tag": s.ID, "format": format, "path": path})
		known[s.ID] = true
	}
	for i, r := range append(slices.Clone(p.Routes), text...) {
		var parts []M
		for _, k := range slices.Sorted(maps.Keys(r.Match)) {
			m, e := rules.Field(k, r.Match[k])
			if e != nil {
				return nil, e
			}
			if tags, ok := m["rule_set"].([]string); ok {
				for _, t := range tags {
					if !known[t] {
						return nil, fmt.Errorf("rule set %q not cached", t)
					}
				}
			}
			parts = append(parts, m)
		}
		if len(parts) == 0 {
			return nil, errors.New("empty match")
		}
		m := parts[0]
		if len(parts) > 1 {
			mode := "and"
			if r.Any {
				mode = "or"
			}
			m = M{"type": "logical", "mode": mode, "rules": parts}
		}
		if err := target(m, r.Target, i); err != nil {
			return nil, err
		}
	}
	for _, s := range p.Sets {
		if known[s.ID] && s.Target != "" {
			if e := target(M{"rule_set": []string{s.ID}}, s.Target, -1); e != nil {
				return nil, e
			}
		}
	}
	if hosts := rules.Preset(p.Preset); len(hosts) > 0 {
		_ = target(M{"domain_suffix": hosts}, "Proxy", -1)
	}
	dr := []M{{"clash_mode": "Direct", "server": "dns-direct"}, {"clash_mode": "Global", "server": "dns-remote"}}
	if p.Ads && known["geosite-category-ads-all"] {
		_ = target(M{"rule_set": []string{"geosite-category-ads-all"}}, "reject", -1)
		dr = append(dr, M{"rule_set": []string{"geosite-category-ads-all"}, "action": "reject"})
	}
	if p.Fallback == "bypass-cn" {
		if known["geosite-cn"] {
			_ = target(M{"rule_set": []string{"geosite-cn"}}, "direct", -1)
			dr = append(dr, M{"rule_set": []string{"geosite-cn"}, "server": "dns-direct"})
		} else {
			_ = target(M{"domain_suffix": []string{"cn"}}, "direct", -1)
			dr = append(dr, M{"domain_suffix": []string{"cn"}, "server": "dns-direct"})
		}
		if known["geosite-geolocation-!cn"] {
			_ = target(M{"rule_set": []string{"geosite-geolocation-!cn"}}, "Proxy", -1)
		}
		if known["geoip-cn"] {
			routes = append(routes, M{"action": "resolve", "server": "dns-remote"})
			_ = target(M{"rule_set": []string{"geoip-cn"}}, "direct", -1)
		}
	}
	final, df := "Proxy", "dns-remote"
	if p.Fallback == "direct" {
		final, df = "direct", "dns-direct"
	}
	if !available["Proxy"] && final == "Proxy" {
		routes = append(routes, M{"action": "reject"})
		final = "direct"
	}
	rt := M{"auto_detect_interface": true, "find_process": true, "default_domain_resolver": M{"server": "dns-direct"}, "rules": routes, "final": final}
	if len(sets) > 0 {
		rt["rule_set"] = sets
	}
	if access == "tproxy" {
		rt["default_mark"] = tproxy.Bypass
	}
	direct, e := dns(p.Direct, "dns-direct", "")
	if e != nil {
		return nil, e
	}
	detour := "Proxy"
	if !available[detour] {
		detour = ""
	}
	remote, e := dns(p.Remote, "dns-remote", detour)
	if e != nil {
		return nil, e
	}
	servers := []M{{"type": "local", "tag": "dns-local"}, direct, remote}
	if p.FakeIP {
		servers = append(servers, M{"type": "fakeip", "tag": "dns-fakeip", "inet4_range": "198.18.0.0/15", "inet6_range": "fc00::/18"})
		dr = append(dr, M{"query_type": []string{"A", "AAAA"}, "server": "dns-fakeip"})
	}
	strategy := "ipv4_only"
	if p.IPv6 {
		strategy = "prefer_ipv4"
	}
	mode := strings.ToUpper(p.Mode[:1]) + p.Mode[1:]
	c := M{"log": M{"level": "info", "timestamp": true}, "dns": M{"servers": servers, "rules": dr, "final": df, "strategy": strategy}, "inbounds": ins, "outbounds": out, "route": rt,
		"experimental": M{"clash_api": M{"external_controller": fmt.Sprintf("127.0.0.1:%d", p.API), "secret": p.Secret, "default_mode": mode}, "cache_file": M{"enabled": true, "path": "cache.db", "store_fakeip": p.FakeIP}}}
	if len(ep) > 0 {
		c["endpoints"] = ep
	}
	return c, nil
}
