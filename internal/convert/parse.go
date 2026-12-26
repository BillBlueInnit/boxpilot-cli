// Package convert imports only proxy entries, never foreign listeners, routes or DNS.
package convert

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
)

type M = model.Object

func b64(v string) string {
	v = strings.TrimRight(strings.TrimSpace(v), "=")
	for _, e := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		if b, err := e.DecodeString(v); err == nil {
			return string(b)
		}
	}
	return ""
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func pick(a ...string) string {
	for _, v := range a {
		if v != "" {
			return v
		}
	}
	return ""
}

func num(v any) int { i, _ := strconv.Atoi(str(v)); return i }

func yes(s string) bool { return s == "1" || s == "true" || s == "tls" }

func put(m M, k string, v any) {
	if v != nil && str(v) != "" {
		m[k] = v
	}
}

func split(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
}

func encode(v string) string { return base64.RawURLEncoding.EncodeToString([]byte(v)) }

func allowed(t string) bool {
	return slices.Contains(strings.Fields("vless vmess trojan shadowsocks hysteria2 hysteria tuic anytls wireguard socks http ssh shadowtls naive"), t)
}

var region = regexp.MustCompile(`\b(HK|US|JP|TW|KR|SG|DE|GB|FR|AU|CA|NL|IN|CN|RU)\b`)

func Region(name string) string {
	if m := region.FindString(strings.ToUpper(name)); m != "" {
		return m
	}
	for _, v := range []string{"HK香港", "JP日本", "SG新加坡", "TW台湾", "TW台灣", "US美国", "GB英国", "KR韩国", "DE德国", "RU俄罗斯"} {
		if strings.Contains(name, v[2:]) {
			return v[:2]
		}
	}
	r := []rune(name)
	for i := 1; i < len(r); i++ {
		if r[i-1] >= 0x1f1e6 && r[i-1] <= 0x1f1ff && r[i] >= 0x1f1e6 && r[i] <= 0x1f1ff {
			return string([]rune{r[i-1] - 0x1f1e6 + 'A', r[i] - 0x1f1e6 + 'A'})
		}
	}
	return ""
}

func Parse(raw []byte, src string) (nodes []model.Node, skipped int, err error) {
	t := strings.TrimSpace(strings.TrimPrefix(string(raw), "\ufeff"))
	if !strings.Contains(t, ":") && !strings.HasPrefix(t, "{") {
		t = b64(t)
	}
	seen := map[string]bool{}
	add := func(name string, m M, link string) {
		typ := str(m["type"])
		if !allowed(typ) || m["detour"] != nil || typ != "wireguard" && (str(m["server"]) == "" || num(m["server_port"]) < 1 && m["server_ports"] == nil) {
			skipped++
			return
		}
		if typ == "wireguard" && m["server"] != nil {
			wg(m)
		}
		n := model.NewNode(name, src, m, link)
		if !seen[n.ID] {
			n.Region = Region(n.Name)
			nodes = append(nodes, n)
			seen[n.ID] = true
		}
	}
	if strings.HasPrefix(t, "{") || strings.Contains(t, "proxies:") {
		var doc struct {
			Proxies   []M `yaml:"proxies"`
			Outbounds []M `yaml:"outbounds"`
			Endpoints []M `yaml:"endpoints"`
		}
		if strings.HasPrefix(t, "{") {
			dec := json.NewDecoder(bytes.NewReader([]byte(t)))
			dec.UseNumber()
			err = dec.Decode(&doc)
		} else {
			err = yaml.Unmarshal([]byte(t), &doc)
		}
		if err != nil {
			return nil, 0, errors.New("invalid subscription document")
		}
		for _, m := range append(doc.Outbounds, doc.Endpoints...) {
			add(str(m["tag"]), m, "")
		}
		for _, c := range doc.Proxies {
			name, m := clash(c)
			add(name, m, "")
		}
	} else {
		for _, line := range strings.Split(t, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			name, m := uri(line)
			add(name, m, line)
		}
	}
	if len(nodes) == 0 {
		return nil, skipped, fmt.Errorf("no supported nodes (%d skipped)", skipped)
	}
	return
}

func wg(m M) {
	peer := M{"address": m["server"], "port": m["server_port"], "public_key": m["peer_public_key"], "allowed_ips": []string{"0.0.0.0/0", "::/0"}}
	for _, k := range []string{"pre_shared_key", "reserved"} {
		put(peer, k, m[k])
		delete(m, k)
	}
	m["peers"] = []M{peer}
	m["address"] = m["local_address"]
	for _, k := range []string{"server", "server_port", "peer_public_key", "local_address", "system_interface", "interface_name"} {
		delete(m, k)
	}
}

