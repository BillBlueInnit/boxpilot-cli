package rules

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Query struct {
	Host, Process, Network, Mode string
	Port                         int
}

// Match returns -1 for incomplete evidence, 0 for no, 1 for a definite match.
func match(r M, q Query) int {
	if r["type"] == "logical" {
		unknown := false
		or := r["mode"] == "or"
		children, _ := r["rules"].([]any)
		for _, item := range children {
			m, _ := item.(M)
			n := match(m, q)
			if n < 0 {
				unknown = true
			} else if n == 0 && !or || n == 1 && or {
				return n
			}
		}
		if unknown {
			return -1
		}
		if or {
			return 0
		}
		return 1
	}
	for k, v := range r {
		var vals []string
		if list, ok := v.([]any); ok {
			for _, x := range list {
				vals = append(vals, fmt.Sprint(x))
			}
		} else {
			vals = []string{fmt.Sprint(v)}
		}
		host := strings.ToLower(strings.TrimSuffix(q.Host, "."))
		ip, ipErr := netip.ParseAddr(host)
		switch k {
		case "action", "outbound":
			continue
		case "auth_user", "inbound", "protocol":
			return 0
		case "clash_mode":
			if !strings.EqualFold(vals[0], q.Mode) {
				return 0
			}
		case "ip_is_private":
			if ipErr != nil || !(ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
				return 0
			}
		case "network", "process_name", "port":
			s := q.Network
			if k == "port" {
				if q.Port == 0 {
					return -1
				}
				s = strconv.Itoa(q.Port)
			} else if k == "process_name" {
				s = q.Process
			}
			if s == "" {
				return -1
			}
			if !slices.Contains(vals, s) {
				return 0
			}
		case "domain", "domain_keyword", "domain_suffix", "domain_regex", "ip_cidr":
			if k == "ip_cidr" && ipErr != nil {
				return -1
			}
			hit := false
			for _, x := range vals {
				switch k {
				case "domain":
					hit = strings.EqualFold(host, x)
				case "domain_keyword":
					hit = strings.Contains(host, strings.ToLower(x))
				case "domain_suffix":
					x = strings.ToLower(x)
					hit = host == x || strings.HasSuffix(host, "."+x)
				case "domain_regex":
					hit, _ = regexp.MatchString(x, host)
				case "ip_cidr":
					cidr, _ := netip.ParsePrefix(x)
					hit = cidr.Contains(ip)
				}
				if hit {
					break
				}
			}
			if !hit {
				return 0
			}
		default:
			return -1
		}
	}
	return 1
}

func Explain(cfg M, q Query) M {
	b, _ := json.Marshal(cfg["route"])
	var rt struct {
		Rules []M
		Final string
	}
	_ = json.Unmarshal(b, &rt)
	result := M{"outbound": rt.Final, "certainty": "offline", "layer": "fallback"}
	for i, r := range rt.Rules {
		if r["action"] == "sniff" || r["action"] == "resolve" || r["action"] == "hijack-dns" {
			continue
		}
		switch match(r, q) {
		case -1:
			result["certainty"] = "estimate"
			if result["unknown_rule"] == nil {
				result["unknown_rule"] = i + 1
			}
		case 1:
			result["index"] = i + 1
			result["layer"] = "rule"
			if r["action"] == "reject" {
				result["outbound"] = "reject"
			} else {
				result["outbound"] = r["outbound"]
			}
			return result
		}
	}
	return result
}
