package host

import (
	"strings"
	"testing"
)

func TestShell(t *testing.T) {
	s, e := block("mine\n", "hello")
	if e != nil {
		t.Fatal(e)
	}
	s, e = block(s, "hello")
	if e != nil || strings.Count(s, begin) != 1 {
		t.Fatal(s)
	}
	out, e := block(s, "")
	if e != nil || out != "mine\n" {
		t.Fatal(out)
	}
	if !strings.Contains(Env(1234, "powershell", false), "$env:HTTPS_PROXY") || !strings.Contains(Env(7890, "fish", true), "set -e") {
		t.Fatal("shell format")
	}
}
