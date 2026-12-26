package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
	"github.com/BillBlueInnit/boxpilot-cli/internal/singbox"
)

type Reading struct {
	ID     string `json:"id"`
	MS     int64  `json:"ms"`
	BPS    int64  `json:"bytes_per_second,omitempty"`
	Failed bool   `json:"failed,omitempty"`
}

func probe(ctx context.Context, api singbox.API, p model.Profile, id, slot, kind string, size int64) Reading {
	r := Reading{ID: id, Failed: true}
	if kind == "url" {
		var data struct{ Delay int64 }
		if api.Do(ctx, "GET", "proxies/"+url.PathEscape(id)+"/delay?timeout=5000&url=https%3A%2F%2Fwww.gstatic.com%2Fgenerate_204", nil, &data) == nil && data.Delay > 0 {
			r.MS = data.Delay
			r.Failed = false
		}
		return r
	}
	if api.Select(ctx, slot, id) != nil {
		return r
	}
	proxy := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", p.Probe), User: url.UserPassword(slot, p.Secret)}
	cl := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 12 * time.Second}
	endpoint := fmt.Sprintf("https://speed.cloudflare.com/__down?bytes=%d", size)
	req, _ := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	start := time.Now()
	resp, e := cl.Do(req)
	if e != nil {
		return r
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return r
	}
	r.MS = time.Since(start).Milliseconds()
	if size > 0 {
		n, e := io.Copy(io.Discard, io.LimitReader(resp.Body, size))
		if e != nil || n == 0 {
			return r
		}
		r.BPS = int64(float64(n) / time.Since(start).Seconds())
	}
	r.Failed = false
	return r
}

func (a App) Test(p model.Profile, ids []string, kind string, size int64) ([]Reading, error) {
	i, e := a.Live()
	if e != nil {
		return nil, e
	}
	if kind != "url" && kind != "https" && kind != "speed" {
		return nil, errors.New("kind must be url, https or speed")
	}
	if kind == "speed" && len(ids) != 1 {
		return nil, errors.New("download test requires one node")
	}
	slots := make(chan string, 8)
	for n := range 8 {
		slots <- fmt.Sprintf("probe-%d", n)
	}
	v := make([]Reading, len(ids))
	var g sync.WaitGroup
	for j, id := range ids {
		slot := <-slots
		g.Go(func() { defer func() { slots <- slot }(); v[j] = probe(a.Ctx, i.API, p, id, slot, kind, size) })
	}
	g.Wait()
	return v, a.Ctx.Err()
}

type Metrics struct {
	Next      int64
	Day       string
	Used      int
	NextSpeed int64
	Best      string
}

func Choose(strategy, current string, stats []Reading) string {
	var best, active Reading
	for _, r := range stats {
		if r.Failed {
			continue
		}
		if strategy == "ordered" {
			return r.ID
		}
		if r.ID == current {
			active = r
		}
		if best.ID == "" || r.MS < best.MS {
			best = r
		}
	}
	tolerance := int64(50)
	if strategy == "steady" {
		tolerance = 300
	}
	if active.ID != "" && active.MS <= best.MS+tolerance {
		return current
	}
	return best.ID
}

func (a App) Auto(p model.Profile, due bool) (string, error) {
	i, e := a.Live()
	if e != nil {
		return "", e
	}
	var state Metrics
	b, _ := a.Read("run/metrics.json")
	_ = json.Unmarshal(b, &state)
	now := time.Now()
	if due && state.Next > now.Unix() {
		return "not due", nil
	}
	day := now.UTC().Format("2006-01-02")
	if state.Day != day {
		state.Day = day
		state.Used = 0
	}
	var group struct {
		Now string
		All []string
	}
	if e = i.API.Do(a.Ctx, "GET", "proxies/Auto", nil, &group); e != nil {
		return "", e
	}
	var ids []string
	for _, n := range p.Nodes() {
		if slices.Contains(group.All, n.ID) && strings.EqualFold(n.Region, p.Region) && p.Region != "" {
			ids = append(ids, n.ID)
		}
	}
	if len(ids) == 0 {
		ids = group.All
	}
	stats, e := a.Test(p, ids, "url", 0)
	if e != nil {
		return "", e
	}
	choice := Choose(p.Strategy, group.Now, stats)
	if choice == "" {
		return "", errors.New("no responding nodes")
	}
	if p.Strategy == "bandwidth" {
		if p.BudgetMB < 6 {
			return "", errors.New("set daily_budget_mb to at least 6 before bandwidth tests")
		}
		if now.Unix() >= state.NextSpeed || !slices.Contains(ids, state.Best) {
			slices.SortStableFunc(stats, func(a, b Reading) int { return int(a.MS - b.MS) })
			var best int64
			count := 0
			for _, r := range stats {
				if r.Failed {
					continue
				}
				if state.Used+6 > p.BudgetMB || count >= 3 {
					break
				}
				count++
				state.Used += 6
				if e = a.JSON("run/metrics.json", state); e != nil {
					return "", e
				}
				q := probe(a.Ctx, i.API, p, r.ID, "probe-0", "speed", 6000000)
				if q.BPS > best {
					best = q.BPS
					state.Best = q.ID
				}
			}
			state.NextSpeed = now.Add(6 * time.Hour).Unix()
		}
		if slices.ContainsFunc(stats, func(r Reading) bool { return r.ID == state.Best && !r.Failed }) {
			choice = state.Best
		}
	}
	if choice != group.Now {
		if e = i.API.Select(a.Ctx, "Auto", choice); e != nil {
			return "", e
		}
	}
	// Each named pool may select independently. Ask the running core for its
	// effective members so even an empty restriction cannot expand to Auto.
	for name, pool := range p.Pools {
		if pool.Strategy == "" {
			continue
		}
		tag := "pool:" + name
		var current struct {
			Now string
			All []string
		}
		if e = i.API.Do(a.Ctx, "GET", "proxies/"+url.PathEscape(tag), nil, &current); e != nil {
			// The compiler omits empty pools and rejects their matching flows.
			if !slices.ContainsFunc(p.Nodes(), pool.Accept) {
				continue
			}
			return choice, e
		}
		if len(current.All) == 0 {
			continue
		}
		readings, err := a.Test(p, current.All, "url", 0)
		if err != nil {
			return choice, err
		}
		if next := Choose(pool.Strategy, current.Now, readings); next != "" && next != current.Now {
			if err = i.API.Select(a.Ctx, tag, next); err != nil {
				return choice, err
			}
		}
	}
	state.Next = now.Add(10 * time.Minute).Unix()
	return choice, a.JSON("run/metrics.json", state)
}
