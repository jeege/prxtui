package core

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"prxtui/internal/model"
)

const maxLogLines = 500

// CoreDir 返回核心目录（保存二进制、生成配置与日志）。
func CoreDir(home string) string {
	return filepath.Join(home, "core")
}

// BinDir 返回核心可执行文件与资源文件目录。
func BinDir(home string) string {
	return filepath.Join(CoreDir(home), "bin")
}

// Manager 管理核心进程的生命周期与日志。
type Manager struct {
	mu        sync.Mutex
	cmd       *exec.Cmd
	core      string
	binary    string
	config    string
	home      string
	logs      []string
	running   bool
	startedAt time.Time
	lastErr   error
}

// NewManager 创建核心进程管理器。
func NewManager(home string) *Manager {
	return &Manager{home: home}
}

// Running 返回核心是否正在运行。
func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

// CoreType 返回正在运行的核心类型。
func (m *Manager) CoreType() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.core
}

// Binary 返回当前核心二进制路径。
func (m *Manager) Binary() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.binary
}

// ConfigPath 返回当前核心配置路径。
func (m *Manager) ConfigPath() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.config
}

// StartedAt 返回本次启动时间。
func (m *Manager) StartedAt() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startedAt
}

// LastError 返回最近一次运行错误。
func (m *Manager) LastError() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastErr
}

// Logs 返回日志副本。
func (m *Manager) Logs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.logs))
	copy(out, m.logs)
	return out
}

// ClearLogs 清空日志缓存。
func (m *Manager) ClearLogs() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = nil
}

func (m *Manager) appendLog(line string) {
	line = strings.TrimRight(line, "\r\n")
	if strings.TrimSpace(line) == "" {
		return
	}
	ts := time.Now().Format("15:04:05")
	m.mu.Lock()
	m.logs = append(m.logs, ts+" "+line)
	if len(m.logs) > maxLogLines {
		m.logs = m.logs[len(m.logs)-maxLogLines:]
	}
	m.mu.Unlock()
}

