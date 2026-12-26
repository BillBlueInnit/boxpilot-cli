package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestIdentityAndStrictPools(t *testing.T) {
	data, _ := json.Marshal(Pool{IDs: []string{}})
	var restricted Pool
	if err := json.Unmarshal(data, &restricted); err != nil || restricted.Accept(Node{}) {
		t.Fatal("persisting an empty pool widened membership")
	}
	a := NewNode("one", "A", Object{"type": "socks", "server": "a", "tag": "one"}, "")
	b := NewNode("two", "A", Object{"type": "socks", "server": "a", "tag": "two"}, "")
	if a.ID != b.ID {
		t.Fatal("renaming should preserve identity")
	}
	if (Pool{Region: "HK"}).Accept(a) || (Pool{IDs: []string{}}).Accept(a) {
		t.Fatal("unrestricted empty pool")
	}
}

func TestPublic(t *testing.T) {
	p := Default()
	if p.Access != "auto" || p.Validate() != nil {
		t.Fatal("bad defaults")
	}
	p.Sources = []Source{{ID: "x", URL: "http://private.invalid", Nodes: []Node{{Link: "secret-url"}}}}
	b, _ := json.Marshal(p.Public())
	for _, s := range []string{p.Secret, "private.invalid", "secret-url"} {
		if strings.Contains(string(b), s) {
			t.Fatal("credentials leaked")
		}
	}
	p.Access = p.Mode
	if p.Validate() == nil {
		t.Fatal("bad mode accepted")
	}
	p = Default()
	p.API = p.Port
	if p.Validate() == nil {
		t.Fatal("duplicate listener")
	}
}
