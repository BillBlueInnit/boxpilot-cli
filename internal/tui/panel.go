package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/BillBlueInnit/boxpilot-cli/internal/engine"
	"github.com/BillBlueInnit/boxpilot-cli/internal/host/tproxy"
	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
)

type panel struct {
	app                              engine.App
	p                                model.Profile
	status                           model.Object
	view                             viewport.Model
	page, idx, lang                  int
	search, stop, follow, busy, pick bool
	filter, note                     string
	rate                             string
	cancel                           context.CancelFunc
	stats                            map[string]engine.Reading
}

type snapshot struct {
	p      model.Profile
	status model.Object
	logs   []string
	rate   string
	err    error
}

type done struct {
	err   error
	stats []engine.Reading
	exit  bool
}

type tick time.Time

func Run(a engine.App, pick bool) error {
	if !Interactive() {
		return errors.New("a TTY is required")
	}
	p, e := a.Load()
	if e != nil {
		return e
	}
	m := panel{app: a, p: p, lang: locale(p.Language), status: a.Status(p), view: viewport.New(), follow: true, pick: pick, stats: map[string]engine.Reading{}}
	if pick {
		m.page = 3
	}
	_, e = tea.NewProgram(m, tea.WithContext(a.Ctx)).Run()
	return e
}

func (m panel) Init() tea.Cmd { return m.refresh() }

func (m panel) refresh() tea.Cmd {
	return func() tea.Msg {
		p, e := m.app.Load()
		if e != nil {
			return snapshot{err: e}
		}
		x := snapshot{p: p, status: m.app.Status(p)}
		if m.page == 9 {
			x.logs = m.app.Logs(250, m.filter)
		}
		if i, _ := m.app.Instance(); i.Alive() {
			var t struct{ Up, Down int64 }
			ctx, c := context.WithTimeout(m.app.Ctx, 1500*time.Millisecond)
			defer c()
			if i.API.Do(ctx, "GET", "traffic", nil, &t) == nil {
				x.rate = fmt.Sprintf("↓ %.1f   ↑ %.1f KiB/s", float64(t.Down)/1024, float64(t.Up)/1024)
			}
		}
		return x
	}
}

func (m panel) nodes() []model.Node {
	var out []model.Node
	for _, n := range m.p.Nodes() {
		if m.filter == "" || strings.Contains(strings.ToLower(n.Name+" "+n.Region+" "+fmt.Sprint(n.Out["type"])), strings.ToLower(m.filter)) {
			out = append(out, n)
		}
	}
	return out
}

func (m panel) tr(s string) string { return strings.Split(s, "|")[m.lang] }