// FindBinary 按配置路径、下载目录、PATH 顺序查找核心可执行文件。
func FindBinary(cfg *model.Config, home, coreType string) (string, error) {
	if cfg == nil {
		cfg = model.DefaultConfig()
	}
	name := "xray"
	configured := cfg.Core.XrayPath
	if coreType == model.CoreSingBox {
		name = "sing-box"
		configured = cfg.Core.SingBoxPath
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	var candidates []string
	if strings.TrimSpace(configured) != "" {
		candidates = append(candidates, strings.TrimSpace(configured))
	}
	candidates = append(candidates,
		filepath.Join(BinDir(home), name),
		filepath.Join(CoreDir(home), name),
	)
	if p, err := exec.LookPath(strings.TrimSuffix(name, ".exe")); err == nil && p != "" {
		candidates = append(candidates, p)
	}
	for _, c := range candidates {
		if isExecutableFile(c) {
			if abs, err := filepath.Abs(c); err == nil {
				return abs, nil
			}
			return c, nil
		}
	}
	return "", fmt.Errorf("未找到 %s 核心，可在「设置」中配置路径或使用下载核心功能", strings.TrimSuffix(name, ".exe"))
}

// FindAnyBinary 查找任一可用的核心，优先 preferred。
func FindAnyBinary(cfg *model.Config, home, preferred string) (string, string, error) {
	order := []string{model.CoreXray, model.CoreSingBox}
	if preferred == model.CoreSingBox {
		order = []string{model.CoreSingBox, model.CoreXray}
	}
	var firstErr error
	for _, core := range order {
		p, err := FindBinary(cfg, home, core)
		if err == nil {
			return core, p, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		firstErr = fmt.Errorf("未找到可用的核心")
	}
	return "", "", firstErr
}

func isExecutableFile(p string) bool {
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0111 != 0
}

// Version 执行 `<binary> version` 并返回首行版本信息。
func Version(binary string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "version").CombinedOutput()
	if err != nil && len(out) == 0 {
		return "未知"
	}
	line := strings.Split(strings.TrimSpace(string(out)), "\n")[0]
	line = strings.TrimSpace(line)
	if len(line) > 80 {
		line = line[:80]
	}
	return line
}

// Start 生成配置并启动核心，返回实际使用的核心类型。
func (m *Manager) Start(in BuildInput) (string, error) {
	m.mu.Lock()
	if m.running {
		core := m.core
		m.mu.Unlock()
		return core, nil
	}
	m.mu.Unlock()

	if in.Home == "" {
		in.Home = m.home
	}
	coreType, cfgBytes, err := Build(in)
	if err != nil {
		return coreType, err
	}
	bin, err := FindBinary(in.Config, m.home, coreType)
	if err != nil {
		return coreType, err
	}
	dir := CoreDir(m.home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return coreType, err
	}
	cfgPath := filepath.Join(dir, fmt.Sprintf("config-%s.json", coreType))
	if err := os.WriteFile(cfgPath, cfgBytes, 0o600); err != nil {
		return coreType, err
	}

	cmd := exec.Command(bin, "run", "-c", cfgPath)
	cmd.Dir = filepath.Dir(bin)
	env := os.Environ()
	if coreType == model.CoreXray {
		env = append(env, "XRAY_LOCATION_ASSET="+filepath.Dir(bin))
	}
	cmd.Env = env
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return coreType, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return coreType, err
	}
	if err := cmd.Start(); err != nil {
		return coreType, fmt.Errorf("启动核心失败: %w", err)
	}

	m.mu.Lock()
	m.cmd = cmd
	m.core = coreType
	m.binary = bin
	m.config = cfgPath
	m.running = true
	m.startedAt = time.Now()
	m.lastErr = nil
	m.mu.Unlock()

	m.appendLog(fmt.Sprintf("启动 %s 核心: %s", coreType, bin))
	go m.readPipe(stdout)
	go m.readPipe(stderr)
	go m.waitProcess(cmd)

	// 等待片刻以捕获配置错误导致的立即退出。
	time.Sleep(350 * time.Millisecond)
	if !m.Running() {
		logs := m.Logs()
		msg := "核心启动后立即退出"
		if len(logs) > 0 {
			n := len(logs)
			if n > 3 {
				n = 3
			}
			msg += ": " + strings.Join(logs[len(logs)-n:], " | ")
		}
		return coreType, fmt.Errorf("%s", msg)
	}
	return coreType, nil
}

func (m *Manager) readPipe(r interface{ Read([]byte) (int, error) }) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		m.appendLog(sc.Text())
	}
}

func (m *Manager) waitProcess(cmd *exec.Cmd) {
	err := cmd.Wait()
	m.mu.Lock()
	if m.cmd == cmd {
		m.running = false
		m.lastErr = err
	}
	m.mu.Unlock()
	if err != nil {
		m.appendLog("核心进程已退出: " + err.Error())
	} else {
		m.appendLog("核心进程已停止")
	}
}

// Stop 停止核心进程。
func (m *Manager) Stop() error {
	m.mu.Lock()
	cmd := m.cmd
	running := m.running
	m.mu.Unlock()
	if cmd == nil || cmd.Process == nil || !running {
		return nil
	}
	if runtime.GOOS == "windows" {
		_ = cmd.Process.Kill()
	} else {
		_ = cmd.Process.Signal(syscall.SIGTERM)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !m.Running() {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	for i := 0; i < 20 && m.Running(); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

// Restart 重启核心。
func (m *Manager) Restart(in BuildInput) (string, error) {
	_ = m.Stop()
	return m.Start(in)
}

// LocalProxyAddr 返回本地混合入站地址。
func LocalProxyAddr(cfg *model.Config) string {
	port := 10808
	if cfg != nil && cfg.Inbound.Port > 0 {
		port = cfg.Inbound.Port
	}
	return fmt.Sprintf("127.0.0.1:%d", port)
}
