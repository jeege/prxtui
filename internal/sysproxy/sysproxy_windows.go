//go:build windows

package sysproxy

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

const internetSettingsKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s 失败: %v %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func setProxy(host string, port int, bypass []string) error {
	if err := run("reg", "add", internetSettingsKey, "/v", "ProxyEnable", "/t", "REG_DWORD", "/d", "1", "/f"); err != nil {
		return err
	}
	if err := run("reg", "add", internetSettingsKey, "/v", "ProxyServer", "/t", "REG_SZ", "/d", fmt.Sprintf("%s:%s", host, strconv.Itoa(port)), "/f"); err != nil {
		return err
	}
	if len(bypass) > 0 {
		if err := run("reg", "add", internetSettingsKey, "/v", "ProxyOverride", "/t", "REG_SZ", "/d", strings.Join(bypass, ";"), "/f"); err != nil {
			return err
		}
	}
	return nil
}

func clearProxy() error {
	return run("reg", "add", internetSettingsKey, "/v", "ProxyEnable", "/t", "REG_DWORD", "/d", "0", "/f")
}

// Current 返回注册表中的代理开关。
func Current() string {
	out, err := exec.Command("reg", "query", internetSettingsKey, "/v", "ProxyEnable").CombinedOutput()
	if err != nil {
		return "未知"
	}
	if strings.Contains(string(out), "0x1") {
		return "已开启"
	}
	return "已关闭"
}
