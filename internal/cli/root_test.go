package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
)

func TestCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BOXPILOT_CLI_DATA_DIR", dir)
	call := func(args ...string) error {
		s := session{version: "test"}
		c := s.command()
		c.SetArgs(args)
		return c.ExecuteContext(context.Background())
	}
	if call("status") == nil {
		t.Fatal("empty profile must be reported")
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatal("status created files")
	}
	for _, args := range [][]string{{"init", "--non-interactive"}, {"init", "--non-interactive"}, {"config", "set", "mixed_port", "18090"}, {"status", "--json"}, {"config", "show"}} {
		if e := call(args...); e != nil {
			t.Fatal(args, e)
		}
	}
	st := store.Store{Dir: dir}
	p, e := st.Load()
	if e != nil || p.Port != 18090 || p.Access != "auto" {
		t.Fatal("default priority", e)
	}
	if call("access", "set", "bad") == nil || call("reset") == nil {
		t.Fatal("unsafe mutation")
	}
	if _, e = os.Stat(filepath.Join(dir, "settings.json")); e != nil {
		t.Fatal(e)
	}
	if e = call("import", "legacy"); e == nil || !strings.Contains(e.Error(), "unknown") {
		t.Fatal("unexpected importer")
	}
}
