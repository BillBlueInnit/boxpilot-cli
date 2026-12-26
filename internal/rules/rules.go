package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
)

type M = model.Object

const DeveloperDomains = "docker.io docker.com dockerstatic.com ghcr.io quay.io gcr.io k8s.io nvcr.io mcr.microsoft.com github.com githubusercontent.com githubassets.com github.io gitlab.com huggingface.co hf.co openai.com chatgpt.com anthropic.com claude.ai generativelanguage.googleapis.com openrouter.ai groq.com x.ai crates.io rust-lang.org rustup.rs golang.org pkg.go.dev storage.googleapis.com dl.google.com packages.cloud.google.com cache.nixos.org apt.llvm.org launchpadcontent.net npmjs.org pypi.org pythonhosted.org deno.land jsr.io bun.sh telegram.org t.me"

func Field(kind, value string) (M, error) {
	key := strings.ToLower(strings.ReplaceAll(kind, "_", "-"))
	values := strings.Split(value, "|")
	f := map[string]string{"domain": "domain", "domain-suffix": "domain_suffix", "domain-keyword": "domain_keyword", "domain-regex": "domain_regex", "ip-cidr": "ip_cidr", "ip-cidr6": "ip_cidr", "src-ip-cidr": "source_ip_cidr", "process-name": "process_name", "process-path": "process_path", "network": "network", "port": "port", "dst-port": "port", "geosite": "rule_set", "geoip": "rule_set", "rule-set": "rule_set", "service": "domain_suffix"}[key]
	if f == "" || value == "" {
		return nil, fmt.Errorf("invalid match %s", kind)
	}
	ports := []int{}
	for i, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			return nil, errors.New("empty rule condition")
		}
		values[i] = v
		switch f {
		case "port":
			n, e := strconv.Atoi(v)
			if e != nil || n < 1 || n > 65535 {
				return nil, errors.New("invalid port")
			}
			ports = append(ports, n)
		case "domain_regex":
			if _, err := regexp.Compile(v); err != nil {
				return nil, err
			}
		case "ip_cidr", "source_ip_cidr":
			if a, e := netip.ParseAddr(v); e == nil {
				values[i] = netip.PrefixFrom(a, a.BitLen()).String()
			} else if _, e := netip.ParsePrefix(v); e != nil {
				return nil, e
			}
		case "rule_set":
			if key != "rule-set" {
				values[i] = key + "-" + strings.ToLower(v)
			}
		case "network":
			if v != "tcp" && v != "udp" {
				return nil, errors.New("invalid network")
			}
		}
	}
	if f == "port" {
		return M{f: ports}, nil
	}
	if key == "service" {
		d := services[strings.ToLower(value)]
		if d == "" {
			return nil, errors.New("unknown service")
		}
		values = strings.Fields(d)
	}
	return M{f: values}, nil
}

var services = map[string]string{
	"github":   "github.com githubusercontent.com github.io githubassets.com ghcr.io",
	"google":   "google.com googleapis.com gstatic.com",
	"ai":       "chatgpt.com openai.com anthropic.com claude.ai gemini.google.com aistudio.google.com generativelanguage.googleapis.com",
	"telegram": "t.me telegram.org telegram.me", "youtube": "youtube.com youtu.be googlevideo.com ytimg.com",
	"gemini-web": "gemini.google.com gemini.gstatic.com", "gemini-api": "aistudio.google.com generativelanguage.googleapis.com",
	"openai": "openai.com chatgpt.com", "claude": "claude.ai anthropic.com",
	"netflix": "netflix.com nflxvideo.net", "disney": "disneyplus.com", "spotify": "spotify.com scdn.co", "tiktok": "tiktok.com", "steam": "steampowered.com steamcommunity.com", "bilibili": "bilibili.com", "apple": "apple.com", "microsoft": "microsoft.com"}

func Preset(name string) []string {
	if name == "custom" {
		return nil
	}
	d := services["github"] + " " + services["ai"] + " " + services["google"] + " " + services["telegram"]
	if name == "server" {
		d += " " + DeveloperDomains
	} else {
		d += " " + services["youtube"]
	}
	return strings.Fields(d)
}

func Text(t string) ([]model.Rule, error) {
	var regular []model.Rule
	groups := map[string][]model.Rule{}
	var order []string
	group := ""
	for i, l := range strings.Split(t, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "#!group ") {
			group = strings.TrimSpace(l[8:])
			if _, ok := groups[group]; !ok {
				order = append(order, group)
				groups[group] = nil
			}
			continue
		}
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "//") {
			continue
		}
		p := strings.SplitN(l, ",", 3)
		if len(p) < 3 {
			return nil, fmt.Errorf("CustomRule.list line %d: expected TYPE,VALUE,TARGET", i+1)
		}
		k, v := strings.TrimSpace(p[0]), strings.TrimSpace(p[1])
		if _, err := Field(k, v); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		r := model.Rule{Match: map[string]string{k: v}, Target: strings.TrimSpace(p[2])}
		if group == "" {
			regular = append(regular, r)
		} else {
			groups[group] = append(groups[group], r)
		}
	}
	for _, g := range order {
		regular = append(regular, groups[g]...)
	}
	return regular, nil
}

func Convert(raw []byte) ([]byte, string, error) {
	if len(raw) > 3 && string(raw[:3]) == "SRS" {
		return raw, "srs", nil
	}
	var doc struct {
		Rules   []M `json:"rules"`
		Version int `json:"version"`
	}
	if json.Unmarshal(raw, &doc) == nil && len(doc.Rules) > 0 && doc.Version > 0 {
		return raw, "json", nil
	}
	var y struct {
		Payload []string `yaml:"payload"`
	}
	lines := strings.Split(string(raw), "\n")
	if yaml.Unmarshal(raw, &y) == nil && len(y.Payload) > 0 {
		lines = y.Payload
	}
	var out []M
	for i, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "//") {
			continue
		}
		k, v, ok := strings.Cut(l, ",")
		if !ok {
			if _, e := netip.ParsePrefix(l); e == nil {
				k, v = "ip-cidr", l
			} else {
				k, v = "domain-suffix", strings.TrimLeft(l, "+*.")
				if strings.ContainsAny(v, " \t:") {
					return nil, "", fmt.Errorf("bad rule line %d", i+1)
				}
			}
		} else {
			v, _, _ = strings.Cut(v, ",")
		}
		r, e := Field(k, v)
		if e != nil {
			return nil, "", e
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		return nil, "", errors.New("empty rule set")
	}
	b, e := json.Marshal(M{"version": 3, "rules": out})
	return b, "json", e
}
