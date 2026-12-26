package convert

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

func TestShareFormats(t *testing.T) {
	for scheme, raw := range map[string]string{
		"vless":  "vless://id@server.invalid:443?security=reality&pbk=x&flow=xtls-rprx-vision&type=grpc#HK",
		"vmess":  "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"add":"x","id":"u","port":"443","net":"ws","ps":"node"}`)),
		"trojan": "trojan://pw@h:443", "shadowsocks": "ss://YWVzLTI1Ni1nY206cGFzc3dvcmQ@h:123",
		"hysteria2": "hy2://p@h:4000-5000", "hysteria": "hy://h:443?auth=x&upmbps=10&downmbps=20", "tuic": "tuic://id:pw@h:443",
		"socks": "socks5://h:1080", "http": "https://u:p@h:443", "ssh": "ssh://u:p@h", "anytls": "anytls://p@h:443", "wireguard": "wg://key@h:51820?publickey=abc&address=10.0.0.1/32"} {
		t.Run(scheme, func(t *testing.T) {
			ns, k, e := Parse([]byte(encode(raw+"\nssr://bad")), "local")
			if e != nil || k != 1 || len(ns) != 1 || ns[0].Out["type"] != scheme {
				t.Fatalf("parse failed %v %d", e, k)
			}
			link, e := Share(ns[0])
			if e != nil || link != raw {
				t.Fatal("share round trip")
			}
		})
	}
}

func TestClashAndJSON(t *testing.T) {
	for _, raw := range []string{"proxies:\n - {name: JP, type: trojan, server: example.org, port: 443, password: p}", `{"outbounds":[{"type":"trojan","server":"example.org","server_port":443,"tag":"JP","password":"p"}]}`} {
		nodes, _, e := Parse([]byte(raw), "sub")
		if e != nil || nodes[0].Region != "JP" {
			t.Fatal(e)
		}
		v, e := Share(nodes[0])
		if e != nil || !strings.HasPrefix(v, "trojan://p@") {
			t.Fatal("share")
		}
	}
	if _, _, e := Parse([]byte("vless://u@h:443?type=xhttp"), "sub"); e == nil {
		t.Fatal("unsupported transport")
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"ss://!", "#", "socks://127.0.0.1:99", "proxies:\n - null", `{"outbounds":[null]}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, b string) {
		if len(b) > 65536 {
			t.Skip()
		}
		ns, _, _ := Parse([]byte(b), "test")
		for _, n := range ns {
			if n.ID == "" {
				t.Fatal(fmt.Sprint("empty id"))
			}
		}
	})
}
