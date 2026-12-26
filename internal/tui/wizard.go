package tui

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/BillBlueInnit/boxpilot-cli/internal/engine"
	"github.com/BillBlueInnit/boxpilot-cli/internal/host/tproxy"
	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
	"github.com/BillBlueInnit/boxpilot-cli/internal/update"
)

func Interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func locale(code string) int {
	if code == "system" || code == "" {
		code = os.Getenv("LC_ALL")
		if code == "" {
			code = os.Getenv("LANG")
		}
	}
	code = strings.ReplaceAll(strings.ToLower(code), "_", "-")
	switch {
	case strings.HasPrefix(code, "zh-tw"), strings.HasPrefix(code, "zh-hk"):
		return 2
	case strings.HasPrefix(code, "zh"):
		return 1
	case strings.HasPrefix(code, "ru"):
		return 3
	}
	return 0
}

func Wizard(a engine.App) error {
	if !Interactive() {
		return errors.New("interactive terminal required")
	}
	if _, e := a.Load(); e == nil {
		return Run(a, false)
	} else if !os.IsNotExist(e) {
		return e
	}
	p := model.Default()
	r := bufio.NewReader(os.Stdin)
	var err error
	ask := func(label, def string) string {
		if err != nil {
			return ""
		}
		fmt.Printf("%s [%s] › ", label, def)
		var s string
		s, err = r.ReadString('\n')
		if s = strings.TrimSpace(s); s == "" {
			return def
		}
		return s
	}
	fmt.Println("\n  BoxPilot CLI   /   01   Setup")
	p.Language = ask("Language  en · zh-CN · zh-TW · ru", "system")
	lang := locale(p.Language)
	tr := func(s string) string { return strings.Split(s, "|")[lang] }
	_, e := a.Core(p)
	download := false
	if e != nil {
		p.Core = ask(tr("Path to sing-box|sing-box 路径|sing-box 路徑|Путь к sing-box"), "")
		if p.Core == "" {
			download = ask(tr("Download official core|下载官方内核|下載官方核心|Скачать ядро")+" (y/N)", "n") == "y"
			if download {
				p.Mirror = ask("GitHub mirror", "")
			}
		}
	}
	p.Preset = ask("Preset  server · daily · custom", "server")
	p.Ads = p.Preset == "daily"
	p.Fallback = ask("Fallback  bypass-cn · direct · proxy", "bypass-cn")
	caps := tproxy.Detect(p)
	fmt.Printf("\n  02   TProxy   %s\n       TUN      %s\n", caps.Reason, caps.TunReason)
	p.Access = ask(tr("Network intake|接入模式|接入模式|Режим доступа")+"  auto → "+caps.Prefer()+" · tproxy · tun · off", "auto")
	if e := p.Validate(); e != nil {
		return e
	}
	chosen, e := caps.Resolve(p.Access)
	if e != nil {
		return e
	}
	kind := ask(tr("Source|来源|來源|Источник")+"  sub · node · skip", "skip")
	if kind == "sub" || kind == "node" {
		fmt.Print(tr("Paste link (hidden)|粘贴链接（隐藏）|貼上連結（隱藏）|Вставьте ссылку") + " › ")
		b, e := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if e != nil {
			return e
		}
		if kind == "sub" {
			sub := model.Source{ID: model.Token()[:12], URL: strings.TrimSpace(string(b)), Interval: 720}
			if e = a.Refresh(&sub, 0, false); e != nil {
				return e
			}
			p.Sources = []model.Source{sub}
		} else {
			if _, e = a.Local(&p, b); e != nil {
				return e
			}
		}
	}
	fmt.Printf("\n  03   %s\n       %s   /   %s   /   %d nodes   /   HTTP + SOCKS  127.0.0.1:%d\n", a.Dir, chosen, p.Preset, len(p.Nodes()), p.Port)
	if chosen == "tproxy" {
		fmt.Println("  TProxy changes host routes. Confirm with bp tproxy confirm ID within 60s.")
	}
	if chosen == "tun" {
		fmt.Println("  TUN changes host routes.")
	}
	if ask(tr("Save settings|保存配置|儲存設定|Сохранить")+" (y/N)", "n") != "y" || err != nil {
		return err
	}
	start := len(p.Nodes()) > 0 && ask(tr("Start now|立即启动|立即啟動|Запустить")+" (y/N)", "n") == "y"
	unlock, e := a.Lock()
	if e != nil {
		return e
	}
	e = a.Init(p)
	if e == nil && download {
		var asset update.Asset
		asset, e = update.Find(a.Ctx, false, false)
		if e == nil {
			var data []byte
			data, e = update.Download(a.Ctx, asset, p.Mirror, false)
			if e == nil {
				e = store.Atomic(a.Path("core/"+update.Name(false)), data, 0755)
			}
		}
	}
	if e == nil && start {
		e = a.Start(p, false, time.Minute)
	}
	unlock()
	if e != nil {
		return e
	}
	return Run(a, false)
}
