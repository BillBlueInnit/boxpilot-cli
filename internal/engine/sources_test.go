package engine

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
)

func TestUpdatePartial(t *testing.T) {
	a, p := testApp(t)
	p.Fallback = "direct"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Subscription-Userinfo", "total=42")
		w.Write([]byte("trojan://pw@edge.invalid:443#US"))
	}))
	defer srv.Close()
	p.Sources = []model.Source{{ID: "old", URL: srv.URL + "/bad?token=private", Nodes: p.Nodes()}, {ID: "new", URL: srv.URL, Interval: 10}}
	if e := a.Init(p); e != nil {
		t.Fatal(e)
	}
	_, e := a.Update(p, false, "")
	if !errors.Is(e, ErrPartial) {
		t.Fatal(e)
	}
	p, e = a.Load()
	if e != nil || len(p.Nodes()) != 3 || p.Sources[1].Quota != "total=42" {
		t.Fatal("cache lost", e)
	}
	if strings.Contains(p.Sources[0].Error, "private") {
		t.Fatal("token leaked")
	}
	if _, _, e := Fetch(t.Context(), model.Source{URL: srv.URL, Via: "proxy"}, 0, false); e == nil {
		t.Fatal("proxy only bypassed")
	}
}

func TestRecoveryAndLock(t *testing.T) {
	a, p := testApp(t)
	if err := a.Init(p); err != nil {
		t.Fatal(err)
	}
	if err := a.Init(model.Default()); err == nil {
		t.Fatal("overwrote profile")
	}
	unlock, e := a.Lock()
	if e != nil {
		t.Fatal(e)
	}
	if rel, e := a.Lock(); e == nil {
		rel()
		t.Fatal("overlapping writes")
	}
	unlock()
	a.Write("settings.json", []byte("{"))
	if e = a.Save(p); e == nil {
		t.Fatal("corrupt profile overwritten")
	}
	a.JSON("settings.json", p)
	a.Write("unrelated.txt", []byte("keep"))
	if e = a.Reset(true); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(a.Path("unrelated.txt")); e != nil {
		t.Fatal(e)
	}
}

func TestSelection(t *testing.T) {
	stats := []Reading{{ID: "old", MS: 175}, {ID: "fast", MS: 20}}
	for strategy, want := range map[string]string{"steady": "old", "fastest": "fast", "ordered": "old"} {
		if Choose(strategy, "old", stats) != want {
			t.Fatal(strategy)
		}
	}
}
