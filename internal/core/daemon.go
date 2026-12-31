package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"prxtui/internal/model"
)

// ErrNotRunning 表示后台核心当前未运行。
var ErrNotRunning = errors.New("核心未在运行")

const (
	daemonStateFile = "daemon.json"
	daemonLogFile   = "core.log"
)

// DaemonState 记录后台核心进程的运行信息。
type DaemonState struct {
	PID       int       `json:"pid"`
	Core      string    `json:"core"`
	Binary    string    `json:"binary"`
	Config    string    `json:"config"`
	LogFile   string    `json:"log_file"`
	StartedAt time.Time `json:"started_at"`
}

// DaemonStatePath 返回后台核心状态文件路径。
func DaemonStatePath(home string) string {
	return filepath.Join(CoreDir(home), daemonStateFile)
}

// DaemonLogPath 返回后台核心日志文件路径。
func DaemonLogPath(home string) string {
	return filepath.Join(CoreDir(home), daemonLogFile)
}

// Daemon 管理以独立进程方式运行的核心，退出调用方后核心继续常驻。
type Daemon struct {
	opMu sync.Mutex
	home string
}

// NewDaemon 创建后台核心管理器。
func NewDaemon(home string) *Daemon {
	return &Daemon{home: home}
}

// Running 判断后台核心是否存活。
func (d *Daemon) Running() bool {
	_, err := d.Status()
	return err == nil
}

// CoreType 返回后台核心类型，未运行时返回空字符串。
func (d *Daemon) CoreType() string {
	state, err := d.Status()
	if err != nil {
		return ""
	}
	return state.Core
}

// Status 返回后台核心状态，未运行时返回 ErrNotRunning。
func (d *Daemon) Status() (*DaemonState, error) {
	state, err := readDaemonState(d.home)
	if err != nil {
		return nil, ErrNotRunning
	}
	if state.PID <= 0 || !processAlive(state.PID) {
		removeStateIfPID(d.home, state.PID)
		return nil, ErrNotRunning
	}
	return state, nil
}

// Start 生成配置并在独立会话中启动核心，返回实际使用的核心类型。
// 若核心已在运行，直接返回当前核心类型。
func (d *Daemon) Start(in BuildInput) (string, error) {
	d.opMu.Lock()
	defer d.opMu.Unlock()

	if state, err := d.Status(); err == nil {
		if processMatches(state.PID, state.Config) {
			return state.Core, nil
		}
		removeStateIfPID(d.home, state.PID)
	}
	if in.Home == "" {
		in.Home = d.home
	}
	coreType, cfgBytes, err := Build(in)
	if err != nil {
		return coreType, err
	}
	bin, err := FindBinary(in.Config, d.home, coreType)
	if err != nil {
		return coreType, err
	}
	dir := CoreDir(d.home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return coreType, err
	}
	cfgPath := filepath.Join(dir, fmt.Sprintf("config-%s.json", coreType))
	if abs, absErr := filepath.Abs(cfgPath); absErr == nil {
		cfgPath = abs
	}
	if err := os.WriteFile(cfgPath, cfgBytes, 0o600); err != nil {
		return coreType, err
	}

	logPath := DaemonLogPath(d.home)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return coreType, err
	}
	fmt.Fprintf(logFile, "\n=== %s 启动 %s 核心 ===\n", time.Now().Format("2006-01-02 15:04:05"), coreType)

	cmd := exec.Command(bin, "run", "-c", cfgPath)
	cmd.Dir = filepath.Dir(bin)
	env := os.Environ()
	if coreType == model.CoreXray {
		env = append(env, "XRAY_LOCATION_ASSET="+filepath.Dir(bin))
	}
	cmd.Env = env
	// stdin 为空时 os/exec 会重定向到空设备；输出直接写入日志文件。
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	configureDetached(cmd)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return coreType, fmt.Errorf("启动核心失败: %w", err)
	}
	_ = logFile.Close()

	pid := cmd.Process.Pid
	state := &DaemonState{
		PID:       pid,
		Core:      coreType,
		Binary:    bin,
		Config:    cfgPath,
		LogFile:   logPath,
		StartedAt: time.Now(),
	}
	if err := writeDaemonState(d.home, state); err != nil {
		_ = killProcess(pid)
		return coreType, err
	}

	// 在父进程存活期间回收子进程，避免僵尸进程；父进程退出后由系统接管。
	// 注意：该 goroutine 仅负责回收，不主动终止核心。
	go func() {
		_ = cmd.Wait()
		removeStateIfPID(d.home, pid)
	}()

	// 等待片刻以捕获配置错误导致的立即退出。
	time.Sleep(450 * time.Millisecond)
	if !processAlive(pid) {
		logs := readLogTail(logPath, 3)
		removeStateIfPID(d.home, pid)
		msg := "核心启动后立即退出"
		if len(logs) > 0 {
			msg += ": " + strings.Join(logs, " | ")
		}
		return coreType, fmt.Errorf("%s", msg)
	}
	return coreType, nil
}

