package core

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"prxtui/internal/model"
)

func writeFakeXray(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, "core", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n" +
		"echo \"fake xray starting: $*\"\n" +
		"trap 'echo fake xray stopping; exit 0' TERM INT\n" +
		"while true; do sleep 0.2; done\n"
	if err := os.WriteFile(filepath.Join(dir, "xray"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// TestDaemonLifecycle 使用假核心脚本验证后台启动、状态、日志与停止。
func TestDaemonLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("假核心使用 shell 脚本，跳过 Windows")
	}
	home := t.TempDir()
	writeFakeXray(t, home)

	p := model.Profile{
		ID: "probe", ConfigType: model.TypeTrojan, Remarks: "probe",
		Address: "127.0.0.1", Port: 1, Password: "secret",
		Network: model.NetRaw, StreamSecurity: model.SecurityTLS, Sni: "example.com", AllowInsecure: true,
	}
	in := testInput(p)
	in.Home = home
	in.Core = model.CoreXray

	d := NewDaemon(home)
	defer func() { _ = d.Stop() }()

	coreType, err := d.Start(in)
	if err != nil {
		t.Fatalf("start failed: %v", err)
	}
	if coreType != model.CoreXray {
		t.Fatalf("core = %s, want xray", coreType)
	}
	state, err := d.Status()
	if err != nil {
		t.Fatalf("status failed: %v", err)
	}
	if state.PID <= 0 || state.Core != model.CoreXray {
		t.Fatalf("unexpected state: %+v", state)
	}
	if _, err := os.Stat(state.Config); err != nil {
		t.Fatalf("config not written: %v", err)
	}
	if !d.Running() {
		t.Fatal("daemon not running")
	}

	// 重复启动应保持同一进程。
	if _, err := d.Start(in); err != nil {
		t.Fatalf("second start failed: %v", err)
	}
	state2, err := d.Status()
	if err != nil {
		t.Fatalf("second status failed: %v", err)
	}
	if state2.PID != state.PID {
		t.Fatalf("pid changed: %d -> %d", state.PID, state2.PID)
	}

	var joined string
	for i := 0; i < 200; i++ {
		joined = strings.Join(d.Logs(), "\n")
		if strings.Contains(joined, "fake xray starting") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(joined, "fake xray starting") {
		t.Fatalf("log missing startup line: %q", joined)
	}
	if !strings.Contains(joined, state.Config) {
		t.Fatalf("log missing config path: %q", joined)
	}

	d.ClearLogs()
	if got := d.Logs(); len(got) != 0 {
		t.Fatalf("logs not cleared: %v", got)
	}

	if err := d.Stop(); err != nil {
		t.Fatalf("stop failed: %v", err)
	}
	if d.Running() {
		t.Fatal("daemon still running after stop")
	}
	if _, err := d.Status(); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("status after stop = %v, want ErrNotRunning", err)
	}
	if _, err := os.Stat(DaemonStatePath(home)); !os.IsNotExist(err) {
		t.Fatalf("state file not removed: %v", err)
	}
}

// TestDaemonStaleState 验证失效的状态文件会被清理。
func TestDaemonStaleState(t *testing.T) {
	home := t.TempDir()
	stale := &DaemonState{PID: 1 << 30, Core: model.CoreXray, Config: filepath.Join(home, "core", "config-xray.json")}
	if err := writeDaemonState(home, stale); err != nil {
		t.Fatal(err)
	}
	d := NewDaemon(home)
	if d.Running() {
		t.Fatal("stale daemon should not be running")
	}
	if _, err := os.Stat(DaemonStatePath(home)); !os.IsNotExist(err) {
		t.Fatalf("stale state not removed: %v", err)
	}
}
