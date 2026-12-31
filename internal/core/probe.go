package core

import (
	"encoding/json"
	"fmt"

	"prxtui/internal/model"
)

// ProbeTarget 描述一个待探测节点及其本地探测端口。
type ProbeTarget struct {
	Profile model.Profile
	Port    int
}

// BuildProbeConfig 生成用于真连接探测的最小核心配置。
// 每个节点对应一个本地 SOCKS 入站，通过入站标签路由到独立出站，
// 不包含 DNS、规则集、统计、缓存等运行期配置。
func BuildProbeConfig(cfg *model.Config, coreType string, targets []ProbeTarget) ([]byte, error) {
	if cfg == nil {
		cfg = model.DefaultConfig()
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("没有需要探测的节点")
	}
	var (
		root map[string]any
		err  error
	)
	switch coreType {
	case model.CoreSingBox:
		root, err = buildSingBoxProbeConfig(cfg, targets)
	default:
		coreType = model.CoreXray
		root, err = buildXrayProbeConfig(cfg, targets)
	}
	if err != nil {
		return nil, fmt.Errorf("%s 探测配置生成失败: %w", coreType, err)
	}
	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func buildXrayProbeConfig(cfg *model.Config, targets []ProbeTarget) (map[string]any, error) {
	inbounds := make([]any, 0, len(targets))
	outbounds := make([]any, 0, len(targets)+1)
	rules := make([]any, 0, len(targets))
	for i, t := range targets {
		if t.Port <= 0 || t.Port > 65535 {
			return nil, fmt.Errorf("节点 %s 探测端口无效: %d", t.Profile.Remarks, t.Port)
		}
		inTag := fmt.Sprintf("in-%d", i)
		outTag := fmt.Sprintf("out-%d", i)
		inbounds = append(inbounds, map[string]any{
			"tag":      inTag,
			"listen":   "127.0.0.1",
			"port":     t.Port,
			"protocol": "socks",
			"settings": map[string]any{"auth": "noauth", "udp": false},
			"sniffing": map[string]any{"enabled": false},
		})
		ob, err := xrayProxyOutbound(&t.Profile, outTag, cfg)
		if err != nil {
			return nil, err
		}
		outbounds = append(outbounds, ob)
		rules = append(rules, map[string]any{
			"type":        "field",
			"inboundTag":  []string{inTag},
			"outboundTag": outTag,
		})
	}
	outbounds = append(outbounds, map[string]any{"tag": model.TagDirect, "protocol": "freedom"})
	return map[string]any{
		"log":       map[string]any{"loglevel": "warning"},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules":          rules,
		},
	}, nil
}

func buildSingBoxProbeConfig(cfg *model.Config, targets []ProbeTarget) (map[string]any, error) {
	inbounds := make([]any, 0, len(targets))
	outbounds := make([]any, 0, len(targets)+1)
	endpoints := make([]any, 0)
	rules := make([]any, 0, len(targets))
	for i, t := range targets {
		if t.Port <= 0 || t.Port > 65535 {
			return nil, fmt.Errorf("节点 %s 探测端口无效: %d", t.Profile.Remarks, t.Port)
		}
		inTag := fmt.Sprintf("in-%d", i)
		outTag := fmt.Sprintf("out-%d", i)
		inbounds = append(inbounds, map[string]any{
			"type":        "mixed",
			"tag":         inTag,
			"listen":      "127.0.0.1",
			"listen_port": t.Port,
		})
		ob, endpoint, err := singboxProxyOutbound(&t.Profile, outTag, cfg)
		if err != nil {
			return nil, err
		}
		if endpoint {
			endpoints = append(endpoints, ob)
		} else {
			outbounds = append(outbounds, ob)
		}
		rules = append(rules, map[string]any{
			"inbound":  []string{inTag},
			"outbound": outTag,
		})
	}
	outbounds = append(outbounds, map[string]any{"type": "direct", "tag": model.TagDirect})
	root := map[string]any{
		"log":       map[string]any{"level": "error", "timestamp": false},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"route": map[string]any{
			"rules": rules,
			"final": model.TagDirect,
		},
	}
	if len(endpoints) > 0 {
		root["endpoints"] = endpoints
	}
	return root, nil
}
