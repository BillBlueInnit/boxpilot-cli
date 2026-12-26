package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/BillBlueInnit/boxpilot-cli/internal/host"
	"github.com/BillBlueInnit/boxpilot-cli/internal/host/tproxy"
	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
	"github.com/BillBlueInnit/boxpilot-cli/internal/singbox"
	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
)

type M = model.Object

type App struct {
	store.Store
	Ctx context.Context
}

type Instance struct {
	PID    int         `json:"pid"`
	Key    string      `json:"identity"`
	Access string      `json:"access"`
	Bin    string      `json:"binary"`
	API    singbox.API `json:"api"`
}

func (i Instance) Alive() bool { return i.PID > 1 && i.Key != "" && host.Identity(i.PID) == i.Key }

func (a App) Instance() (Instance, error) {
	var i Instance
	b, e := a.Read("run/process.json")
	if errors.Is(e, os.ErrNotExist) {
		return i, nil
	}
	if e != nil {
		return i, e
	}
	e = store.Decode(b, &i)
	return i, e
}

func (a App) Live() (Instance, error) {
	i, e := a.Instance()
	if e != nil {
		return i, e
	}
	if !i.Alive() || !i.API.Live(a.Ctx) {
		return i, errors.New("core not ready")
	}
	return i, nil
}

func (a App) Core(p model.Profile) (string, error) {
	if p.Core != "" {
		return exec.LookPath(p.Core)
	}
	name := "sing-box"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if bin, e := exec.LookPath(a.Path("core/" + name)); e == nil {
		return bin, nil
	}
	bin, e := exec.LookPath("sing-box")
	if e != nil {
		return "", errors.New("sing-box missing, use bp core install or bp core use PATH")
	}
	return bin, nil
}

func (a App) Custom() (string, error) {
	b, e := a.Read("CustomRule.list")
	if os.IsNotExist(e) {
		return "", nil
	}
	return string(b), e
}

func (a App) Status(p model.Profile) M {
	m := M{"mode": p.Mode, "requested": p.Access, "mixed_port": p.Port, "api_port": p.API, "data_dir": a.Dir, "nodes": len(p.Nodes()), "state": "stopped"}
	i, e := a.Instance()
	if e != nil {
		m["state"] = "unknown"
		m["detail"] = e.Error()
		return m
	}
	if i.Alive() {
		m["pid"] = i.PID
		m["active"] = i.Access
		m["state"] = "degraded"
		if i.API.Live(a.Ctx) {
			m["state"] = "running"
			var group struct{ Now string }
			if i.API.Do(a.Ctx, "GET", "proxies/Proxy", nil, &group) == nil {
				m["selected"] = group.Now
			}
		}
		if i.Access == "tproxy" {
			l, e := tproxy.Owned(a.Dir)
			if e == nil {
				e = l.Verify()
			}
			if e != nil {
				m["state"] = "degraded"
				m["detail"] = e.Error()
			} else if l.Until > 0 {
				m["confirm_id"] = l.ID
				m["confirm_before"] = l.Until
			}
		}
	}
	return m
}

func (a App) Model(p model.Profile, access string, minor int) (M, error) {
	custom, e := a.Custom()
	if e != nil {
		return nil, e
	}
	return singbox.Build(p, custom, a.Dir, access, minor)
}

func (a App) Compile(p model.Profile) (string, string, tproxy.Plan, []byte, error) {
	caps := tproxy.Detect(p)
	access, e := caps.Resolve(p.Access)
	if e != nil {
		return "", "", caps.Plan, nil, e
	}
	bin, e := a.Core(p)
	if e != nil {
		return "", "", caps.Plan, nil, e
	}
	_, minor, e := singbox.Version(a.Ctx, bin)
	if e != nil {
		return "", "", caps.Plan, nil, e
	}
	cfg, e := a.Model(p, access, minor)
	if e != nil {
		return "", "", caps.Plan, nil, e
	}
	b, e := json.MarshalIndent(cfg, "", "  ")
	if e == nil {
		e = a.Write("run/candidate.json", b)
	}
	if e == nil {
		e = singbox.Check(a.Ctx, bin, a.Path("run/candidate.json"), a.Path("run"))
	}
	return bin, access, caps.Plan, b, e
}

