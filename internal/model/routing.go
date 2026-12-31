package model

import "strings"

// Rule 对应 v2rayN 的 RulesItem。
type Rule struct {
	ID          string   `json:"id"`
	Remarks     string   `json:"remarks,omitempty"`
	OutboundTag string   `json:"outboundTag"`
	Port        string   `json:"port,omitempty"`
	Network     string   `json:"network,omitempty"`
	Domain      []string `json:"domain,omitempty"`
	IP          []string `json:"ip,omitempty"`
	Protocol    []string `json:"protocol,omitempty"`
	InboundTag  []string `json:"inboundTag,omitempty"`
	Process     []string `json:"process,omitempty"`
	Enabled     bool     `json:"enabled"`
}

// RoutingItem 对应 v2rayN 的 RoutingItem，包含一组路由规则。
type RoutingItem struct {
	ID               string `json:"id"`
	Remarks          string `json:"remarks"`
	Rules            []Rule `json:"rules"`
	Enabled          bool   `json:"enabled"`
	IsActive         bool   `json:"isActive"`
	FinalOutboundTag string `json:"finalOutboundTag,omitempty"`
	DomainStrategy   string `json:"domainStrategy,omitempty"`
	Sort             int    `json:"sort"`
	UpdatedAt        int64  `json:"updatedAt,omitempty"`
}

// FinalOutbound 返回最终出站标签，默认为 proxy。
func (r *RoutingItem) FinalOutbound() string {
	if r == nil || strings.TrimSpace(r.FinalOutboundTag) == "" {
		return TagProxy
	}
	return strings.TrimSpace(r.FinalOutboundTag)
}

// Clone 返回路由配置的深拷贝。
func (r RoutingItem) Clone() RoutingItem {
	c := r
	c.Rules = make([]Rule, len(r.Rules))
	for i, rule := range r.Rules {
		rr := rule
		rr.Domain = append([]string(nil), rule.Domain...)
		rr.IP = append([]string(nil), rule.IP...)
		rr.Protocol = append([]string(nil), rule.Protocol...)
		rr.InboundTag = append([]string(nil), rule.InboundTag...)
		rr.Process = append([]string(nil), rule.Process...)
		c.Rules[i] = rr
	}
	return c
}

// DefaultRoutings 返回内置的三个路由规则集（对齐 v2rayN 内置规则）。
func DefaultRoutings() []RoutingItem {
	white := RoutingItem{
		ID:       NewID(),
		Remarks:  "V4-绕过大陆(Whitelist)",
		Enabled:  true,
		IsActive: true,
		Sort:     1,
		Rules: []Rule{
			{ID: NewID(), Remarks: "阻断udp443", OutboundTag: TagBlock, Port: "443", Network: "udp", Enabled: true},
			{ID: NewID(), Remarks: "绕过局域网IP", OutboundTag: TagDirect, IP: []string{"geoip:private"}, Enabled: true},
			{ID: NewID(), Remarks: "绕过局域网域名", OutboundTag: TagDirect, Domain: []string{"geosite:private"}, Enabled: true},
			{ID: NewID(), Remarks: "代理Google", OutboundTag: TagProxy, Domain: []string{"geosite:google"}, Enabled: true},
			{ID: NewID(), Remarks: "绕过中国IP", OutboundTag: TagDirect, IP: []string{"geoip:cn"}, Enabled: true},
			{ID: NewID(), Remarks: "绕过中国域名", OutboundTag: TagDirect, Domain: []string{"geosite:cn"}, Enabled: true},
		},
	}
	black := RoutingItem{
		ID:      NewID(),
		Remarks: "V4-黑名单(Blacklist)",
		Enabled: true,
		Sort:    2,
		Rules: []Rule{
			{ID: NewID(), Remarks: "绕过bittorrent", OutboundTag: TagDirect, Protocol: []string{"bittorrent"}, Enabled: true},
			{ID: NewID(), Remarks: "阻断udp443", OutboundTag: TagBlock, Port: "443", Network: "udp", Enabled: true},
			{ID: NewID(), Remarks: "绕过局域网IP", OutboundTag: TagDirect, IP: []string{"geoip:private"}, Enabled: true},
			{ID: NewID(), Remarks: "绕过局域网域名", OutboundTag: TagDirect, Domain: []string{"geosite:private"}, Enabled: true},
			{ID: NewID(), Remarks: "代理IP", OutboundTag: TagProxy, IP: []string{"geoip:facebook", "geoip:fastly", "geoip:google", "geoip:netflix", "geoip:telegram", "geoip:twitter"}, Enabled: true},
			{ID: NewID(), Remarks: "代理Google", OutboundTag: TagProxy, Domain: []string{"geosite:google"}, Enabled: true},
			{ID: NewID(), Remarks: "代理GFW", OutboundTag: TagProxy, Domain: []string{"geosite:gfw", "geosite:greatfire"}, Enabled: true},
		},
		FinalOutboundTag: TagDirect,
	}
	global := RoutingItem{
		ID:      NewID(),
		Remarks: "V4-全局(Global)",
		Enabled: true,
		Sort:    3,
		Rules: []Rule{
			{ID: NewID(), Remarks: "阻断udp443", OutboundTag: TagBlock, Port: "443", Network: "udp", Enabled: true},
			{ID: NewID(), Remarks: "绕过局域网IP", OutboundTag: TagDirect, IP: []string{"geoip:private"}, Enabled: true},
			{ID: NewID(), Remarks: "绕过局域网域名", OutboundTag: TagDirect, Domain: []string{"geosite:private"}, Enabled: true},
		},
	}
	return []RoutingItem{white, black, global}
}

// ActiveRouting 返回当前启用的路由规则集。
func ActiveRouting(items []RoutingItem) *RoutingItem {
	for i := range items {
		if items[i].IsActive {
			return &items[i]
		}
	}
	if len(items) > 0 {
		return &items[0]
	}
	return nil
}
