package singbox

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
	"github.com/BillBlueInnit/boxpilot-cli/internal/rules"
)

func TestBuild(t *testing.T) {
	p := model.Default()
	n := model.NewNode("JP", "local", M{"type": "socks", "server": "127.0.0.1", "server_port": 1234}, "")
	n.Region = "JP"
	p.Sources = []model.Source{{ID: "local", Nodes: []model.Node{n}}}
	p.Pools["HK"] = model.Pool{Region: "HK"}
	p.Routes = []model.Rule{{Match: map[string]string{"domain-suffix": "private.example", "port": "443"}, Target: "node:" + n.ID, Exclusive: true}, {Match: map[string]string{"domain": "blocked.example"}, Target: "pool:HK"}}
	cfg, e := Build(p, "DOMAIN-SUFFIX,example,proxy", "", "tproxy", 14)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(cfg)
	if !strings.Contains(string(b), "default_mark") || strings.Contains(string(b), `"tag":"Auto"`) {
		t.Fatal("exclusive node used in global selectors")
	}
	for host, want := range map[string]string{"private.example": n.ID, "blocked.example": "reject", "test.example": "reject"} {
		q := rules.Query{Host: host, Mode: "rule", Network: "tcp", Port: 443}
		if got := rules.Explain(cfg, q); got["outbound"] != want {
			t.Fatalf("%s got %v", host, got)
		}
	}
	p.Stack = "mixed"
	cfg, e = Build(p, "", "", "tun", 15)
	if e != nil {
		t.Fatal(e)
	}
	b, _ = json.Marshal(cfg)
	if strings.Contains(string(b), "default_mark") || strings.Contains(string(b), "stack") {
		t.Fatal("TProxy mark or legacy stack present in 1.15 TUN")
	}
}