func (a App) Stop() error {
	_, proxyErr := host.SystemProxy(a.Store, "disable", 0)
	return errors.Join(proxyErr, a.stopCore())
}

func (a App) stopCore() error {
	i, e := a.Instance()
	if e != nil {
		return e
	}
	if i.Access == "tproxy" {
		if e = tproxy.Release(a.Dir); e != nil {
			return e
		}
	}
	if i.Alive() {
		if e = host.Term(i.PID); e != nil {
			return e
		}
		for range 100 {
			if !i.Alive() {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if i.Alive() {
			return errors.New("core did not stop within 5s")
		}
	}
	if e = os.Remove(a.Path("run/process.json")); e != nil && !os.IsNotExist(e) {
		return e
	}
	return nil
}

func (a App) launch(p model.Profile, bin, access string, plan tproxy.Plan, b []byte, timeout time.Duration) (err error) {
	for _, n := range []int{p.Port, p.API, p.Probe} {
		l, e := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", n))
		if e != nil {
			return e
		}
		l.Close()
	}
	if e := a.Write("run/config.json", b); e != nil {
		return e
	}
	pid, e := host.Detached(a.Path("run/sing-box.log"), bin, "run", "--disable-color", "-c", a.Path("run/config.json"), "-D", a.Path("run"))
	if e != nil {
		return e
	}
	i := Instance{PID: pid, Bin: bin, Access: access, API: singbox.API{Port: p.API, Secret: p.Secret}}
	for range 20 {
		if i.Key = host.Identity(pid); i.Key != "" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if i.Key == "" {
		return errors.New("cannot verify core identity, see bp logs")
	}
	defer func() {
		if err != nil && i.Alive() {
			_ = host.Term(pid)
		}
	}()
	if e = a.JSON("run/process.json", i); e != nil {
		return e
	}
	deadline := time.Now().Add(16 * time.Second)
	for !i.API.Live(a.Ctx) {
		if !i.Alive() || time.Now().After(deadline) || a.Ctx.Err() != nil {
			return errors.New("core failed to become ready, see bp logs")
		}
		time.Sleep(120 * time.Millisecond)
	}
	if !i.Alive() {
		return errors.New("unexpected controller")
	}
	if access == "tproxy" {
		if _, e = tproxy.Apply(a.Dir, plan, pid, i.Key, timeout); e != nil {
			return e
		}
	}
	return nil
}

// Ignore live selector defaults for idempotent start, while still comparing
// membership, rules, inbounds, secrets and every other restart-sensitive field.
func SameConfig(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	clean := func(raw []byte) []byte {
		var obj M
		if json.Unmarshal(raw, &obj) != nil {
			return raw
		}
		exp, _ := obj["experimental"].(M)
		ctrl, _ := exp["clash_api"].(M)
		delete(ctrl, "default_mode")
		obs, _ := obj["outbounds"].([]any)
		for _, v := range obs {
			m, _ := v.(M)
			if m["type"] == "selector" {
				delete(m, "default")
			}
		}
		data, _ := json.Marshal(obj)
		return data
	}
	return bytes.Equal(clean(a), clean(b))
}

// Start validates a candidate before stopping the current instance. Idempotent
// starts preserve established connections. An invalid candidate never replaces it.
func (a App) Start(p model.Profile, force bool, timeout time.Duration) error {
	i, e := a.Instance()
	if e != nil {
		return e
	}
	bin, access, plan, b, e := a.Compile(p)
	if e != nil {
		return e
	}
	old, _ := a.Read("run/config.json")
	prev, _ := a.Read("run/active.json")
	alive := i.Alive()
	if access == "tproxy" && i.Access != "tproxy" {
		if e = plan.CheckFree(); e != nil {
			return e
		}
	}
	if alive && !force && SameConfig(old, b) && i.Bin == bin && i.API.Live(a.Ctx) {
		var prior model.Profile
		_ = store.Decode(prev, &prior)
		if prior.Mode != p.Mode {
			if e = i.API.Mode(a.Ctx, p.Mode); e != nil {
				return e
			}
			if e = a.JSON("run/active.json", p); e != nil {
				return e
			}
		}
		if access == "tproxy" {
			l, e := tproxy.Owned(a.Dir)
			if e != nil {
				return e
			}
			return l.Verify()
		}
		return nil
	}
	var oldp model.Profile
	if alive {
		if len(old) == 0 || store.Decode(prev, &oldp) != nil {
			return errors.New("no verified rollback snapshot")
		}
	}
	if e = a.stopCore(); e != nil {
		return e
	}
	if e = a.launch(p, bin, access, plan, b, timeout); e == nil {
		if e = a.JSON("run/active.json", p); e != nil {
			e = errors.Join(e, a.stopCore())
		}
	}
	if e != nil {
		if alive {
			if se := a.stopCore(); se != nil {
				return errors.Join(e, se)
			}
			back := tproxy.Detect(oldp)
			if re := a.launch(oldp, i.Bin, i.Access, back.Plan, old, time.Minute); re != nil {
				return fmt.Errorf("%w; recovery failed: %v", e, re)
			}
		}
		return e
	}
	return nil
}

func (a App) Save(p model.Profile) error {
	if e := p.Validate(); e != nil {
		return e
	}
	old, e := a.Read("settings.json")
	if e == nil {
		var prev model.Profile
		if store.Decode(old, &prev) != nil {
			return errors.New("settings unreadable; refusing overwrite")
		}
		if e = a.Write("previous.json", old); e != nil {
			return e
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	return a.JSON("settings.json", p)
}

func (a App) Commit(p model.Profile) error {
	i, e := a.Instance()
	if e != nil {
		return e
	}
	if e = a.Save(p); e != nil {
		return e
	}
	if i.Alive() {
		if e = a.Start(p, false, time.Minute); e != nil {
			prev, pe := a.Read("previous.json")
			if pe == nil {
				pe = a.Write("settings.json", prev)
			}
			return errors.Join(e, pe)
		}
	}
	return nil
}

func (a App) Init(p model.Profile) error {
	if _, e := a.Load(); !os.IsNotExist(e) {
		if e != nil {
			return e
		}
		return errors.New("already initialized, settings retained")
	}
	if _, e := a.Read("CustomRule.list"); os.IsNotExist(e) {
		if e = a.Write("CustomRule.list", []byte("# TYPE,VALUE,TARGET\n")); e != nil {
			return e
		}
	}
	return a.Save(p)
}

func (a App) Logs(n int, term string) []string {
	// A long-running core can have a large log. Limit each dashboard refresh
	// to a tail window, even when the file is being written concurrently.
	const maxTail = 1 << 20
	f, err := os.Open(a.Path("run/sing-box.log"))
	if err != nil {
		return nil
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > maxTail {
		_, _ = f.Seek(-maxTail, io.SeekEnd)
	}
	b, _ := io.ReadAll(io.LimitReader(f, maxTail))
	var lines []string
	for _, s := range strings.Split(string(b), "\n") {
		if s != "" && strings.Contains(strings.ToLower(s), strings.ToLower(term)) {
			lines = append(lines, model.Redact(s))
		}
	}
	return lines[max(0, len(lines)-n):]
}

func (a App) Reset(all bool) error {
	if _, e := a.Load(); e != nil {
		return e
	}
	if e := a.Stop(); e != nil {
		return e
	}
	files := []string{"settings.json", "previous.json", "CustomRule.list", "run/active.json", "run/config.json", "run/candidate.json", "run/cache.db", "run/sing-box.log", "run/sing-box.log.old", "run/metrics.json", "run/confirmed-plan.json", "rules.draft.list"}
	if all {
		files = append(files, "core/sing-box", "core/sing-box.exe", "core/sing-box.previous", "core/sing-box.exe.previous")
	}
	for _, f := range files {
		if !filepath.IsLocal(f) {
			return errors.New("unexpected path")
		}
		if e := os.Remove(a.Path(f)); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	return nil
}