func transport(m M, netw, path, host, service string) bool {
	t := M{"type": netw}
	switch netw {
	case "", "tcp", "raw", "none":
		return true
	case "ws", "httpupgrade":
		put(t, "path", path)
		if host != "" {
			if netw == "ws" {
				t["headers"] = M{"Host": host}
			} else {
				t["host"] = host
			}
		}
	case "http", "h2":
		t["type"] = "http"
		put(t, "path", path)
		if host != "" {
			t["host"] = split(host)
		}
	case "grpc":
		put(t, "service_name", service)
	case "quic":
	default:
		return false
	}
	m["transport"] = t
	return true
}

func uri(line string) (string, M) {
	scheme, rest, ok := strings.Cut(line, "://")
	if !ok {
		return "", nil
	}
	scheme = strings.ToLower(scheme)
	if scheme == "vmess" {
		var v M
		if json.Unmarshal([]byte(b64(rest)), &v) == nil {
			m := M{"type": "vmess", "server": v["add"], "server_port": num(v["port"]), "uuid": v["id"], "security": pick(str(v["scy"]), "auto"), "alter_id": num(v["aid"])}
			if yes(str(v["tls"])) {
				m["tls"] = M{"enabled": true, "server_name": pick(str(v["sni"]), str(v["host"]), str(v["add"]))}
			}
			if !transport(m, str(v["net"]), str(v["path"]), str(v["host"]), str(v["path"])) {
				return "", nil
			}
			return str(v["ps"]), m
		}
	}
	if scheme == "ss" && !strings.Contains(strings.Split(rest, "#")[0], "@") {
		body, tag, _ := strings.Cut(rest, "#")
		d := b64(body)
		if d == "" {
			return "", nil
		}
		line = "ss://" + d + "#" + tag
	}
	// A Hysteria2 port range is not a valid net/url port.
	var ports []string
	if scheme == "hy2" || scheme == "hysteria2" {
		re := regexp.MustCompile(`:([0-9]+[-:][0-9][0-9,:-]*)([/#?]|$)`)
		if parts := re.FindStringSubmatch(line); len(parts) > 0 {
			ports = split(strings.ReplaceAll(parts[1], "-", ":"))
			line = strings.Replace(line, parts[0], ":443"+parts[2], 1)
		}
	}
	u, e := url.Parse(line)
	if e != nil || u.Hostname() == "" {
		return "", nil
	}
	q := u.Query()
	get := q.Get
	user := u.User.Username()
	pass, _ := u.User.Password()
	port := num(u.Port())
	if port == 0 {
		switch scheme {
		case "http":
			port = 80
		case "ssh":
			port = 22
		case "https", "hy2", "hysteria2", "anytls", "trojan":
			port = 443
		}
	}
	if port < 1 || port > 65535 {
		return "", nil
	}
	m := M{"type": scheme, "server": u.Hostname(), "server_port": port}
	tls := get("security") == "tls" || get("security") == "reality" || get("pbk") != "" || yes(get("tls"))
	switch scheme {
	case "vmess", "vless":
		m["uuid"] = user
		if scheme == "vless" {
			put(m, "flow", get("flow"))
		} else {
			m["security"] = "auto"
		}
	case "trojan", "anytls":
		m["password"] = user
		tls = true
	case "ss":
		if pass == "" {
			user, pass, _ = strings.Cut(b64(user), ":")
		}
		if user == "" || pass == "" {
			return "", nil
		}
		m["type"] = "shadowsocks"
		m["method"] = user
		m["password"] = pass
		if pl := get("plugin"); pl != "" {
			n, opts, _ := strings.Cut(pl, ";")
			if n == "simple-obfs" || n == "obfs" {
				n = "obfs-local"
			}
			if n != "obfs-local" && n != "v2ray-plugin" {
				return "", nil
			}
			m["plugin"] = n
			put(m, "plugin_opts", opts)
		}
	case "hysteria2", "hy2":
		m["type"] = "hysteria2"
		tls = true
		if pass != "" {
			user += ":" + pass
		}
		m["password"] = user
		if get("obfs") != "" {
			m["obfs"] = M{"type": get("obfs"), "password": get("obfs-password")}
		}
		if get("mport") != "" {
			ports = split(strings.ReplaceAll(get("mport"), "-", ":"))
		}
		if len(ports) > 0 {
			delete(m, "server_port")
			m["server_ports"] = ports
		}
	case "hysteria", "hy":
		m["type"] = "hysteria"
		tls = true
		put(m, "auth_str", get("auth"))
		put(m, "obfs", get("obfsParam"))
		m["up_mbps"] = num(get("upmbps"))
		m["down_mbps"] = num(get("downmbps"))
	case "tuic":
		m["uuid"] = user
		m["password"] = pass
		tls = true
		put(m, "congestion_control", get("congestion_control"))
		put(m, "udp_relay_mode", get("udp_relay_mode"))
	case "socks5", "socks", "socks5h", "ssh", "http", "https":
		if strings.HasPrefix(scheme, "socks") {
			m["type"] = "socks"
		}
		if scheme == "https" {
			m["type"] = "http"
			tls = true
		}
		if scheme == "ssh" {
			put(m, "user", user)
		} else {
			put(m, "username", user)
		}
		put(m, "password", pass)
	case "wg", "wireguard":
		m["type"] = "wireguard"
		m["private_key"] = user
		m["peer_public_key"] = pick(get("publickey"), get("publicKey"), get("public_key"))
		m["local_address"] = split(get("address"))
		put(m, "pre_shared_key", get("presharedkey"))
		if get("mtu") != "" {
			m["mtu"] = num(get("mtu"))
		}
	default:
		return "", nil
	}
	if tls {
		t := M{"enabled": true}
		put(t, "server_name", pick(get("sni"), get("peer"), get("serverName")))
		if yes(get("insecure")) || yes(get("allowInsecure")) {
			t["insecure"] = true
		}
		if get("alpn") != "" {
			t["alpn"] = split(get("alpn"))
		}
		if get("pbk") != "" {
			t["reality"] = M{"enabled": true, "public_key": get("pbk"), "short_id": get("sid")}
			t["utls"] = M{"enabled": true, "fingerprint": pick(get("fp"), "chrome")}
		} else if get("fp") != "" {
			t["utls"] = M{"enabled": true, "fingerprint": get("fp")}
		}
		m["tls"] = t
	}
	if scheme == "vless" || scheme == "trojan" || scheme == "vmess" {
		if !transport(m, get("type"), get("path"), get("host"), get("serviceName")) {
			return "", nil
		}
	}
	return u.Fragment, m
}

