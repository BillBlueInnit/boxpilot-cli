package engine

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
	"golang.org/x/sync/errgroup"

	"github.com/BillBlueInnit/boxpilot-cli/internal/convert"
	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
	"github.com/BillBlueInnit/boxpilot-cli/internal/rules"
)

const maxBody = 16 << 20

func Limited(r io.Reader) ([]byte, error) {
	b, e := io.ReadAll(io.LimitReader(r, maxBody+1))
	if len(b) > maxBody {
		return nil, errors.New("input exceeds 16 MiB")
	}
	return b, e
}

func Fetch(ctx context.Context, s model.Source, port int, local bool) ([]byte, http.Header, error) {
	u, e := url.Parse(s.URL)
	if e != nil || u.Hostname() == "" || u.Scheme != "https" && u.Scheme != "http" {
		if !local || !filepath.IsAbs(s.URL) {
			return nil, nil, errors.New("expected HTTP(S) URL or absolute rules path")
		}
		f, e := os.Open(s.URL)
		if e != nil {
			return nil, nil, e
		}
		defer f.Close()
		b, e := Limited(f)
		return b, nil, e
	}
	if s.Via == "proxy" && port == 0 {
		return nil, nil, errors.New("source requires an active proxy")
	}
	routes := []int{0}
	if port > 0 && s.Via != "direct" {
		routes = []int{port}
		if s.Via != "proxy" {
			routes = append(routes, 0)
		}
	}
	var last error
	for _, v := range routes {
		tr := &http.Transport{DisableKeepAlives: true}
		if v > 0 {
			proxy, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", v))
			tr.Proxy = http.ProxyURL(proxy)
		}
		req, e := http.NewRequestWithContext(ctx, "GET", s.URL, nil)
		if e != nil {
			return nil, nil, errors.New("invalid subscription URL")
		}
		ua := s.UA
		if ua == "" {
			ua = "clash.meta"
		}
		req.Header.Set("User-Agent", ua)
		response, e := (&http.Client{Transport: tr, Timeout: 30 * time.Second}).Do(req)
		if e != nil {
			last = errors.New("download failed, check network or proxy")
			continue
		}
		if response.StatusCode/100 != 2 {
			response.Body.Close()
			last = fmt.Errorf("HTTP %d", response.StatusCode)
			continue
		}
		b, e := Limited(response.Body)
		response.Body.Close()
		return b, response.Header, e
	}
	return nil, nil, last
}

func (a App) Local(p *model.Profile, b []byte) (M, error) {
	ns, k, e := convert.Parse(b, "local")
	if e != nil {
		return nil, e
	}
	idx := slices.IndexFunc(p.Sources, func(s model.Source) bool { return s.ID == "local" })
	if idx < 0 {
		idx = len(p.Sources)
		p.Sources = append(p.Sources, model.Source{ID: "local", Name: "Local"})
	}
	s := &p.Sources[idx]
	seen := map[string]bool{}
	for _, n := range s.Nodes {
		seen[n.ID] = true
	}
	count := 0
	for _, n := range ns {
		if !seen[n.ID] {
			s.Nodes = append(s.Nodes, n)
			count++
		}
	}
	return M{"added": count, "skipped": k}, nil
}

func (a App) Geo(nodes []model.Node) {
	db, e := maxminddb.Open(a.Path("geoip/country.mmdb"))
	if e != nil {
		return
	}
	defer db.Close()
	for i, n := range nodes {
		if n.Region != "" {
			continue
		}
		addr, e := netip.ParseAddr(fmt.Sprint(n.Out["server"]))
		if e != nil {
			continue
		}
		var code string
		if db.Lookup(addr).DecodePath(&code, "country", "iso_code") == nil {
			nodes[i].Region = code
		}
	}
}

func (a App) Refresh(s *model.Source, port int, set bool) error {
	raw, h, e := Fetch(a.Ctx, *s, port, set)
	if e != nil {
		return e
	}
	if set {
		b, ext, e := rules.Convert(raw)
		if e != nil {
			return e
		}
		hash := sha256.Sum256(b)
		file := fmt.Sprintf("%x.%s", hash[:12], ext)
		if e = a.Write("rules/"+file, b); e != nil {
			return e
		}
		s.File = file
	} else {
		ns, _, e := convert.Parse(raw, s.ID)
		if e != nil {
			return e
		}
		f, e := regexp.Compile(s.Include)
		if e != nil {
			return e
		}
		x, e := regexp.Compile(s.Exclude)
		if e != nil {
			return e
		}
		if !slices.ContainsFunc(ns, func(n model.Node) bool { return f.MatchString(n.Name) && (s.Exclude == "" || !x.MatchString(n.Name)) }) {
			return errors.New("all nodes filtered")
		}
		a.Geo(ns)
		s.Nodes = ns
		if v := h.Get("Subscription-Userinfo"); v != "" {
			s.Quota = model.Clean(v)
		}
		if s.Name == "" {
			s.Name = model.Clean(h.Get("Profile-Title"))
			if s.Name == "" {
				u, _ := url.Parse(s.URL)
				s.Name = u.Hostname()
			}
		}
		if hrs, e := strconv.Atoi(h.Get("Profile-Update-Interval")); e == nil && hrs > 0 && hrs < 720 && s.Interval == 720 {
			s.Interval = hrs * 60
		}
	}
	s.Updated = time.Now().Unix()
	s.Retry = 0
	s.Error = ""
	return nil
}

func Builtins(p *model.Profile) {
	var ids []string
	if p.Fallback == "bypass-cn" {
		ids = append(ids, "geosite-cn", "geosite-geolocation-!cn", "geoip-cn")
	}
	if p.Ads {
		ids = append(ids, "geosite-category-ads-all")
	}
	for _, id := range ids {
		if slices.ContainsFunc(p.Sets, func(s model.Source) bool { return s.ID == id }) {
			continue
		}
		kind, _, _ := strings.Cut(id, "-")
		addr := "https://raw.githubusercontent.com/SagerNet/sing-" + kind + "/rule-set/" + id + ".srs"
		p.Sets = append(p.Sets, model.Source{ID: id, Name: id, URL: addr, Interval: 1440})
	}
}

var ErrPartial = errors.New("some sources failed, retained last valid data")

func (a App) Update(p model.Profile, due bool, only string) (M, error) {
	if only == "" {
		Builtins(&p)
	}
	now := time.Now().Unix()
	port := 0
	if _, e := a.Live(); e == nil {
		port = p.Port
	}
	var jobs []*model.Source
	var g errgroup.Group
	g.SetLimit(4)
	for idx, list := range [][]model.Source{p.Sources, p.Sets} {
		for j := range list {
			s := &list[j]
			if s.URL == "" || s.Disabled || only != "" && only != s.ID || due && (s.Interval == 0 || s.Retry > now || s.Retry == 0 && s.Updated+int64(s.Interval)*60 > now) {
				continue
			}
			jobs = append(jobs, s)
			g.Go(func() error {
				if err := a.Refresh(s, port, idx == 1); err != nil {
					s.Retry = now + 600
					s.Error = model.Redact(err.Error())
				}
				return nil
			})
		}
	}
	_ = g.Wait()
	status := M{}
	var result error
	for _, j := range jobs {
		status[j.ID] = "ok"
		if j.Error != "" {
			result = ErrPartial
			status[j.ID] = j.Error
		}
	}
	if len(jobs) > 0 {
		if e := a.Commit(p); e != nil {
			return status, e
		}
	} else if only != "" {
		return nil, errors.New("no enabled matching remote source")
	}
	return status, result
}