// Stop 停止后台核心进程。
func (d *Daemon) Stop() error {
	d.opMu.Lock()
	defer d.opMu.Unlock()

	state, err := readDaemonState(d.home)
	if err != nil {
		return nil
	}
	if !processAlive(state.PID) {
		removeStateIfPID(d.home, state.PID)
		return nil
	}
	// PID 可能被其他进程复用：确认命令行仍指向我们的配置文件，避免误杀。
	if !processMatches(state.PID, state.Config) {
		removeStateIfPID(d.home, state.PID)
		return nil
	}
	_ = terminateProcess(state.PID)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(state.PID) {
			removeStateIfPID(d.home, state.PID)
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = killProcess(state.PID)
	for i := 0; i < 20 && processAlive(state.PID); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	removeStateIfPID(d.home, state.PID)
	return nil
}

// Restart 重启后台核心。
func (d *Daemon) Restart(in BuildInput) (string, error) {
	_ = d.Stop()
	return d.Start(in)
}

// Logs 读取后台核心日志文件的最后若干行。
func (d *Daemon) Logs() []string {
	return readLogTail(DaemonLogPath(d.home), maxLogLines)
}

// ClearLogs 清空后台核心日志文件。
func (d *Daemon) ClearLogs() {
	_ = os.Truncate(DaemonLogPath(d.home), 0)
}

func readDaemonState(home string) (*DaemonState, error) {
	b, err := os.ReadFile(DaemonStatePath(home))
	if err != nil {
		return nil, err
	}
	var state DaemonState
	if err := json.Unmarshal(b, &state); err != nil {
		return nil, err
	}
	return &state, nil
}

func writeDaemonState(home string, state *DaemonState) error {
	dir := CoreDir(home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	path := DaemonStatePath(home)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func removeStateIfPID(home string, pid int) {
	state, err := readDaemonState(home)
	if err != nil || state.PID != pid {
		return
	}
	_ = os.Remove(DaemonStatePath(home))
}

// readLogTail 读取文件末尾最多 maxLines 行，避免大日志文件一次性读入内存。
func readLogTail(path string, maxLines int) []string {
	const maxBytes = 256 * 1024
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return nil
	}
	size := info.Size()
	offset := int64(0)
	if size > maxBytes {
		offset = size - maxBytes
	}
	if _, err := f.Seek(offset, 0); err != nil {
		return nil
	}
	buf := make([]byte, size-offset)
	n, err := f.Read(buf)
	if err != nil && n == 0 {
		return nil
	}
	text := string(buf[:n])
	if offset > 0 {
		if idx := strings.IndexByte(text, '\n'); idx >= 0 {
			text = text[idx+1:]
		}
	}
	raw := strings.Split(strings.TrimRight(text, "\r\n"), "\n")
	lines := make([]string, 0, len(raw))
	for _, line := range raw {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		lines = append(lines, line)
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines
}