func clash(c M) (string, M) {
	t := str(c["type"])
	switch t {
	case "ss":
		t = "shadowsocks"
	case "hy2":
		t = "hysteria2"
	case "socks5":
		t = "socks"
	case "wg":
		t = "wireguard"
	}
	m := M{"type": t, "server": c["server"], "server_port": num(c["port"])}
	for _, k := range strings.Fields("uuid password username flow private-key pre-shared-key mtu reserved congestion-controller udp-relay-mode") {
		put(m, strings.ReplaceAll(k, "-", "_"), c[k])
	}
	if t == "shadowsocks" {
		m["method"] = c["cipher"]
		if pl := str(c["plugin"]); pl != "" {
			if pl == "obfs" || pl == "simple-obfs" {
				pl = "obfs-local"
			}
			m["plugin"] = pl
			opts, _ := c["plugin-opts"].(M)
			var list []string
			for _, k := range strings.Fields("mode host path tls mux") {
				if v := str(opts[k]); v != "" && v != "false" {
					if pl == "obfs-local" {
						k = map[string]string{"mode": "obfs", "host": "obfs-host"}[k]
					}
					if v == "true" {
						list = append(list, k)
					} else {
						list = append(list, k+"="+v)
					}
				}
			}
			put(m, "plugin_opts", strings.Join(list, ";"))
		}
	}
	if t == "vmess" {
		m["security"] = pick(str(c["cipher"]), "auto")
		m["alter_id"] = num(c["alterId"])
	}
	if t == "tuic" {
		delete(m, "congestion_controller")
		put(m, "congestion_control", c["congestion-controller"])
	}
	if t == "ssh" {
		delete(m, "username")
		put(m, "user", c["username"])
	}
	if t == "hysteria2" {
		if c["obfs"] != nil {
			m["obfs"] = M{"type": c["obfs"], "password": c["obfs-password"]}
		}
		if c["ports"] != nil {
			delete(m, "server_port")
			m["server_ports"] = split(strings.ReplaceAll(str(c["ports"]), "-", ":"))
		}
	}
	if t == "hysteria" {
		put(m, "auth_str", c["auth-str"])
		put(m, "up", c["up"])
		put(m, "down", c["down"])
	}
	if t == "wireguard" {
		m["peer_public_key"] = c["public-key"]
		var ips []string
		for k, mask := range map[string]string{"ip": "/32", "ipv6": "/128"} {
			if v := str(c[k]); v != "" {
				if !strings.Contains(v, "/") {
					v += mask
				}
				ips = append(ips, v)
			}
		}
		m["local_address"] = ips
	}
	if yes(str(c["tls"])) || c["reality-opts"] != nil || slices.Contains(strings.Fields("trojan anytls tuic hysteria hysteria2"), t) {
		ts := M{"enabled": true}
		put(ts, "server_name", pick(str(c["sni"]), str(c["servername"])))
		put(ts, "insecure", c["skip-cert-verify"])
		put(ts, "alpn", c["alpn"])
		if r, ok := c["reality-opts"].(M); ok {
			ts["reality"] = M{"enabled": true, "public_key": r["public-key"], "short_id": str(r["short-id"])}
			ts["utls"] = M{"enabled": true, "fingerprint": "chrome"}
		}
		if fp := str(c["client-fingerprint"]); fp != "" {
			ts["utls"] = M{"enabled": true, "fingerprint": fp}
		}
		m["tls"] = ts
	}
	nw := str(c["network"])
	o, _ := c[nw+"-opts"].(M)
	h, _ := o["headers"].(M)
	if !transport(m, nw, str(o["path"]), pick(str(h["Host"]), str(o["host"])), str(o["grpc-service-name"])) {
		return "", nil
	}
	return str(c["name"]), m
}

