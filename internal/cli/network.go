package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/BillBlueInnit/boxpilot-cli/internal/host/tproxy"
	"github.com/BillBlueInnit/boxpilot-cli/internal/rules"
)

func (s *session) network(root *cobra.Command) {
	a := group(root, "access", "Manage transparent access")
	s.add(a, "status", "Current and preferred access", 0, false, func([]string) (any, error) { return s.Status(s.profile), nil })
	s.add(a, "set MODE", "Apply auto, off, tun or tproxy", 1, true, func(args []string) (any, error) {
		if e := s.Access(s.profile, args[0], "", time.Minute); e != nil {
			return nil, e
		}
		return s.Status(s.profile), nil
	})
	t := group(root, "tproxy", "Linux transparent proxy")
	var scope, lan string
	var ttl time.Duration
	for _, name := range []string{"plan", "apply"} {
		c := s.add(t, name, "Inspect or activate TProxy", 0, name == "apply", func([]string) (any, error) {
			if scope != "host" && scope != "gateway" || scope == "gateway" && lan == "" || scope == "host" && lan != "" {
				return nil, fmt.Errorf("%w: gateway requires --lan-if, host takes none", usage)
			}
			p := s.profile
			p.LANIf = lan
			if e := p.Validate(); e != nil {
				return nil, e
			}
			caps := tproxy.Detect(p)
			if name == "plan" {
				m := M{"capabilities": caps}
				if caps.TProxy {
					if e := caps.Plan.CheckFree(); e != nil {
						m["conflict"] = e.Error()
					}
					if caps.Plan.Backend == "nft" {
						m["rules"] = caps.Plan.NFT()
					} else {
						m["rules"] = caps.Plan.Restore("-4")
					}
				}
				return m, nil
			}
			if ttl < 15*time.Second || ttl > 10*time.Minute {
				return nil, errors.New("confirmation must be between 15s and 10m")
			}
			if e := s.Access(p, "tproxy", lan, ttl); e != nil {
				return nil, e
			}
			return s.Status(p), nil
		})
		c.Flags().StringVar(&scope, "scope", "host", "host or gateway")
		c.Flags().StringVar(&lan, "lan-if", "", "gateway interface")
		c.Flags().DurationVar(&ttl, "confirm-within", time.Minute, "confirmation window")
	}
	s.add(t, "status", "Check journal and installed hooks", 0, false, func([]string) (any, error) {
		l, e := tproxy.Owned(s.Dir)
		if e != nil {
			return nil, e
		}
		l.Key = ""
		return M{"plan": l.Plan, "transaction": l.ID, "until": l.Until}, verify(s.Dir)
	})
	s.add(t, "confirm ID", "Confirm the active transaction", 1, true, func(args []string) (any, error) { return "confirmed", tproxy.Confirm(s.Dir, args[0]) })
	for _, name := range []string{"repair", "rollback"} {
		s.add(t, name, "Release owned TProxy hooks", 0, true, func([]string) (any, error) {
			if name == "repair" && !s.yes {
				l, e := tproxy.Owned(s.Dir)
				return M{"would_release": l.Plan, "confirm_with": "--yes"}, e
			}
			if e := tproxy.Release(s.Dir); e != nil {
				return nil, e
			}
			_ = os.Remove(s.Path("run/confirmed-plan.json"))
			if i, _ := s.Instance(); i.Access == "tproxy" {
				if e := s.Stop(); e != nil {
					return nil, e
				}
			}
			p := s.profile
			p.Access = "off"
			p.LANIf = ""
			return "transparent access disabled", s.Save(p)
		})
	}
	route := group(root, "route", "Trace the generated route order")
	var port int
	var proc, network string
	c := s.add(route, "test HOST", "Estimate a route offline", 1, false, func(args []string) (any, error) {
		p := s.profile
		cfg, e := s.Model(p, "off", 14)
		if e != nil {
			return nil, e
		}
		result := rules.Explain(cfg, rules.Query{Host: args[0], Mode: p.Mode, Port: port, Network: network, Process: proc})
		result["scope"] = "sing-box only, after intake"
		return result, nil
	})
	c.Flags().IntVar(&port, "port", 0, "destination port")
	c.Flags().StringVar(&proc, "process", "", "process name")
	c.Flags().StringVar(&network, "network", "tcp", "tcp or udp")
	conn := group(root, "connections", "Observe current traffic")
	s.add(conn, "list", "List active connection targets, rules and outbounds", 0, false, func([]string) (any, error) {
		i, e := s.Live()
		if e != nil {
			return nil, e
		}
		var v struct {
			Connections []struct {
				ID       string
				Rule     string
				Chains   []string
				Metadata struct {
					Host            string
					DestinationIP   string
					DestinationPort any
				}
			}
		}
		e = i.API.Do(s.Ctx, "GET", "connections", nil, &v)
		return v.Connections, e
	})
	var follow bool
	var limit int
	var filter, level string
	logs := group(root, "logs", "Inspect recent core logs")
	logs.RunE = s.exec(false, true, func([]string) (any, error) {
		if limit < 1 || limit > 10000 {
			return nil, usage
		}
		var last string
		for {
			v := s.Logs(limit, filter)
			if level != "" {
				var found []string
				for _, l := range v {
					if strings.Contains(l, strings.ToLower(level)) || strings.Contains(l, strings.ToUpper(level)) {
						found = append(found, l)
					}
				}
				v = found
			}
			if !follow {
				return v, nil
			}
			start := 0
			if last != "" {
				for j := len(v) - 1; j >= 0; j-- {
					if v[j] == last {
						start = j + 1
						break
					}
				}
			}
			if len(v) > start {
				_ = s.print(v[start:])
				last = v[len(v)-1]
			}
			select {
			case <-s.Ctx.Done():
				if errors.Is(s.Ctx.Err(), context.Canceled) {
					return nil, nil
				}
				return nil, s.Ctx.Err()
			case <-time.After(time.Second):
			}
		}
	})
	logs.Flags().BoolVarP(&follow, "follow", "f", false, "follow new entries")
	logs.Flags().IntVarP(&limit, "tail", "n", 200, "line count")
	logs.Flags().StringVar(&filter, "filter", "", "keyword")
	logs.Flags().StringVar(&level, "level", "", "level")
	s.add(logs, "clear", "Clear current log", 0, true, func([]string) (any, error) {
		if !s.yes {
			return nil, usage
		}
		return nil, os.Truncate(s.Path("run/sing-box.log"), 0)
	})
}

func verify(dir string) error {
	l, e := tproxy.Owned(dir)
	if e != nil {
		return e
	}
	return l.Verify()
}
