package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/BillBlueInnit/boxpilot-cli/internal/convert"
	"github.com/BillBlueInnit/boxpilot-cli/internal/engine"
	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
	"github.com/BillBlueInnit/boxpilot-cli/internal/tui"
)

func input(file string, stdin bool) ([]byte, error) {
	if stdin {
		return engine.Limited(os.Stdin)
	}
	if file == "" {
		return nil, errors.New("use --file PATH or --stdin")
	}
	f, e := os.Open(file)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return engine.Limited(f)
}

func (s *session) sources(root *cobra.Command) {
	var due bool
	c := s.add(root, "update", "Refresh enabled subscriptions and rule sets", 0, true, func([]string) (any, error) { return s.Update(s.profile, due, "") })
	c.Flags().BoolVar(&due, "due", false, "refresh due sources only")
	for _, set := range []bool{false, true} {
		title, verb, key := "sub", "add", "subscriptions"
		if set {
			title, verb, key = "ruleset", "import", "rule_sets"
		}
		g := group(root, title, "Manage "+key)
		if set {
			s.add(g, "import-ini FILE", "Import HTTP(S) ruleset entries from ACL4SSR INI", 1, true, func(args []string) (any, error) {
				b, e := input(args[0], false)
				if e != nil {
					return nil, e
				}
				return s.ImportINI(s.profile, b)
			})
		}
		s.add(g, "list", "List sources without credentials", 0, false, func([]string) (any, error) { return s.profile.Public()[key], nil })
		for _, v := range []string{verb, "edit", "enable", "disable", "remove", "update", "move"} {
			var name, via, ua, include, exclude, target, file string
			var stdin bool
			var interval, shift int
			count := 1
			use := v + " ID"
			if v == verb {
				count = 0
				use = v
			}
			var cmd *cobra.Command
			cmd = s.add(g, use, "Manage a source", count, true, func(args []string) (any, error) {
				p := s.profile
				list := &p.Sources
				if set {
					list = &p.Sets
				}
				idx := len(*list)
				if len(args) > 0 {
					idx = slices.IndexFunc(*list, func(x model.Source) bool { return x.ID == args[0] })
					if idx < 0 {
						return nil, errors.New("source not found")
					}
				} else {
					*list = append(*list, model.Source{ID: model.Token()[:12], Interval: 720})
				}
				item := &(*list)[idx]
				id := item.ID
				switch v {
				case "remove":
					if !s.yes {
						return nil, errors.New("pass --yes to remove")
					}
					*list = slices.Delete(*list, idx, idx+1)
				case "update":
					return s.Update(p, false, id)
				case "move":
					to := idx + shift
					if to < 0 || to >= len(*list) {
						return nil, usage
					}
					(*list)[to], (*list)[idx] = (*list)[idx], (*list)[to]
				case "enable", "disable":
					item.Disabled = v == "disable"
				default:
					if v == verb || stdin || file != "" {
						if file != "" && set {
							path, e := filepath.Abs(file)
							if e != nil {
								return nil, e
							}
							item.URL = path
						} else {
							b, e := input(file, stdin)
							if e != nil {
								return nil, e
							}
							item.URL = strings.TrimSpace(string(b))
						}
						if item.URL == "" {
							return nil, errors.New("empty source")
						}
					}
					f := cmd.Flags()
					if name != "" {
						item.Name = model.Clean(name)
					}
					if f.Changed("via") {
						item.Via = via
					}
					if f.Changed("ua") {
						item.UA = ua
					}
					if f.Changed("interval") {
						item.Interval = interval
					}
					if f.Changed("include") {
						item.Include = include
					}
					if f.Changed("exclude") {
						item.Exclude = exclude
					}
					if set {
						if f.Changed("target") || v == verb {
							item.Target = target
						}
						if item.Name == "" {
							item.Name = id
						}
					}
					if e := p.Validate(); e != nil {
						return nil, e
					}
					if v == verb || stdin || file != "" || f.Changed("ua") {
						port := 0
						if _, e := s.Live(); e == nil {
							port = p.Port
						}
						if e := s.Refresh(item, port, set); e != nil {
							return nil, e
						}
					}
					if !set && !item.Disabled && !slices.ContainsFunc(p.Nodes(), func(n model.Node) bool { return n.Source == id }) {
						return nil, errors.New("source has no eligible unique nodes")
					}
				}
				return M{"id": id, "action": v}, s.Commit(p)
			})
			if v == verb || v == "edit" {
				f := cmd.Flags()
				f.StringVar(&name, "name", "", "display name")
				f.StringVar(&via, "via", "auto", "auto, direct, proxy")
				f.StringVar(&ua, "ua", "", "User-Agent")
				f.IntVar(&interval, "interval", 720, "refresh minutes, zero disables timer")
				f.StringVar(&file, "file", "", "file containing URL, or local rule file")
				f.BoolVar(&stdin, "stdin", false, "read URL from stdin")
				if set {
					f.StringVar(&target, "target", "proxy", "proxy, direct, reject, pool:NAME")
				} else {
					f.StringVar(&include, "include", "", "include regexp")
					f.StringVar(&exclude, "exclude", "", "exclude regexp")
				}
			}
			if v == "move" {
				cmd.Flags().IntVar(&shift, "by", -1, "relative position")
			}
		}
	}

	n := group(root, "node", "Manage and test nodes")
	s.add(n, "country ID", "Check exit country through Cloudflare and update the region hint", 1, true, func(args []string) (any, error) {
		p := s.profile
		code, e := s.ExitCountry(p, args[0])
		if e != nil {
			return nil, e
		}
		for j, sub := range p.Sources {
			for k, node := range sub.Nodes {
				if node.ID == args[0] {
					p.Sources[j].Nodes[k].Region = code
				}
			}
		}
		return code, s.Commit(p)
	})
	var file, keyword, selector, kind string
	var stdin, copyLink bool
	c = s.add(n, "import", "Import links, Clash or sing-box entries", 0, true, func([]string) (any, error) {
		b, e := input(file, stdin)
		if e != nil {
			return nil, e
		}
		p := s.profile
		m, e := s.Local(&p, b)
		if e != nil {
			return nil, e
		}
		return m, s.Commit(p)
	})
	c.Flags().StringVar(&file, "file", "", "subscription file")
	c.Flags().BoolVar(&stdin, "stdin", false, "read private data from stdin")
	c = s.add(n, "list", "List enabled nodes", 0, false, func([]string) (any, error) {
		out := []M{}
		for _, v := range s.profile.Nodes() {
			if strings.Contains(strings.ToLower(v.Name+v.Region+fmt.Sprint(v.Out["type"])), strings.ToLower(keyword)) {
				out = append(out, M{"id": v.ID, "name": v.Name, "region": v.Region, "protocol": v.Out["type"], "source": v.Source})
			}
		}
		return out, nil
	})
	c.Flags().StringVar(&keyword, "filter", "", "name, region or protocol")
	c = s.add(n, "select ID", "Set active selector", 1, true, func(args []string) (any, error) { return args[0], s.Select(s.profile, selector, args[0]) })
	c.Flags().StringVar(&selector, "group", "Proxy", "selector name")
	s.add(n, "pick", "Choose a node interactively", 0, false, func([]string) (any, error) {
		if s.asJSON {
			return nil, usage
		}
		return nil, tui.Run(s.App, true)
	})
	c = s.add(n, "share ID", "Export a credential-bearing URI", 1, false, func(args []string) (any, error) {
		for _, v := range s.profile.Nodes() {
			if v.ID == args[0] {
				link, e := convert.Share(v)
				if e != nil {
					return nil, e
				}
				if copyLink {
					if !tui.Interactive() || s.asJSON {
						return nil, errors.New("clipboard requires a TTY")
					}
					b := base64.StdEncoding.EncodeToString([]byte(link))
					seq := "\x1b]52;c;" + b + "\a"
					if os.Getenv("TMUX") != "" {
						seq = "\x1bPtmux;\x1b" + seq + "\x1b\\"
					} else if strings.HasPrefix(os.Getenv("TERM"), "screen") {
						seq = "\x1bP" + seq + "\x1b\\"
					}
					fmt.Print(seq)
					return nil, nil
				}
				return link, nil
			}
		}
		return nil, errors.New("node not found")
	})
	c.Flags().BoolVar(&copyLink, "copy", false, "send to terminal clipboard via OSC 52")
	s.add(n, "remove ID", "Remove a local node", 1, true, func(args []string) (any, error) {
		if !s.yes {
			return nil, usage
		}
		p := s.profile
		for j, x := range p.Sources {
			if x.ID == "local" {
				idx := slices.IndexFunc(x.Nodes, func(n model.Node) bool { return n.ID == args[0] })
				if idx >= 0 {
					p.Sources[j].Nodes = slices.Delete(x.Nodes, idx, idx+1)
					return "removed", s.Commit(p)
				}
			}
		}
		return nil, errors.New("local node not found")
	})
	c = s.add(n, "test [ID]", "Measure delay without changing the selected node", 0, true, func(args []string) (any, error) {
		var ids []string
		for _, v := range s.profile.Nodes() {
			if len(args) == 0 || v.ID == args[0] {
				ids = append(ids, v.ID)
			}
		}
		if len(ids) == 0 {
			return nil, errors.New("no matching nodes")
		}
		return s.Test(s.profile, ids, kind, 0)
	})
	c.Args = cobra.MaximumNArgs(1)
	c.Flags().StringVar(&kind, "kind", "url", "url or https")
	s.add(n, "speed ID", "Download up to 12 MB through one node", 1, true, func(args []string) (any, error) { return s.Test(s.profile, args, "speed", 12000000) })
	auto := group(root, "auto", "Automatic selector")
	var region string
	var mb int
	c = s.add(auto, "set STRATEGY", "fastest, steady, ordered, bandwidth", 1, true, func(args []string) (any, error) {
		p := s.profile
		p.Strategy = args[0]
		p.Region = region
		p.BudgetMB = mb
		if args[0] == "bandwidth" && mb < 6 {
			return nil, errors.New("specify --budget-mb >= 6")
		}
		return args[0], s.Commit(p)
	})
	c.Flags().StringVar(&region, "region", "", "preferred country code")
	c.Flags().IntVar(&mb, "budget-mb", 0, "download budget per UTC day")
	s.add(auto, "exclude ID", "Toggle exclusion from Auto", 1, true, func(args []string) (any, error) {
		p := s.profile
		if i := slices.Index(p.Exclude, args[0]); i >= 0 {
			p.Exclude = slices.Delete(p.Exclude, i, i+1)
		} else {
			p.Exclude = append(p.Exclude, args[0])
		}
		if !slices.ContainsFunc(p.Nodes(), func(n model.Node) bool { return !slices.Contains(p.Exclude, n.ID) }) {
			return nil, errors.New("cannot exclude every node")
		}
		return p.Exclude, s.Commit(p)
	})
	s.add(auto, "run", "Choose an eligible node now", 0, true, func([]string) (any, error) { return s.Auto(s.profile, false) })
}