func (m panel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.view.SetHeight(max(1, v.Height-9))
		m.view.SetWidth(max(12, v.Width-4))
	case snapshot:
		if v.err == nil {
			m.p = v.p
			m.lang = locale(v.p.Language)
			m.status = v.status
			m.rate = v.rate
			if v.logs != nil {
				m.view.SetContent(strings.Join(v.logs, "\n"))
				if m.follow {
					m.view.GotoBottom()
				}
			}
		} else {
			m.note = v.err.Error()
		}
		return m, tea.Tick(time.Second, func(t time.Time) tea.Msg { return tick(t) })
	case tick:
		return m, m.refresh()
	case done:
		m.busy = false
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
		if v.err != nil {
			m.note = model.Redact(v.err.Error())
		} else {
			m.note = "✓"
			for _, r := range v.stats {
				m.stats[r.ID] = r
			}
			if v.exit {
				return m, tea.Quit
			}
		}
	case tea.KeyPressMsg:
		key := v.String()
		if key == "ctrl+c" {
			if m.cancel != nil {
				m.cancel()
				return m, nil
			}
			return m, tea.Quit
		}
		if m.busy {
			if key == "esc" && m.cancel != nil {
				m.cancel()
			}
			return m, nil
		}
		if m.search {
			switch key {
			case "esc":
				m.search = false
				m.filter = ""
			case "enter":
				m.search = false
			case "backspace":
				s := []rune(m.filter)
				if len(s) > 0 {
					m.filter = string(s[:len(s)-1])
				}
			default:
				m.filter += v.Key().Text
			}
			m.idx = 0
			return m, nil
		}
		if m.stop {
			m.stop = false
			if key != "y" {
				return m, nil
			}
			key = "stop"
		}
		switch key {
		case "q", "esc", "0":
			if m.page == 0 || m.pick {
				return m, tea.Quit
			}
			m.page = 0
			m.idx = 0
			m.filter = ""
			return m, nil
		case "Q":
			m.stop = true
			return m, nil
		case "3", "4", "5", "6", "7", "8", "9":
			m.page = int(key[0] - '0')
			m.filter = ""
			m.idx = 0
			return m, nil
		case "/":
			if m.page == 3 || m.page == 9 {
				m.search = true
			}
			return m, nil
		case "up", "k":
			if m.page == 9 {
				m.follow = false
				m.view.ScrollUp(1)
			} else {
				m.idx = max(0, m.idx-1)
			}
			return m, nil
		case "down", "j":
			if m.page == 9 {
				m.follow = false
				m.view.ScrollDown(1)
			} else {
				m.idx = max(0, min(m.idx+1, len(m.nodes())-1))
			}
			return m, nil
		case "f":
			m.follow = !m.follow
			return m, nil
		case "enter", "t", "T", "s":
			if m.page != 3 || len(m.nodes()) == 0 {
				return m, nil
			}
		case "1", "2", "r", "stop", "u", "c":
		default:
			return m, nil
		}
		m.busy = true
		m.note = "…"
		ctx, cancel := context.WithCancel(m.app.Ctx)
		m.cancel = cancel
		return m, func() tea.Msg {
			a := m.app
			a.Ctx = ctx
			unlock, e := a.Lock()
			if e != nil {
				return done{err: e}
			}
			defer unlock()
			p, e := a.Load()
			if e != nil {
				return done{err: e}
			}
			switch key {
			case "stop":
				return done{err: a.Stop(), exit: true}
			case "1", "r":
				if i, _ := a.Instance(); i.Alive() && key == "1" {
					e = a.Stop()
				} else {
					e = a.Start(p, key == "r", time.Minute)
				}
			case "2":
				e = a.SetMode(p, map[string]string{"rule": "global", "global": "direct", "direct": "rule"}[p.Mode])
			case "c":
				if id, ok := m.status["confirm_id"].(string); ok {
					e = tproxy.Confirm(a.Dir, id)
				}
			case "u":
				_, e = a.Update(p, false, "")
			default:
				nodes := m.nodes()
				id := nodes[min(m.idx, len(nodes)-1)].ID
				if key == "enter" {
					return done{err: a.Select(p, "Proxy", id), exit: m.pick}
				}
				var ids []string
				for _, n := range nodes {
					ids = append(ids, n.ID)
				}
				size := int64(0)
				if key == "s" {
					ids = []string{id}
					size = 12000000
				}
				stats, e := a.Test(p, ids, map[string]string{"s": "speed", "t": "url", "T": "https"}[key], size)
				return done{err: e, stats: stats}
			}
			return done{err: e}
		}
	}
	return m, nil
}

