package engine

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
)

// ExitCountry is explicitly requested. The probe uses a separate authenticated
// selector so checking a location never changes the user's active node.
func (a App) ExitCountry(p model.Profile, id string) (string, error) {
	i, e := a.Live()
	if e != nil {
		return "", e
	}
	if e = i.API.Select(a.Ctx, "probe-0", id); e != nil {
		return "", e
	}
	proxy := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", p.Probe), User: url.UserPassword("probe-0", p.Secret)}
	cl := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 8 * time.Second}
	req, e := http.NewRequestWithContext(a.Ctx, "GET", "https://www.cloudflare.com/cdn-cgi/trace", nil)
	if e != nil {
		return "", e
	}
	resp, e := cl.Do(req)
	if e != nil {
		return "", errors.New("exit probe failed")
	}
	defer resp.Body.Close()
	b, e := Limited(resp.Body)
	if e != nil {
		return "", e
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "loc="); ok && len(v) == 2 && v[0] >= 'A' && v[0] <= 'Z' && v[1] >= 'A' && v[1] <= 'Z' {
			return v, nil
		}
	}
	return "", errors.New("no country code returned")
}

// ImportINI requires a user-provided file. Only HTTP(S) ruleset sources are
// fetched. A downloaded document must never select arbitrary local files.
func (a App) ImportINI(p model.Profile, data []byte) (int, error) {
	port := 0
	if _, e := a.Live(); e == nil {
		port = p.Port
	}
	count := 0
	for _, line := range strings.Split(string(data), "\n") {
		item, ok := strings.CutPrefix(strings.TrimSpace(line), "ruleset=")
		if !ok {
			continue
		}
		tag, source, ok := strings.Cut(item, ",")
		if !ok {
			continue
		}
		source, _, _ = strings.Cut(source, ",")
		source = strings.TrimSpace(source)
		if !strings.HasPrefix(source, "https://") && !strings.HasPrefix(source, "http://") {
			continue
		}
		tag = model.Clean(strings.TrimSpace(tag))
		target := "proxy"
		switch strings.ToLower(tag) {
		case "direct", "直连", "全球直连":
			target = "direct"
		case "reject", "广告拦截":
			target = "reject"
		}
		s := model.Source{ID: model.Token()[:12], Name: tag, URL: source, Target: target, Interval: 1440}
		if e := a.Refresh(&s, port, true); e != nil {
			return 0, e
		}
		p.Sets = append(p.Sets, s)
		count++
	}
	if count == 0 {
		return 0, errors.New("no HTTP(S) ruleset entries")
	}
	return count, a.Commit(p)
}
