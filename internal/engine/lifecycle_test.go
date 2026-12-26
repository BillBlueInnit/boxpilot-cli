package engine

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/BillBlueInnit/boxpilot-cli/internal/convert"
	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
	"github.com/BillBlueInnit/boxpilot-cli/internal/singbox"
	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
)

func testApp(t *testing.T) (App, model.Profile) {
	t.Helper()
	a := App{store.Store{Dir: t.TempDir()}, t.Context()}
	p := model.Default()
	p.Core = os.Getenv("SING_BOX")
	p.Access = "off"
	for _, port := range []*int{&p.Port, &p.Probe, &p.Transparent, &p.API} {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		defer l.Close()
		*port = l.Addr().(*net.TCPAddr).Port
	}
	ns, _, e := convert.Parse([]byte("socks5://127.0.0.1:29999#HK\nhttp://127.0.0.1:29998#JP"), "local")
	if e != nil {
		t.Fatal(e)
	}
	p.Sources = []model.Source{{ID: "local", Name: "Local", Nodes: ns}}
	return a, p
}

func TestRealCore(t *testing.T) {
	a, p := testApp(t)
	if p.Core == "" {
		t.Skip("set SING_BOX to run the live test")
	}
	if e := a.Init(p); e != nil {
		t.Fatal(e)
	}
	_, minor, e := singbox.Version(t.Context(), p.Core)
	if e != nil {
		t.Fatal(e)
	}
	for _, access := range []string{"off", "tun", "tproxy"} {
		if access == "tproxy" && runtime.GOOS != "linux" {
			continue
		}
		cfg, e := a.Model(p, access, minor)
		if e != nil {
			t.Fatal(e)
		}
		if e = a.JSON("run/check.json", cfg); e != nil {
			t.Fatal(e)
		}
		if e = singbox.Check(t.Context(), p.Core, a.Path("run/check.json"), a.Path("run")); e != nil {
			t.Errorf("%s: %v", access, e)
		}
	}
	defer a.Stop()
	if e := a.Start(p, false, time.Minute); e != nil {
		t.Fatalf("%v %v", e, a.Logs(10, ""))
	}
	i, e := a.Live()
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Start(p, false, time.Minute); e != nil {
		t.Fatal(e)
	}
	if e = i.API.Mode(a.Ctx, "global"); e != nil {
		t.Fatal(e)
	}
	if e = i.API.Select(a.Ctx, "Proxy", p.Nodes()[0].ID); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(a.Dir, "CustomRule.list"), []byte("invalid"), 0600); e != nil {
		t.Fatal(e)
	}
	if a.Start(p, true, time.Minute) == nil || !i.Alive() {
		t.Fatal("invalid change interrupted healthy core")
	}
	if e = a.Stop(); e != nil || i.Alive() {
		t.Fatal("stop", e)
	}
}
