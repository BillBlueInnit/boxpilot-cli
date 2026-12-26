package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/BillBlueInnit/boxpilot-cli/internal/engine"
	"github.com/BillBlueInnit/boxpilot-cli/internal/host/tproxy"
	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
	"github.com/BillBlueInnit/boxpilot-cli/internal/tui"
)

type M = model.Object

type session struct {
	engine.App
	profile     model.Profile
	dir         string
	asJSON, yes bool
	version     string
}

type action func([]string) (any, error)

func Execute(ctx context.Context, version string) int {
	if len(os.Args) == 3 && os.Args[1] == "__guard" {
		if e := tproxy.Guard(os.Args[2]); e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 6
		}
		return 0
	}
	s := session{version: version}
	cmd := s.command()
	if e := cmd.ExecuteContext(ctx); e != nil {
		code := 4
		switch {
		case errors.Is(e, engine.ErrPartial):
			code = 5
		case errors.Is(e, os.ErrNotExist), errors.Is(e, os.ErrPermission), errors.Is(e, prereq):
			code = 3
		case errors.Is(e, usage) || strings.Contains(e.Error(), "unknown ") || strings.Contains(e.Error(), "arg(s)"):
			code = 2
		}
		msg := model.Redact(e.Error())
		if s.asJSON {
			_ = json.NewEncoder(os.Stderr).Encode(M{"error": msg, "code": code})
		} else {
			fmt.Fprintln(os.Stderr, "bp:", msg)
		}
		return code
	}
	return 0
}

var prereq = errors.New("precondition")

var usage = errors.New("invalid input")

