package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
)

func TestNarrowScreen(t *testing.T) {
	for _, language := range []string{"en", "zh-CN", "zh-TW", "ru"} {
		m := panel{p: model.Default(), lang: locale(language), status: model.Object{"state": "stopped"}, view: viewport.New()}
		out, _ := m.Update(tea.WindowSizeMsg{Width: 42, Height: 12})
		if !strings.Contains(out.View().Content, "BOXPILOT CLI") {
			t.Fatal(language)
		}
		for _, key := range []rune{'3', '4', '5', '8', '9'} {
			n, _ := out.Update(tea.KeyPressMsg{Code: key, Text: string(key)})
			if !n.View().AltScreen {
				t.Fatal("lost alt screen")
			}
		}
	}
}