func (m panel) View() tea.View {
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#48D8B4"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#93A5BF"))
	w := max(18, m.view.Width())
	height := max(2, m.view.Height())
	p := m.p
	var b strings.Builder
	access := p.Access
	if active, ok := m.status["active"].(string); ok {
		access = active
	}
	fmt.Fprintf(&b, "\n  %s   %v  ·  %s  ·  %s   %s\n", accent.Render("BOXPILOT CLI"), m.status["state"], p.Mode, access, m.rate)
	fmt.Fprintf(&b, "  %s\n\n", dim.Render(fmt.Sprintf("127.0.0.1:%d  /  %d nodes  /  %s   %s", p.Port, len(p.Nodes()), p.Preset, p.Fallback)))
	var lines []string
	switch m.page {
	case 0:
		lines = []string{m.tr("1   Start / stop|1   启动或停止|1   啟動或停止|1   Запуск / остановка"), m.tr("2   Switch mode|2   切换模式|2   切換模式|2   Режим"), m.tr("3   Nodes|3   节点与测速|3   節點與測速|3   Узлы"), m.tr("4   Subscriptions|4   订阅|4   訂閱|4   Подписки"), m.tr("5   Routing|5   分流|5   分流|5   Маршруты"), m.tr("6   Access|6   接入|6   接入|6   Подключение"), m.tr("7   Core|7   内核|7   核心|7   Ядро"), m.tr("8   Settings|8   设置|8   設定|8   Настройки"), m.tr("9   Logs|9   日志|9   日誌|9   Журнал")}
	case 3:
		ns := m.nodes()
		start := max(0, m.idx-height+2)
		for i, n := range ns {
			if i < start {
				continue
			}
			stat := ""
			if v, ok := m.stats[n.ID]; ok {
				stat = fmt.Sprintf("%d ms", v.MS)
				if v.Failed {
					stat = "×"
				} else if v.BPS > 0 {
					stat = fmt.Sprintf("%.2f MB/s", float64(v.BPS)/1e6)
				}
			}
			mark := " "
			if m.status["selected"] == n.ID {
				mark = "✓"
			}
			row := fmt.Sprintf("%s  %-3s  %-12v  %-12s  %s", mark, n.Region, n.Out["type"], stat, n.Name)
			if i == m.idx {
				row = accent.Render("› " + row)
			}
			lines = append(lines, row)
		}
		if len(ns) == 0 {
			lines = []string{"bp node import --stdin  ·  bp sub add --stdin"}
		}
	case 4:
		lines = append(lines, "u  update   ·   bp sub add --stdin")
		for _, x := range p.Sources {
			lines = append(lines, fmt.Sprintf("%s   %d  %s  %s", x.Name, len(x.Nodes), x.Quota, x.Error))
		}
	case 5:
		lines = []string{p.Preset + " / " + p.Fallback, "bp rule edit   ·   bp route test HOST"}
		for _, x := range p.Sets {
			lines = append(lines, x.Name+"  "+x.Target+"  "+x.Error)
		}
	case 6:
		c := tproxy.Detect(p)
		lines = []string{"TProxy  " + c.Reason, "TUN     " + c.TunReason, "bp access set auto  ·  bp doctor"}
	case 7:
		bin, _ := m.app.Core(p)
		lines = []string{bin, "bp core install  ·  bp core update"}
	case 8:
		lines = []string{m.app.Dir, "bp config show  ·  bp config set KEY VALUE"}
	case 9:
		b.WriteString(m.view.View() + "\n")
	}
	if m.page != 9 {
		for _, l := range lines[:min(height, len(lines))] {
			fmt.Fprintf(&b, "  %s\n", lipgloss.NewStyle().MaxWidth(w).Render(l))
		}
	}
	footer := m.tr("1–9  ·  r restart  ·  q back/exit  ·  Q stop|1–9  ·  r 重启  ·  q 返回或退出  ·  Q 停机|1–9  ·  r 重啟  ·  q 返回或離開  ·  Q 停機|1–9  ·  r перезапуск  ·  q выход  ·  Q остановить")
	if m.page == 3 {
		footer = m.tr("↵ select  / filter  t/T delay  s speed (12 MB)  Esc cancel|↵ 选择  / 搜索  t/T 延迟  s 测速 (12 MB)  Esc 取消|↵ 選擇  / 搜尋  t/T 延遲  s 測速 (12 MB)  Esc 取消|↵ выбор  / поиск  t/T задержка  s скорость (12 MB)  Esc отмена")
	}
	if m.page == 9 {
		footer = m.tr("j/k scroll  / filter  f follow  q back|j/k 滚动  / 搜索  f 跟随  q 返回|j/k 捲動  / 搜尋  f 跟隨  q 返回|j/k прокрутка  / поиск  f следить  q назад")
	}
	if m.search {
		footer = "/ " + m.filter + "▏"
	}
	if m.stop {
		footer = m.tr("Stop sing-box?  y / n|停止 sing-box？  y / n|停止 sing-box？  y / n|Остановить sing-box?  y / n")
	}
	if id, ok := m.status["confirm_id"].(string); ok {
		fmt.Fprintf(&b, "\n  %s  %s", accent.Render("TProxy · c confirm"), id)
	}
	fmt.Fprintf(&b, "\n  %s\n  %s", dim.Render(footer), model.Clean(m.note))
	view := tea.NewView(b.String())
	view.AltScreen = true
	return view
}
