//go:build linux

package sysproxy

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s 失败: %v %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// gsettingsAvailable 判断当前环境是否提供 GNOME gsettings 命令。
func gsettingsAvailable() bool {
	_, err := exec.LookPath("gsettings")
	return err == nil
}

func setProxy(host string, port int, bypass []string) error {
	if !gsettingsAvailable() {
		return fmt.Errorf("未找到 gsettings，无法设置 GNOME 系统代理；请手动将 HTTP/SOCKS 代理设为 %s:%d", host, port)
	}
	portStr := strconv.Itoa(port)
	ignores := strings.Join(bypass, ",")
	steps := [][]string{
		{"set", "org.gnome.system.proxy", "mode", "manual"},
		{"set", "org.gnome.system.proxy.http", "host", host},
		{"set", "org.gnome.system.proxy.http", "port", portStr},
		{"set", "org.gnome.system.proxy.https", "host", host},
		{"set", "org.gnome.system.proxy.https", "port", portStr},
		{"set", "org.gnome.system.proxy.socks", "host", host},
		{"set", "org.gnome.system.proxy.socks", "port", portStr},
		{"set", "org.gnome.system.proxy", "ignore-hosts", ignores},
	}
	for _, args := range steps {
		if err := run("gsettings", args...); err != nil {
			return err
		}
	}
	return nil
}

func clearProxy() error {
	if !gsettingsAvailable() {
		// 无 GNOME gsettings 的环境（如服务器/容器）本来就没有可清理的系统代理，静默成功。
		return nil
	}
	return run("gsettings", "set", "org.gnome.system.proxy", "mode", "none")
}

// Current 返回 GNOME 代理模式。
func Current() string {
	if !gsettingsAvailable() {
		return "不可用"
	}
	out, err := exec.Command("gsettings", "get", "org.gnome.system.proxy", "mode").CombinedOutput()
	if err != nil {
		return "未知"
	}
	return strings.Trim(strings.TrimSpace(string(out)), "'")
}
