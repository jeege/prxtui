// Package core 负责生成 Xray / sing-box 配置并管理核心进程。
package core

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"

	"prxtui/internal/model"
)

// BuildInput 是生成核心配置所需的上下文。
type BuildInput struct {
	Config   *model.Config
	Profiles []model.Profile
	Active   *model.Profile
	Routing  *model.RoutingItem
	Core     string // xray | sing-box，为空时自动选择
	Home     string // 数据目录，用于定位本地 rule-set 缓存
}

// CanUseXray 判断节点是否可由 Xray 核心承载。
// Shadowsocks 若带有传输层/插件（如 v2ray-plugin ws/tls），Xray 不支持，需要 sing-box。
func CanUseXray(p *model.Profile) bool {
	if p == nil {
		return false
	}
	if !model.SupportsXray(p.ConfigType) {
		return false
	}
	switch p.ConfigType {
	case model.TypeShadowsocks:
		if p.NetworkName() != model.NetRaw || p.SecurityName() != "" || p.Transport.RawHeaderType == "http" {
			return false
		}
	}
	return true
}

// ResolveCore 根据节点与全局设置决定使用的核心。
func ResolveCore(cfg *model.Config, p *model.Profile) string {
	if p != nil {
		switch p.CoreType {
		case model.CoreXray:
			if CanUseXray(p) {
				return model.CoreXray
			}
			return model.CoreSingBox
		case model.CoreSingBox:
			if model.SupportsSingBox(p.ConfigType) {
				return model.CoreSingBox
			}
			return model.CoreXray
		}
	}
	preferred := model.CoreAuto
	if cfg != nil && cfg.Core.Preferred != "" {
		preferred = cfg.Core.Preferred
	}
	switch preferred {
	case model.CoreXray:
		if p == nil || CanUseXray(p) {
			return model.CoreXray
		}
		return model.CoreSingBox
	case model.CoreSingBox:
		if p == nil || model.SupportsSingBox(p.ConfigType) {
			return model.CoreSingBox
		}
		return model.CoreXray
	}
	if p == nil {
		return model.CoreXray
	}
	// sing-box 不支持 XHTTP，自动模式下优先交给 Xray。
	if p.NetworkName() == model.NetXHTTP && CanUseXray(p) {
		return model.CoreXray
	}
	if CanUseXray(p) {
		return model.CoreXray
	}
	if model.SupportsSingBox(p.ConfigType) {
		return model.CoreSingBox
	}
	return model.CoreXray
}

// Build 生成指定核心的配置内容，返回实际使用的核心与 JSON 字节。
func Build(in BuildInput) (string, []byte, error) {
	cfg := in.Config
	if cfg == nil {
		cfg = model.DefaultConfig()
	}
	if in.Active == nil {
		return "", nil, fmt.Errorf("未选择激活节点")
	}
	core := in.Core
	if core == "" {
		core = ResolveCore(cfg, in.Active)
	}
	var (
		data []byte
		err  error
	)
	switch core {
	case model.CoreSingBox:
		data, err = configSingBox(in)
		if err != nil {
			return core, nil, err
		}
	default:
		core = model.CoreXray
		data, err = configXray(in)
		if err != nil {
			return core, nil, err
		}
	}
	pretty, err := marshalIndent(data)
	if err != nil {
		return core, nil, err
	}
	return core, pretty, nil
}

func marshalIndent(data []byte) ([]byte, error) {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// FindProfile 按 ID 或备注查找节点。
func FindProfile(profiles []model.Profile, ref string) *model.Profile {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	ref = strings.TrimPrefix(ref, "remark:")
	for i := range profiles {
		if profiles[i].ID == ref {
			return &profiles[i]
		}
	}
	for i := range profiles {
		if profiles[i].Remarks == ref {
			return &profiles[i]
		}
	}
	return nil
}

func splitList(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ';'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if v := strings.TrimSpace(f); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func splitListLower(s string) []string {
	items := splitList(s)
	for i := range items {
		items[i] = strings.ToLower(items[i])
	}
	return items
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// parsePortSpec 将端口规则（如 "443" / "80,443" / "1000-2000"）解析为 sing-box 的 port 与 port_range。
func parsePortSpec(spec string) (ports []int, ranges []string) {
	for _, part := range splitList(spec) {
		if strings.Contains(part, "-") {
			ranges = append(ranges, part)
			continue
		}
		var n int
		if _, err := fmt.Sscanf(part, "%d", &n); err == nil && n > 0 {
			ports = append(ports, n)
		}
	}
	return ports, ranges
}

func isValidIP(s string) bool {
	return net.ParseIP(strings.Trim(s, "[]")) != nil
}

// dnsServerHostnames 从 DNS 地址列表（可能是 URL 形式）提取需要解析的主机名。
func dnsServerHostnames(lists ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, list := range lists {
		for _, addr := range splitList(list) {
			host := addr
			if strings.Contains(addr, "://") {
				if u, err := url.Parse(addr); err == nil {
					host = u.Hostname()
				}
			} else if h, _, err := net.SplitHostPort(addr); err == nil {
				host = h
			}
			host = strings.Trim(host, "[]")
			if host == "" || isValidIP(host) || strings.EqualFold(host, "localhost") {
				continue
			}
			if !seen[host] {
				seen[host] = true
				out = append(out, host)
			}
		}
	}
	return out
}
