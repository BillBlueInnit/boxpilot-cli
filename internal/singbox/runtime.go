package singbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
)

type API struct {
	Port   int
	Secret string
}

func (a API) Do(ctx context.Context, method, path string, body any, v any) error {
	b, _ := json.Marshal(body)
	req, e := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d/%s", a.Port, path), bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+a.Secret)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("controller returned %s", resp.Status)
	}
	if v != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(v)
	}
	return nil
}

func (a API) Live(ctx context.Context) bool {
	ctx, c := context.WithTimeout(ctx, time.Second)
	defer c()
	var v struct{ Version string }
	return a.Do(ctx, "GET", "version", nil, &v) == nil && v.Version != ""
}

func (a API) Select(ctx context.Context, group, id string) error {
	key := "proxies/" + url.PathEscape(group)
	if e := a.Do(ctx, "PUT", key, M{"name": id}, nil); e != nil {
		return e
	}
	var g struct{ Now string }
	if e := a.Do(ctx, "GET", key, nil, &g); e != nil {
		return e
	}
	if g.Now != id {
		return errors.New("selection not acknowledged")
	}
	return nil
}

func (a API) Mode(ctx context.Context, mode string) error {
	if len(mode) == 0 {
		return errors.New("empty mode")
	}
	if e := a.Do(ctx, "PATCH", "configs", M{"mode": strings.ToUpper(mode[:1]) + mode[1:]}, nil); e != nil {
		return e
	}
	var v struct{ Mode string }
	if e := a.Do(ctx, "GET", "configs", nil, &v); e != nil {
		return e
	}
	if !strings.EqualFold(v.Mode, mode) {
		return errors.New("mode not acknowledged")
	}
	return nil
}

func Version(ctx context.Context, bin string) (string, int, error) {
	ctx, c := context.WithTimeout(ctx, 8*time.Second)
	defer c()
	out, e := exec.CommandContext(ctx, bin, "version").Output()
	if e != nil {
		return "", 0, e
	}
	m := regexp.MustCompile(`sing-box version (1\.(\d+)\.\S+)`).FindSubmatch(out)
	if len(m) != 3 {
		return "", 0, errors.New("unrecognized sing-box version")
	}
	n, _ := strconv.Atoi(string(m[2]))
	return string(m[1]), n, nil
}

func Check(ctx context.Context, bin, path, dir string) error {
	ctx, c := context.WithTimeout(ctx, 20*time.Second)
	defer c()
	b, e := exec.CommandContext(ctx, bin, "check", "--disable-color", "-D", dir, "-c", path).CombinedOutput()
	if e != nil {
		return fmt.Errorf("sing-box check: %w %s", e, model.Redact(string(b)))
	}
	return nil
}
