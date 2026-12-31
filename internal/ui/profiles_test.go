package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"prxtui/internal/core"
	"prxtui/internal/model"
	"prxtui/internal/nettest"
	"prxtui/internal/store"
)

func newProfilesTestApp(t *testing.T) (*App, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := New(st, core.NewDaemon(st.Home))
	press(app, tea.WindowSizeMsg{Width: 140, Height: 40})
	return app, st
}

func profileIDs(list []model.Profile) []string {
	out := make([]string, 0, len(list))
	for _, p := range list {
		out = append(out, p.ID)
	}
	return out
}

func TestProfilesSortByDelayKey(t *testing.T) {
	app, st := newProfilesTestApp(t)
	st.Profiles = []model.Profile{
		{ID: "slow", ConfigType: model.TypeVLESS, Remarks: "slow", Address: "a.example.com", Port: 443, Password: "u", Delay: 180},
		{ID: "fast", ConfigType: model.TypeVLESS, Remarks: "fast", Address: "b.example.com", Port: 443, Password: "u", Delay: 30},
		{ID: "failed", ConfigType: model.TypeVLESS, Remarks: "failed", Address: "c.example.com", Port: 443, Password: "u", Delay: model.DelayFailed},
		{ID: "untested", ConfigType: model.TypeVLESS, Remarks: "untested", Address: "d.example.com", Port: 443, Password: "u"},
	}
	st.Config.IndexID = "slow"

	press(app, keyRunes("s"))
	want := []string{"fast", "slow", "untested", "failed"}
	if got := profileIDs(st.Profiles); !slices.Equal(got, want) {
		t.Fatalf("sorted profiles = %v, want %v", got, want)
	}
	if p := app.currentProfile(); p == nil || p.ID != "slow" {
		t.Fatalf("cursor should stay on slow, got %+v", p)
	}
	if !strings.Contains(app.status, "已按延迟排序") {
		t.Fatalf("status = %q", app.status)
	}

	reloaded, err := store.Open(st.Home)
	if err != nil {
		t.Fatal(err)
	}
	if got := profileIDs(reloaded.Profiles); !slices.Equal(got, want) {
		t.Fatalf("persisted order = %v, want %v", got, want)
	}

	press(app, keyRunes("s"))
	if got := profileIDs(st.Profiles); !slices.Equal(got, want) {
		t.Fatalf("order should remain sorted after pressing s again: %v", got)
	}
}

func TestProfilesRetestClearsOldResults(t *testing.T) {
	app, st := newProfilesTestApp(t)
	st.Profiles = []model.Profile{
		{ID: "a", ConfigType: model.TypeVLESS, Remarks: "A", Address: "a.example.com", Port: 443, Password: "u", Delay: 55, Speed: 3.5},
		{ID: "b", ConfigType: model.TypeVLESS, Remarks: "B", Address: "b.example.com", Port: 443, Password: "u", Delay: model.DelayFailed, Speed: 1.2},
	}
	st.Config.IndexID = "a"

	press(app, keyRunes("t"))
	if st.Profiles[0].Delay != 0 {
		t.Fatalf("single retest should clear delay, got %d", st.Profiles[0].Delay)
	}
	if st.Profiles[0].Speed != 3.5 {
		t.Fatalf("single latency retest should keep speed, got %v", st.Profiles[0].Speed)
	}

	app.clearAllDelays()
	for _, p := range st.Profiles {
		if p.Delay != 0 {
			t.Fatalf("delay of %s not cleared: %d", p.ID, p.Delay)
		}
	}
	if st.Profiles[1].Speed != 1.2 {
		t.Fatalf("batch latency retest should keep speed, got %v", st.Profiles[1].Speed)
	}
}

