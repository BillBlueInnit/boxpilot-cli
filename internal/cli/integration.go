package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/BillBlueInnit/boxpilot-cli/internal/engine"
	"github.com/BillBlueInnit/boxpilot-cli/internal/host"
	"github.com/BillBlueInnit/boxpilot-cli/internal/singbox"
	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
	"github.com/BillBlueInnit/boxpilot-cli/internal/update"
)

func (s *session) integration(root *cobra.Command) {
	proxy := group(root, "system-proxy", "Opt in to the current Windows user's manual proxy")
	for _, name := range []string{"enable", "disable", "status"} {
		s.add(proxy, name, "Inspect or change the current user's WinINET proxy", 0, name != "status", func([]string) (any, error) {
			if name == "enable" {
				if !s.yes {
					return nil, errors.New("requires --yes to modify current user settings")
				}
				if _, e := s.Live(); e != nil {
					return nil, e
				}
			}
			return host.SystemProxy(s.Store, name, s.profile.Port)
		})
	}
	var shell string
	var unset bool
	c := s.add(root, "env", "Print commands to set or clear the shell proxy", 0, false, func([]string) (any, error) { fmt.Print(host.Env(s.profile.Port, shell, unset)); return nil, nil })
	c.Flags().BoolVarP(&unset, "unset", "u", false, "unset variables")
	c.Flags().StringVar(&shell, "shell", "", "sh, fish or powershell")
	sh := group(root, "shell", "Manage interactive shell hooks")
	for _, name := range []string{"install", "remove", "status"} {
		s.add(sh, name, "Inspect or modify managed shell blocks", 0, name != "status", func([]string) (any, error) { return host.Shell(s.Dir, name) })
	}
	docker := group(root, "docker", "Manage systemd Docker daemon proxy")
	for _, name := range []string{"enable", "disable", "status", "plan"} {
		var restart bool
		c = s.add(docker, name, "Inspect or manage Docker proxy settings", 0, name == "enable" || name == "disable", func([]string) (any, error) { return host.Docker(name, s.profile.Port, restart) })
		c.Flags().BoolVar(&restart, "restart-docker", false, "explicitly restart active Docker service")
	}
	for _, kind := range []string{"service", "maintenance"} {
		g := group(root, kind, "Native startup and periodic jobs")
		for _, name := range []string{"plan", "enable", "disable", "status", "remove"} {
			s.add(g, name, "Manage or inspect "+kind, 0, name != "plan" && name != "status", func([]string) (any, error) { return host.Service(s.Dir, name, kind == "maintenance") })
		}
		if kind == "maintenance" {
			var due bool
			c = s.add(g, "run", "Refresh sources and run automatic selection", 0, true, func([]string) (any, error) {
				m, e := s.Update(s.profile, due, "")
				if e != nil && !errors.Is(e, engine.ErrPartial) {
					return m, e
				}
				if i, _ := s.Instance(); i.Alive() {
					p, err := s.Load()
					if err != nil {
						return nil, err
					}
					if err = s.Start(p, false, time.Minute); err != nil {
						return nil, err
					}
					node, err := s.Auto(p, due)
					m["auto"] = node
					e = errors.Join(e, err)
				}
				return m, e
			})
			c.Flags().BoolVar(&due, "due", false, "respect refresh intervals")
		}
	}
	core := group(root, "core", "Manage official sing-box releases")
	s.add(core, "list", "Show active core path and version", 0, false, func([]string) (any, error) {
		bin, e := s.Core(s.profile)
		if e != nil {
			return nil, e
		}
		v, _, e := singbox.Version(s.Ctx, bin)
		return M{"path": bin, "version": v}, e
	})
	s.add(core, "use PATH", "Use an installed sing-box binary", 1, true, func(args []string) (any, error) {
		bin, e := filepath.Abs(args[0])
		if e != nil {
			return nil, e
		}
		_, minor, e := singbox.Version(s.Ctx, bin)
		if e != nil {
			return nil, e
		}
		if minor < 12 {
			return nil, errors.New("requires sing-box 1.12+")
		}
		p := s.profile
		p.Core = bin
		return bin, s.Commit(p)
	})
	self := group(root, "self", "Manage the CLI installation")
	install := group(self, "install", "Install executable and short alias")
	install.RunE = s.exec(false, false, func([]string) (any, error) { return update.InstallSelf() })
	for _, isSelf := range []bool{false, true} {
		g := core
		actions := []string{"check", "update", "rollback", "install"}
		if isSelf {
			g = self
			actions = actions[:3]
		}
		for _, name := range actions {
			var pre bool
			c = s.add(g, name, "Check or install a verified release", 0, name != "check", func([]string) (any, error) {
				path := s.Path("core/" + update.Name(false))
				if isSelf {
					var e error
					path, e = os.Executable()
					if e != nil {
						return nil, e
					}
				}
				var data []byte
				var e error
				if name == "rollback" {
					data, e = os.ReadFile(path + ".previous")
				} else {
					asset, err := update.Find(s.Ctx, isSelf, pre)
					if err != nil {
						return nil, err
					}
					if name == "check" {
						return asset, nil
					}
					if isSelf && !s.yes {
						return nil, errors.New("confirm self-update with --yes")
					}
					data, e = update.Download(s.Ctx, asset, s.profile.Mirror, isSelf)
				}
				if e != nil {
					return nil, e
				}
				if isSelf {
					if !strings.Contains(filepath.Base(path), "boxpilot-cli") {
						return nil, errors.New("run via boxpilot-cli binary to update")
					}
					return path, update.Replace(path, data)
				}
				temp := s.Path("core/candidate-" + update.Name(false))
				if e = store.Atomic(temp, data, 0755); e != nil {
					return nil, e
				}
				defer os.Remove(temp)
				v, minor, e := singbox.Version(s.Ctx, temp)
				if e != nil {
					return nil, e
				}
				if minor < 12 {
					return nil, errors.New("unsupported version")
				}
				p := s.profile
				p.Core = temp
				if len(p.Nodes()) > 0 {
					if _, _, _, _, e = s.Compile(p); e != nil {
						return nil, e
					}
				}
				i, e := s.Instance()
				if e != nil {
					return nil, e
				}
				active := i.Alive()
				if active {
					if e = s.Stop(); e != nil {
						return nil, e
					}
				}
				if e = update.Replace(path, data); e == nil {
					p.Core = ""
					if active {
						e = s.Start(p, true, time.Minute)
					}
					if e == nil {
						e = s.Save(p)
					}
				}
				if e != nil {
					if old, err := os.ReadFile(path + ".previous"); err == nil {
						e = errors.Join(e, store.Atomic(path, old, 0755))
					}
					if active {
						e = errors.Join(e, s.Start(s.profile, true, time.Minute))
					}
					return nil, e
				}
				return fmt.Sprintf("installed %s", v), nil
			})
			c.Flags().BoolVar(&pre, "prerelease", false, "include prereleases")
		}
	}
}
