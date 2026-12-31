//go:build !windows

package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// configureDetached 让核心运行在独立会话中，脱离终端与父进程进程组。
func configureDetached(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// processMatches 通过 ps 检查目标进程的命令行是否仍指向指定配置文件。
func processMatches(pid int, cfgPath string) bool {
	if cfgPath == "" {
		return true
	}
	out, err := exec.Command("ps", "-ww", "-p", strconv.Itoa(pid), "-o", "command=").Output()
	if err != nil {
		return true
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return false
	}
	return strings.Contains(s, cfgPath) || strings.Contains(s, filepath.Base(cfgPath))
}

func terminateProcess(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(syscall.SIGTERM)
}

func killProcess(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
