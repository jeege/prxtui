// Package sysproxy 设置或清除操作系统代理。
package sysproxy

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"prxtui/internal/model"
)

// Apply 根据配置设置系统代理。proxyAddr 形如 127.0.0.1:10808。
func Apply(cfg *model.Config, proxyAddr string) error {
	if cfg == nil {
		return fmt.Errorf("配置为空")
	}
	switch cfg.Proxy.Type {
	case model.SysProxySet:
		host, port, err := splitAddr(proxyAddr)
		if err != nil {
			return err
		}
		return setProxy(host, port, bypassList(cfg))
	case model.SysProxyClear:
		return clearProxy()
	default:
		return nil
	}
}

// Bypass 返回系统代理绕过列表。
func Bypass(cfg *model.Config) string {
	return strings.Join(bypassList(cfg), ",")
}

func bypassList(cfg *model.Config) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[strings.ToLower(s)] {
			return
		}
		seen[strings.ToLower(s)] = true
		out = append(out, s)
	}
	if cfg != nil {
		for _, item := range strings.FieldsFunc(cfg.Proxy.Exceptions, func(r rune) bool {
			return r == ',' || r == ';' || r == '\n'
		}) {
			add(item)
		}
		if cfg.Proxy.NotProxyLocal {
			add("localhost")
			add("127.0.0.1")
			add("::1")
		}
	}
	return out
}

func splitAddr(addr string) (string, int, error) {
	addr = strings.TrimSpace(strings.TrimPrefix(addr, "http://"))
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, fmt.Errorf("无效的代理地址 %s: %w", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, fmt.Errorf("无效的代理端口: %s", portStr)
	}
	if host == "" {
		host = "127.0.0.1"
	}
	return host, port, nil
}
