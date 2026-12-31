package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"prxtui/internal/core"
	"prxtui/internal/store"
)

func keyRunes(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func press(app *App, msg tea.Msg) {
	app.Update(msg)
}

func TestAppSmoke(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr := core.NewDaemon(st.Home)
	app := New(st, mgr)
	press(app, tea.WindowSizeMsg{Width: 140, Height: 40})

	// 添加节点：按 a 输入分享链接并回车。
	press(app, keyRunes("a"))
	if !app.inputMode {
		t.Fatal("expected input mode after a")
	}
	press(app, keyRunes("vless://11111111-2222-3333-4444-555555555555@example.com:443?security=reality&sni=www.microsoft.com&pbk=PUBKEY&sid=abcd&type=tcp&flow=xtls-rprx-vision#US-Reality"))
	press(app, tea.KeyMsg{Type: tea.KeyEnter})
	if len(st.Profiles) != 1 {
		t.Fatalf("profiles = %d, want 1", len(st.Profiles))
	}
	if v := app.View(); !strings.Contains(v, "US-Reality") {
		t.Fatalf("profile not visible in view")
	}

	// 遍历所有页面与帮助，确保视图渲染不 panic。
	for _, k := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "?", "?", "1", "/", "US", "\r", "e", "NewName", "\r"} {
		if k == "\r" {
			press(app, tea.KeyMsg{Type: tea.KeyEnter})
		} else {
			press(app, keyRunes(k))
		}
		if v := app.View(); v == "" {
			t.Fatalf("empty view after key %q", k)
		}
	}
	if st.Profiles[0].Remarks != "US-RealityNewName" {
		t.Fatalf("remarks = %q, want US-RealityNewName", st.Profiles[0].Remarks)
	}

	// 路由页添加/编辑/删除规则。
	press(app, keyRunes("3"))
	press(app, keyRunes("a"))
	press(app, keyRunes("direct|test-rule|geosite:cn|||"))
	press(app, tea.KeyMsg{Type: tea.KeyEnter})
	routing := app.activeRouting()
	if routing == nil || len(routing.Rules) == 0 {
		t.Fatal("routing rule not added")
	}
	last := routing.Rules[len(routing.Rules)-1]
	if last.Remarks != "test-rule" || last.OutboundTag != "direct" {
		t.Fatalf("unexpected rule: %+v", last)
	}
	_ = app.View()
}
