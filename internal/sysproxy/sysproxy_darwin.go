//go:build darwin

package sysproxy

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func networkServices() ([]string, error) {
	out, err := exec.Command("networksetup", "-listallnetworkservices").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("列出网络服务失败: %v %s", err, strings.TrimSpace(string(out)))
	}
	var services []string
	for i, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if i == 0 || line == "" || strings.HasPrefix(line, "*") {
			// 第一行是说明文字，带 * 表示禁用的服务。
			continue
		}
		services = append(services, line)
	}
	return services, nil
}

func runNetworkSetup(args ...string) error {
	out, err := exec.Command("networksetup", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("networksetup %s 失败: %v %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func setProxy(host string, port int, bypass []string) error {
	services, err := networkServices()
	if err != nil {
		return err
	}
	if len(services) == 0 {
		return fmt.Errorf("未找到可用的网络服务")
	}
	portStr := strconv.Itoa(port)
	var firstErr error
	for _, svc := range services {
		steps := [][]string{
			{"-setwebproxy", svc, host, portStr},
			{"-setwebproxystate", svc, "on"},
			{"-setsecurewebproxy", svc, host, portStr},
			{"-setsecurewebproxystate", svc, "on"},
			{"-setsocksfirewallproxy", svc, host, portStr},
			{"-setsocksfirewallproxystate", svc, "on"},
		}
		if len(bypass) > 0 {
			steps = append(steps, append([]string{"-setproxybypassdomains", svc}, bypass...))
		}
		for _, args := range steps {
			if err := runNetworkSetup(args...); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func clearProxy() error {
	services, err := networkServices()
	if err != nil {
		return err
	}
	var firstErr error
	for _, svc := range services {
		for _, args := range [][]string{
			{"-setwebproxystate", svc, "off"},
			{"-setsecurewebproxystate", svc, "off"},
			{"-setsocksfirewallproxystate", svc, "off"},
		} {
			if err := runNetworkSetup(args...); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// Current 返回第一个服务的 HTTP 代理状态，用于展示。
func Current() string {
	services, err := networkServices()
	if err != nil || len(services) == 0 {
		return "未知"
	}
	out, err := exec.Command("networksetup", "-getwebproxy", services[0]).CombinedOutput()
	if err != nil {
		return "未知"
	}
	text := string(out)
	enabled := strings.Contains(text, "Enabled: Yes")
	if !enabled {
		return "已关闭"
	}
	server, port := "", ""
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "Server:") {
			server = strings.TrimSpace(strings.TrimPrefix(line, "Server:"))
		}
		if strings.HasPrefix(line, "Port:") {
			port = strings.TrimSpace(strings.TrimPrefix(line, "Port:"))
		}
	}
	if server == "" {
		return "已开启"
	}
	return server + ":" + port
}