func TestProfilesFastNavigationKeys(t *testing.T) {
	app, st := newProfilesTestApp(t)
	for i := 0; i < 100; i++ {
		st.Profiles = append(st.Profiles, model.Profile{
			ID: fmt.Sprintf("p%03d", i), ConfigType: model.TypeVLESS,
			Remarks: fmt.Sprintf("P%d", i), Address: "a.example.com", Port: 443, Password: "u",
		})
	}
	page := app.profilePageSize()
	if page <= 10 {
		t.Fatalf("page size too small for 40-row screen: %d", page)
	}

	press(app, tea.KeyMsg{Type: tea.KeyPgDown})
	if app.profileCursor != page {
		t.Fatalf("pgdown cursor = %d, want %d", app.profileCursor, page)
	}
	press(app, tea.KeyMsg{Type: tea.KeyCtrlD})
	if app.profileCursor != page+maxInt(1, page/2) {
		t.Fatalf("ctrl+d cursor = %d", app.profileCursor)
	}
	press(app, tea.KeyMsg{Type: tea.KeyPgUp})
	if app.profileCursor != maxInt(1, page/2) {
		t.Fatalf("pgup cursor = %d", app.profileCursor)
	}
	press(app, keyRunes("H"))
	if app.profileCursor != 0 {
		t.Fatalf("H cursor = %d, want 0", app.profileCursor)
	}
	press(app, keyRunes("G"))
	if app.profileCursor != 99 {
		t.Fatalf("G cursor = %d, want 99", app.profileCursor)
	}
	press(app, tea.KeyMsg{Type: tea.KeyHome})
	if app.profileCursor != 0 {
		t.Fatalf("home cursor = %d, want 0", app.profileCursor)
	}
}

func TestProfilesRemoveDuplicatesKey(t *testing.T) {
	app, st := newProfilesTestApp(t)
	st.Profiles = []model.Profile{
		{ID: "a1", ConfigType: model.TypeVLESS, Remarks: "A1", Address: "a.example.com", Port: 443, Password: "u"},
		{ID: "a2", ConfigType: model.TypeVLESS, Remarks: "A2", Address: "a.example.com", Port: 443, Password: "u"},
		{ID: "b", ConfigType: model.TypeVLESS, Remarks: "B", Address: "b.example.com", Port: 443, Password: "u"},
	}
	st.Config.IndexID = "a1"

	press(app, keyRunes("D"))
	if !app.inputMode {
		t.Fatal("dedupe should ask for confirmation")
	}
	press(app, keyRunes("y"))
	press(app, tea.KeyMsg{Type: tea.KeyEnter})
	if len(st.Profiles) != 2 {
		t.Fatalf("profiles = %+v", st.Profiles)
	}
	if st.Profiles[0].ID != "a1" || st.Profiles[1].ID != "b" {
		t.Fatalf("unexpected profiles after dedupe: %+v", st.Profiles)
	}

	press(app, keyRunes("D"))
	if app.inputMode {
		t.Fatal("no confirmation should be shown when no duplicates")
	}
	if !strings.Contains(app.status, "没有重复") {
		t.Fatalf("status = %q", app.status)
	}
}

func TestProfilesRemoveInvalidKey(t *testing.T) {
	app, st := newProfilesTestApp(t)
	st.Profiles = []model.Profile{
		{ID: "bad", ConfigType: model.TypeVLESS, Remarks: "bad", Address: "", Port: 0},
		{ID: "good", ConfigType: model.TypeVLESS, Remarks: "good", Address: "b.example.com", Port: 443, Password: "u"},
		{ID: "failed", ConfigType: model.TypeVLESS, Remarks: "failed", Address: "c.example.com", Port: 443, Password: "u", Delay: model.DelayFailed},
	}
	st.Config.IndexID = "bad"

	press(app, keyRunes("I"))
	if !app.inputMode {
		t.Fatal("invalid cleanup should ask for confirmation")
	}
	press(app, keyRunes("y"))
	press(app, tea.KeyMsg{Type: tea.KeyEnter})
	if len(st.Profiles) != 1 || st.Profiles[0].ID != "good" {
		t.Fatalf("profiles after cleanup = %+v", st.Profiles)
	}
	if st.Config.IndexID != "good" {
		t.Fatalf("active profile = %q, want good", st.Config.IndexID)
	}
}

