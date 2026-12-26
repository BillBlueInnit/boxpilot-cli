package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPaths(t *testing.T) {
	d := t.TempDir()
	t.Setenv("BOXPILOT_CLI_DATA_DIR", d)
	s, e := Open("")
	if e != nil || s.Dir != d {
		t.Fatal(e)
	}
	other := filepath.Join(d, "nested")
	s, e = Open(other)
	if e != nil || s.Dir != other {
		t.Fatal("explicit path")
	}
	if _, e = os.Stat(other); !os.IsNotExist(e) {
		t.Fatal("unexpected directory creation")
	}
	if e = Decode([]byte("{}{}"), &struct{}{}); e == nil {
		t.Fatal("trailing document accepted")
	}
}