func (s *session) print(v any) error {
	if v == nil {
		return nil
	}
	if !s.asJSON {
		switch x := v.(type) {
		case string:
			fmt.Println(x)
			return nil
		case []string:
			for _, l := range x {
				fmt.Println(l)
			}
			return nil
		case M:
			for _, k := range slices.Sorted(maps.Keys(x)) {
				if z, ok := x[k].(string); ok {
					fmt.Printf("%-18s %s\n", k, z)
				} else {
					b, _ := json.Marshal(x[k])
					fmt.Printf("%-18s %s\n", k, b)
				}
			}
			return nil
		}
	}
	enc := json.NewEncoder(os.Stdout)
	if !s.asJSON {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(v)
}

func (s *session) exec(lock, load bool, fn action) func(*cobra.Command, []string) error {
	return func(c *cobra.Command, args []string) error {
		dir, e := store.Open(s.dir)
		if e != nil {
			return e
		}
		s.App = engine.App{Store: dir, Ctx: c.Context()}
		if lock {
			release, e := s.Lock()
			if e != nil {
				return e
			}
			defer release()
		}
		if load {
			s.profile, e = s.Load()
			if os.IsNotExist(e) {
				return fmt.Errorf("%w: run bp init first", prereq)
			}
			if e != nil {
				return e
			}
		}
		result, e := fn(args)
		if e != nil && !errors.Is(e, engine.ErrPartial) {
			return e
		}
		if w := s.print(result); w != nil {
			return w
		}
		return e
	}
}

func group(root *cobra.Command, name, desc string) *cobra.Command {
	c := &cobra.Command{Use: name, Short: desc, Args: cobra.NoArgs}
	root.AddCommand(c)
	return c
}

func (s *session) add(root *cobra.Command, use, desc string, n int, write bool, fn action) *cobra.Command {
	c := group(root, use, desc)
	c.Args = cobra.ExactArgs(n)
	c.RunE = s.exec(write, true, fn)
	return c
}

func (s *session) command() *cobra.Command {
	r := &cobra.Command{Use: "boxpilot-cli", Short: "Manage sing-box on servers and workstations", Version: s.version, SilenceUsage: true, SilenceErrors: true, Args: cobra.NoArgs}
	r.PersistentFlags().StringVarP(&s.dir, "data-dir", "d", "", "profile directory")
	r.PersistentFlags().BoolVar(&s.asJSON, "json", false, "machine-readable output")
	r.PersistentFlags().BoolVarP(&s.yes, "yes", "y", false, "confirm the requested operation without prompting")
	show := func(_ []string) (any, error) {
		p, e := s.Load()
		if os.IsNotExist(e) && tui.Interactive() && !s.asJSON {
			return nil, tui.Wizard(s.App)
		}
		if e != nil {
			return nil, e
		}
		if !tui.Interactive() || s.asJSON {
			return s.Status(p), nil
		}
		return nil, tui.Run(s.App, false)
	}
	r.RunE = s.exec(false, false, show)
	for _, name := range []string{"ui", "watch"} {
		c := group(r, name, "Open the dashboard")
		c.RunE = r.RunE
	}
	c := group(r, "version", "Print version")
	c.RunE = s.exec(false, false, func([]string) (any, error) { return M{"version": s.version}, nil })
	var core, access, preset, fallback, file, language string
	var batch bool
	c = group(r, "init", "Initialize without overwriting existing settings")
	f := c.Flags()
	f.StringVar(&access, "access", "auto", "auto, tproxy, tun or off")
	f.StringVar(&core, "core", "", "path to sing-box")
	f.StringVar(&preset, "preset", "server", "server, daily or custom")
	f.StringVar(&fallback, "fallback", "bypass-cn", "bypass-cn, proxy or direct")
	f.BoolVar(&batch, "non-interactive", false, "initialize without the wizard")
	f.StringVar(&file, "file", "", "JSON settings overrides")
	f.StringVar(&language, "language", "system", "system, en, zh-CN, zh-TW or ru")
	c.RunE = s.exec(false, false, func([]string) (any, error) {
		if !batch && file == "" && tui.Interactive() && !s.asJSON && c.Flags().NFlag() == 0 {
			return nil, tui.Wizard(s.App)
		}
		unlock, e := s.Lock()
		if e != nil {
			return nil, e
		}
		defer unlock()
		if old, e := s.Load(); e == nil {
			return s.Status(old), nil
		} else if !os.IsNotExist(e) {
			return nil, e
		}
		p := model.Default()
		p.Access = access
		p.Core = core
		p.Preset = preset
		p.Fallback = fallback
		p.Ads = preset == "daily"
		p.Language = language
		if file != "" {
			b, e := os.ReadFile(file)
			if e != nil {
				return nil, e
			}
			if e = store.Decode(b, &p); e != nil {
				return nil, e
			}
		}
		if e = s.Init(p); e != nil {
			return nil, e
		}
		return M{"initialized": true, "data_dir": s.Dir, "access": p.Access, "preferred": tproxy.Detect(p).Prefer()}, nil
	})
	var require bool
	c = s.add(r, "status", "Read current state", 0, false, func([]string) (any, error) {
		m := s.Status(s.profile)
		if require && m["state"] != "running" {
			return m, fmt.Errorf("%w: not running", prereq)
		}
		return m, nil
	})
	c.Flags().BoolVar(&require, "require-running", false, "fail if not healthy")
	for _, name := range []string{"start", "restart"} {
		s.add(r, name, "Validate and "+name+" the managed core", 0, true, func([]string) (any, error) {
			if e := s.Start(s.profile, name == "restart", time.Minute); e != nil {
				return nil, e
			}
			return s.Status(s.profile), nil
		})
	}
	c = group(r, "stop", "Stop only this instance and release its network hooks")
	c.RunE = s.exec(true, false, func([]string) (any, error) { return "stopped", s.Stop() })
	s.add(r, "mode MODE", "Switch rule, global or direct", 1, true, func(args []string) (any, error) { return args[0], s.SetMode(s.profile, args[0]) })
	s.add(r, "doctor", "Inspect platform, permissions and routing capabilities", 0, false, func([]string) (any, error) {
		m := s.Status(s.profile)
		caps := tproxy.Detect(s.profile)
		m["detection"] = caps
		m["preferred"] = caps.Prefer()
		bin, e := s.Core(s.profile)
		if e != nil {
			m["core_error"] = e.Error()
		} else {
			m["core"] = bin
		}
		if s.profile.Fallback == "bypass-cn" && !slices.ContainsFunc(s.profile.Sets, func(v model.Source) bool { return v.ID == "geoip-cn" && v.File != "" && !v.Disabled }) {
			m["warning"] = "regional rules not cached, run bp update"
		}
		return m, nil
	})
	var all, preview bool
	c = s.add(r, "reset", "Clear known profile files only", 0, true, func([]string) (any, error) {
		if preview {
			return M{"dir": s.Dir, "remove_managed_core": all, "scope": "settings, runtime files and CustomRule.list"}, nil
		}
		if !s.yes {
			return nil, fmt.Errorf("%w: check --dry-run then pass --yes", usage)
		}
		return "reset complete", s.Reset(all)
	})
	c.Flags().BoolVar(&all, "all", false, "also clear managed core")
	c.Flags().BoolVar(&preview, "dry-run", false, "show scope")
	s.network(r)
	s.sources(r)
	s.configuration(r)
	s.integration(r)
	return r
}