func TestDrainLatencyResults(t *testing.T) {
	app, st := newProfilesTestApp(t)
	st.Profiles = []model.Profile{
		{ID: "a", ConfigType: model.TypeVLESS, Remarks: "A", Address: "a.example.com", Port: 443, Password: "u"},
		{ID: "b", ConfigType: model.TypeVLESS, Remarks: "B", Address: "b.example.com", Port: 443, Password: "u"},
	}
	st.Config.IndexID = "a"
	ch := make(chan nettest.Result, 2)
	app.latencyCh = ch
	app.testingAll = true
	app.latencyTotal = 2
	app.latencyCursorID = "a"

	ch <- nettest.Result{ProfileID: "a", LatencyMs: 42}
	app.drainLatencyResults()
	if !app.testingAll {
		t.Fatal("testingAll should remain true while channel is open")
	}
	if app.latencyDone != 1 || st.Profiles[0].Delay != 42 {
		t.Fatalf("progress not applied: done=%d delay=%d", app.latencyDone, st.Profiles[0].Delay)
	}
	if !strings.Contains(app.status, "(1/2") {
		t.Fatalf("status = %q", app.status)
	}

	ch <- nettest.Result{ProfileID: "b", Err: fmt.Errorf("timeout")}
	close(ch)
	app.drainLatencyResults()
	if app.testingAll || app.latencyCh != nil {
		t.Fatal("testing should be finished")
	}
	if st.Profiles[1].Delay != model.DelayFailed || app.latencyFailed != 1 {
		t.Fatalf("failed result not applied: delay=%d failed=%d", st.Profiles[1].Delay, app.latencyFailed)
	}
	if !strings.Contains(app.status, "共 2 个，失败 1 个") {
		t.Fatalf("status = %q", app.status)
	}
}

func TestProfilesRealBatchKey(t *testing.T) {
	app, st := newProfilesTestApp(t)
	st.Profiles = []model.Profile{
		{ID: "a", ConfigType: model.TypeVLESS, Remarks: "A", Address: "a.example.com", Port: 443, Password: "u", Delay: 55, Speed: 2.1},
		{ID: "b", ConfigType: model.TypeVLESS, Remarks: "B", Address: "b.example.com", Port: 443, Password: "u", Delay: model.DelayFailed, Speed: 1.2},
	}
	st.Config.IndexID = "a"

	press(app, keyRunes("R"))
	if !app.testingAll || !app.testingReal || app.latencyCh == nil {
		t.Fatalf("real batch should start: testingAll=%v testingReal=%v ch=%v", app.testingAll, app.testingReal, app.latencyCh)
	}
	for _, p := range st.Profiles {
		if p.Delay != 0 {
			t.Fatalf("old delay of %s should be cleared, got %d", p.ID, p.Delay)
		}
	}
	if st.Profiles[0].Speed != 2.1 {
		t.Fatalf("real test should keep speed, got %v", st.Profiles[0].Speed)
	}
	if !strings.Contains(app.status, "真连接测速") {
		t.Fatalf("status = %q", app.status)
	}
	if app.latencyCh == nil {
		t.Fatal("latency channel should be set")
	}

	app.latencyCh <- nettest.Result{ProfileID: "a", LatencyMs: 88}
	app.drainLatencyResults()
	if st.Profiles[0].Delay != 88 || !strings.Contains(app.status, "正在进行真连接测速") {
		t.Fatalf("progress not applied: delay=%d status=%q", st.Profiles[0].Delay, app.status)
	}
	app.latencyCh <- nettest.Result{ProfileID: "b", Err: fmt.Errorf("blocked")}
	close(app.latencyCh)
	app.drainLatencyResults()
	if app.testingAll || app.testingReal || app.latencyCh != nil {
		t.Fatal("real test should finish")
	}
	if st.Profiles[1].Delay != model.DelayFailed || app.latencyFailed != 1 {
		t.Fatalf("failed result not applied: delay=%d failed=%d", st.Profiles[1].Delay, app.latencyFailed)
	}
	if !strings.Contains(app.status, "真连接测速完成：共 2 个，失败 1 个") {
		t.Fatalf("status = %q", app.status)
	}
}

func TestRealLatencyBatchTimeoutScalesWithCount(t *testing.T) {
	cfg := model.DefaultConfig()
	cfg.SpeedTest.Timeout = 10
	cfg.SpeedTest.Concurrency = 8
	small := realLatencyBatchTimeout(cfg, 8)
	large := realLatencyBatchTimeout(cfg, 1000)
	if small >= large {
		t.Fatalf("timeout should scale: small=%v large=%v", small, large)
	}
	if large < time.Duration(1000/8)*10*time.Second {
		t.Fatalf("large timeout too short: %v", large)
	}
}

func TestLatencyBatchTimeoutScalesWithCount(t *testing.T) {
	cfg := model.DefaultConfig()
	cfg.SpeedTest.Timeout = 10
	cfg.SpeedTest.Concurrency = 8
	small := latencyBatchTimeout(cfg, 8)
	large := latencyBatchTimeout(cfg, 1000)
	if small >= large {
		t.Fatalf("timeout should scale: small=%v large=%v", small, large)
	}
	if large < time.Duration(1000/8)*10*time.Second {
		t.Fatalf("large timeout too short: %v", large)
	}
}
