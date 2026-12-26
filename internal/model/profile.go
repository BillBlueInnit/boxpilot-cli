// Package model contains the persistent, versioned input to the config compiler.
package model

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

type Object = map[string]any

type Node struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Region string `json:"region,omitempty"`
	Source string `json:"source,omitempty"`
	Out    Object `json:"out"`
	Link   string `json:"link,omitempty"`
}

func Token() string { return rand.Text() }

func NewNode(name, src string, out Object, link string) Node {
	delete(out, "tag")
	b, _ := json.Marshal(out)
	h := sha256.Sum256(b)
	id := hex.EncodeToString(h[:10])
	if name == "" {
		name = fmt.Sprint(out["type"]) + "-" + id[:6]
	}
	return Node{ID: id, Name: Clean(name), Source: src, Out: out, Link: link}
}

func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r >= 127 && r <= 159 {
			return -1
		}
		return r
	}, s)
}

var links = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s]+`)

func Redact(s string) string { return links.ReplaceAllString(Clean(s), "[redacted]") }

type Source struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url,omitempty"`
	UA       string `json:"user_agent,omitempty"`
	Via      string `json:"via,omitempty"`
	Include  string `json:"include,omitempty"`
	Exclude  string `json:"exclude,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	Interval int    `json:"interval_minutes"`
	Updated  int64  `json:"updated,omitempty"`
	Retry    int64  `json:"retry,omitempty"`
	Error    string `json:"error,omitempty"`
	Quota    string `json:"quota,omitempty"`
	Nodes    []Node `json:"nodes,omitempty"`
	Target   string `json:"target,omitempty"`
	File     string `json:"file,omitempty"`
}

type Pool struct {
	// nil follows available nodes. An explicitly empty list must stay empty
	// after persistence, otherwise a restricted route could gain new exits.
	IDs      []string `json:"ids"`
	Strategy string   `json:"strategy,omitempty"`
	Region   string   `json:"region,omitempty"`
	Keyword  string   `json:"keyword,omitempty"`
	Protocol string   `json:"protocol,omitempty"`
	Source   string   `json:"source,omitempty"`
}

func (p Pool) Accept(n Node) bool {
	return (p.IDs == nil || slices.Contains(p.IDs, n.ID)) && (p.Region == "" || strings.EqualFold(n.Region, p.Region)) && (p.Source == "" || n.Source == p.Source) && (p.Protocol == "" || p.Protocol == n.Out["type"]) && strings.Contains(strings.ToLower(n.Name), strings.ToLower(p.Keyword))
}

type Rule struct {
	Match     map[string]string `json:"match"`
	Any       bool              `json:"any,omitempty"`
	Target    string            `json:"target"`
	Exclusive bool              `json:"exclusive,omitempty"`
}

type Profile struct {
	Schema      int               `json:"schema"`
	Core        string            `json:"core,omitempty"`
	Mirror      string            `json:"mirror,omitempty"`
	Language    string            `json:"language"`
	Mode        string            `json:"mode"`
	Access      string            `json:"access"`
	LANIf       string            `json:"lan_interface,omitempty"`
	Port        int               `json:"mixed_port"`
	API         int               `json:"api_port"`
	Transparent int               `json:"tproxy_port"`
	Probe       int               `json:"probe_port"`
	Secret      string            `json:"secret"`
	Share       bool              `json:"allow_lan"`
	IPv6        bool              `json:"ipv6"`
	FakeIP      bool              `json:"fake_ip"`
	UDP         bool              `json:"proxy_udp"`
	BlockQUIC   bool              `json:"block_quic"`
	MTU         int               `json:"tun_mtu"`
	Strict      bool              `json:"strict_route"`
	Stack       string            `json:"tun_stack"`
	Remote      string            `json:"remote_dns"`
	Direct      string            `json:"direct_dns"`
	Preset      string            `json:"preset"`
	Fallback    string            `json:"fallback"`
	Ads         bool              `json:"block_ads"`
	Sources     []Source          `json:"subscriptions"`
	Sets        []Source          `json:"rule_sets"`
	Pools       map[string]Pool   `json:"pools"`
	Routes      []Rule            `json:"routes"`
	Strategy    string            `json:"strategy"`
	Region      string            `json:"region,omitempty"`
	Exclude     []string          `json:"auto_exclude,omitempty"`
	BudgetMB    int               `json:"daily_budget_mb"`
	Selected    map[string]string `json:"selected,omitempty"`
}

func Default() Profile {
	return Profile{Schema: 1, Language: "system", Mode: "rule", Access: "auto", Port: 7890, API: 9090, Transparent: 7893, Probe: 17891, Secret: Token(), UDP: true, Strict: true, MTU: 9000, Stack: "system", Remote: "https://1.1.1.1/dns-query", Direct: "https://223.5.5.5/dns-query", Preset: "server", Fallback: "bypass-cn", Strategy: "fastest", Pools: map[string]Pool{}}
}

func (p Profile) Validate() error {
	for name, pool := range p.Pools {
		if strings.TrimSpace(name) == "" || name != Clean(name) || !slices.Contains([]string{"", "fastest", "steady", "ordered"}, pool.Strategy) {
			return fmt.Errorf("invalid pool name or strategy")
		}
	}
	if p.Schema != 1 || len(p.Secret) < 16 {
		return fmt.Errorf("invalid schema or API secret")
	}
	for _, v := range [][]string{{p.Mode, "rule", "direct", "global"}, {p.Access, "off", "tun", "tproxy", "auto"}, {p.Fallback, "bypass-cn", "direct", "proxy"}, {p.Stack, "mixed", "system", "gvisor"}, {p.Preset, "server", "daily", "custom"}, {p.Strategy, "fastest", "steady", "ordered", "bandwidth"}} {
		if !slices.Contains(v[1:], v[0]) {
			return fmt.Errorf("invalid option for %s", strings.Join(v[1:], "/"))
		}
	}
	ports := map[int]bool{}
	for _, n := range []int{p.Port, p.Transparent, p.API, p.Probe} {
		if n < 1024 || n > 65535 || ports[n] {
			return fmt.Errorf("ports must be distinct and in 1024..65535")
		}
		ports[n] = true
	}
	if p.MTU < 1280 || p.MTU > 65535 || p.BudgetMB < 0 {
		return fmt.Errorf("invalid MTU or budget")
	}
	if p.LANIf != "" && !regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,14}$`).MatchString(p.LANIf) {
		return fmt.Errorf("invalid LAN interface")
	}
	ids := map[string]bool{}
	for _, s := range slices.Concat(p.Sources, p.Sets) {
		if !regexp.MustCompile(`^[a-zA-Z0-9_!-]+$`).MatchString(s.ID) || ids[s.ID] || s.Interval < 0 {
			return fmt.Errorf("invalid or duplicate source ID or interval")
		}
		ids[s.ID] = true
		if !slices.Contains([]string{"", "auto", "direct", "proxy"}, s.Via) {
			return fmt.Errorf("invalid source transport")
		}
		for _, v := range []string{s.Include, s.Exclude} {
			if _, err := regexp.Compile(v); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p Profile) Nodes() []Node {
	var list []Node
	seen := map[string]bool{}
	for _, s := range p.Sources {
		if s.Disabled {
			continue
		}
		inc, e := regexp.Compile(s.Include)
		exc, x := regexp.Compile(s.Exclude)
		if e != nil || x != nil {
			continue
		}
		for _, n := range s.Nodes {
			if seen[n.ID] || !inc.MatchString(n.Name) || s.Exclude != "" && exc.MatchString(n.Name) {
				continue
			}
			n.Source = s.ID
			list = append(list, n)
			seen[n.ID] = true
		}
	}
	return list
}

func (p Profile) Public() Object {
	b, _ := json.Marshal(p)
	var v Object
	json.Unmarshal(b, &v)
	delete(v, "secret")
	delete(v, "mirror")
	for _, key := range []string{"subscriptions", "rule_sets"} {
		a, _ := v[key].([]any)
		for _, s := range a {
			m := s.(Object)
			delete(m, "url")
			delete(m, "user_agent")
			if ns, ok := m["nodes"].([]any); ok {
				m["node_count"] = len(ns)
				delete(m, "nodes")
			}
		}
	}
	return v
}
