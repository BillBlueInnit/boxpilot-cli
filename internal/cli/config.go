package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/BillBlueInnit/boxpilot-cli/internal/engine"
	"github.com/BillBlueInnit/boxpilot-cli/internal/host/tproxy"
	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
	"github.com/BillBlueInnit/boxpilot-cli/internal/rules"
	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
)

func (s *session) configuration(root *cobra.Command) {
	conf := group(root, "config", "Review, edit and apply settings")
	s.add(conf, "show", "Show sanitized settings", 0, false, func([]string) (any, error) { return s.profile.Public(), nil })
	s.add(conf, "check", "Compile and run sing-box check", 0, true, func([]string) (any, error) {
		bin, mode, _, _, e := s.Compile(s.profile)
		return M{"valid": e == nil, "binary": bin, "access": mode}, e
	})
	s.add(conf, "diff", "Compare candidate to the running configuration", 0, true, func([]string) (any, error) {
		_, mode, _, b, e := s.Compile(s.profile)
		if e != nil {
			return nil, e
		}
		old, _ := s.Read("run/config.json")
		i, _ := s.Instance()
		return M{"changed": !engine.SameConfig(old, b), "active": i.Access, "access": mode, "running": i.Alive(), "mixed_port": s.profile.Port}, nil
	})
	var private bool
	c := s.add(conf, "render", "Render config with sensitive fields hidden", 0, false, func([]string) (any, error) {
		p := s.profile
		mode, e := tproxy.Detect(p).Resolve(p.Access)
		if e != nil {
			return nil, e
		}
		cfg, e := s.Model(p, mode, 14)
		if e != nil {
			return nil, e
		}
		if !private {
			cfg["outbounds"] = "[hidden]"
			delete(cfg, "endpoints")
			delete(cfg, "experimental")
			for _, m := range cfg["inbounds"].([]M) {
				delete(m, "users")
			}
		}
		return cfg, nil
	})
	c.Flags().BoolVar(&private, "show-secrets", false, "include node credentials and controller secret")
	s.add(conf, "apply", "Check and apply the current settings", 0, true, func([]string) (any, error) {
		if e := s.Start(s.profile, false, time.Minute); e != nil {
			return nil, e
		}
		return s.Status(s.profile), nil
	})
	s.add(conf, "rollback", "Restore the previous profile snapshot", 0, true, func([]string) (any, error) {
		var p model.Profile
		b, e := s.Read("previous.json")
		if e != nil {
			return nil, e
		}
		if e = store.Decode(b, &p); e != nil {
			return nil, e
		}
		return "restored", s.Commit(p)
	})
	s.add(conf, "set KEY VALUE", "Set a scalar JSON setting", 2, true, func(args []string) (any, error) {
		p := s.profile
		b, _ := json.Marshal(p)
		var m M
		json.Unmarshal(b, &m)
		k := args[0]
		v := args[1]
		if k == "mirror" {
			p.Mirror = v
		} else {
			if k == "secret" || k == "core" || k == "schema" {
				return nil, usage
			}
			switch m[k].(type) {
			case string:
				m[k] = v
			case bool, float64:
				var val any
				if e := json.Unmarshal([]byte(v), &val); e != nil || val == nil {
					return nil, usage
				}
				m[k] = val
			default:
				return nil, usage
			}
			b, _ = json.Marshal(m)
			if e := store.Decode(b, &p); e != nil {
				return nil, e
			}
		}
		return k, s.Commit(p)
	})
	pres := group(root, "preset", "Select a rule preset")
	var fallback string
	c = s.add(pres, "set NAME", "server, daily or custom", 1, true, func(args []string) (any, error) {
		p := s.profile
		p.Preset = args[0]
		if fallback != "" {
			p.Fallback = fallback
		}
		return p.Preset, s.Commit(p)
	})
	c.Flags().StringVar(&fallback, "fallback", "", "bypass-cn, proxy or direct")
	rule := group(root, "rule", "CustomRule.list and structured priority routes")
	s.add(rule, "list", "List current rules", 0, false, func([]string) (any, error) { t, e := s.Custom(); return M{"text": t, "priority": s.profile.Routes}, e })
	s.add(rule, "add TYPE,VALUE,TARGET", "Append a text rule", 1, true, func(args []string) (any, error) {
		t, e := s.Custom()
		if e != nil {
			return nil, e
		}
		return "saved", s.replaceRules(t, strings.TrimRight(t, "\n")+"\n"+args[0]+"\n")
	})
	s.add(rule, "edit", "Edit a staged copy using VISUAL or EDITOR", 0, true, func([]string) (any, error) {
		old, e := s.Custom()
		if e != nil {
			return nil, e
		}
		file := s.Path("rules.draft.list")
		if e = s.Write("rules.draft.list", []byte(old)); e != nil {
			return nil, e
		}
		editor := os.Getenv("VISUAL")
		if editor == "" {
			editor = os.Getenv("EDITOR")
		}
		if editor == "" {
			editor = "vi"
			if runtime.GOOS == "windows" {
				editor = "notepad.exe"
			}
		}
		cmd := exec.Command(editor, file)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if e = cmd.Run(); e != nil {
			return nil, e
		}
		b, e := os.ReadFile(file)
		if e != nil {
			return nil, e
		}
		if e = s.replaceRules(old, string(b)); e != nil {
			return nil, e
		}
		return "saved", os.Remove(file)
	})
	s.add(rule, "priority JSON", "Prepend a structured match and target", 1, true, func(args []string) (any, error) {
		p := s.profile
		var r model.Rule
		if err := store.Decode([]byte(args[0]), &r); err != nil {
			return nil, err
		}
		p.Routes = append([]model.Rule{r}, p.Routes...)
		if _, e := s.Model(p, "off", 14); e != nil {
			return nil, e
		}
		return "saved", s.Commit(p)
	})
	pool := group(root, "pool", "Named, strict node filters")
	s.add(pool, "list", "List pools", 0, false, func([]string) (any, error) { return s.profile.Pools, nil })
	s.add(pool, "set NAME JSON", "Create or replace a strict filter", 2, true, func(args []string) (any, error) {
		p := s.profile
		var f model.Pool
		if e := store.Decode([]byte(args[1]), &f); e != nil {
			return nil, e
		}
		if p.Pools == nil {
			p.Pools = map[string]model.Pool{}
		}
		p.Pools[args[0]] = f
		return "saved", s.Commit(p)
	})
	s.add(pool, "remove NAME", "Remove an unreferenced pool", 1, true, func(args []string) (any, error) {
		p := s.profile
		key := "pool:" + args[0]
		t, e := s.Custom()
		if e != nil {
			return nil, e
		}
		if strings.Contains(t, key) || slices.ContainsFunc(p.Routes, func(r model.Rule) bool { return r.Target == key }) || slices.ContainsFunc(p.Sets, func(r model.Source) bool { return r.Target == key }) {
			return nil, errors.New("pool still referenced")
		}
		delete(p.Pools, args[0])
		return "removed", s.Commit(p)
	})
}

func (s *session) replaceRules(old, t string) error {
	if _, e := rules.Text(t); e != nil {
		return e
	}
	if err := s.Write("CustomRule.list", []byte(t)); err != nil {
		return err
	}
	i, e := s.Instance()
	if e == nil && len(s.profile.Nodes()) > 0 {
		_, e = s.Model(s.profile, "off", 14)
	}
	if e == nil && i.Alive() {
		e = s.Start(s.profile, false, time.Minute)
	}
	if e != nil {
		return errors.Join(fmt.Errorf("rule change rejected: %w", e), s.Write("CustomRule.list", []byte(old)))
	}
	return nil
}
