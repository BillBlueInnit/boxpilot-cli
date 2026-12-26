package rules

import (
	"encoding/json"
	"testing"
)

func TestFormats(t *testing.T) {
	for _, v := range []string{"payload:\n  - DOMAIN-SUFFIX,example.org", "DOMAIN,abc.org,proxy\nIP-CIDR,10.0.0.0/8,no-resolve", "+.abc.org", "10.0.0.0/8", `{"version":3,"rules":[{"domain":["test.org"]}]}`} {
		b, ext, e := Convert([]byte(v))
		if e != nil || ext != "json" || !json.Valid(b) {
			t.Fatalf("%q: %s %v", v, b, e)
		}
	}
	if _, e := Text("IP-CIDR,xxx,proxy"); e == nil {
		t.Fatal("invalid net accepted")
	}
}