func Share(n model.Node) (string, error) {
	if n.Link != "" {
		return n.Link, nil
	}
	m := n.Out
	t := str(m["type"])
	u := url.URL{Scheme: t, Host: net.JoinHostPort(str(m["server"]), str(m["server_port"])), Fragment: n.Name}
	q := url.Values{}
	ts, _ := m["tls"].(M)
	if ts != nil {
		q.Set("security", "tls")
		if s := str(ts["server_name"]); s != "" {
			q.Set("sni", s)
		}
		if r, ok := ts["reality"].(M); ok {
			q.Set("security", "reality")
			q.Set("pbk", str(r["public_key"]))
			q.Set("sid", str(r["short_id"]))
		}
	}
	tr, _ := m["transport"].(M)
	if tr != nil {
		q.Set("type", str(tr["type"]))
		q.Set("path", str(tr["path"]))
		q.Set("serviceName", str(tr["service_name"]))
		headers, _ := tr["headers"].(M)
		q.Set("host", str(headers["Host"]))
	}
	switch t {
	case "shadowsocks":
		u.Scheme = "ss"
		u.User = url.User(encode(str(m["method"]) + ":" + str(m["password"])))
		if m["plugin"] != nil {
			q.Set("plugin", str(m["plugin"])+";"+str(m["plugin_opts"]))
		}
	case "vmess":
		v := M{"v": "2", "ps": n.Name, "add": m["server"], "port": m["server_port"], "id": m["uuid"], "aid": m["alter_id"], "scy": m["security"], "net": q.Get("type"), "path": q.Get("path"), "host": q.Get("host"), "tls": q.Get("security"), "sni": q.Get("sni")}
		b, _ := json.Marshal(v)
		return "vmess://" + base64.StdEncoding.EncodeToString(b), nil
	case "vless":
		u.User = url.User(str(m["uuid"]))
		putQuery(q, "flow", m["flow"])
	case "trojan", "hysteria2", "anytls":
		u.User = url.User(str(m["password"]))
	case "hysteria":
		q.Set("auth", str(m["auth_str"]))
		q.Set("upmbps", str(m["up_mbps"]))
		q.Set("downmbps", str(m["down_mbps"]))
	case "tuic":
		u.User = url.UserPassword(str(m["uuid"]), str(m["password"]))
	case "socks", "http", "ssh":
		if m["private_key"] != nil || m["private_key_path"] != nil {
			return "", errors.New("private key export disabled")
		}
		if t == "http" && ts != nil {
			u.Scheme = "https"
		}
		if user := pick(str(m["username"]), str(m["user"])); user != "" {
			u.User = url.UserPassword(user, str(m["password"]))
		}
	case "wireguard":
		var peers []M
		b, _ := json.Marshal(m["peers"])
		json.Unmarshal(b, &peers)
		if len(peers) != 1 {
			return "", errors.New("expected one WireGuard peer")
		}
		p := peers[0]
		u.Host = net.JoinHostPort(str(p["address"]), str(p["port"]))
		u.User = url.User(str(m["private_key"]))
		q.Set("publickey", str(p["public_key"]))
		var ips []string
		b, _ = json.Marshal(m["address"])
		json.Unmarshal(b, &ips)
		q.Set("address", strings.Join(ips, ","))
	default:
		return "", errors.New("node has no supported share URI")
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func putQuery(q url.Values, k string, v any) {
	if v != nil {
		q.Set(k, str(v))
	}
}
