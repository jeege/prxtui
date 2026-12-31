package model

// Subscription 对应 v2rayN 的 SubItem。
type Subscription struct {
	ID         string `json:"id"`
	Remarks    string `json:"remarks"`
	URL        string `json:"url"`
	MoreURL    string `json:"moreUrl,omitempty"`
	Filter     string `json:"filter,omitempty"`
	UserAgent  string `json:"userAgent,omitempty"`
	Enabled    bool   `json:"enabled"`
	Interval   int    `json:"interval"` // 自动更新间隔（分钟），0 表示不自动更新
	UpdateTime int64  `json:"updateTime"`
	Sort       int    `json:"sort"`
	UsedProxy  bool   `json:"usedProxy,omitempty"`
}

// OutboundStat 出站流量统计。
type OutboundStat struct {
	Tag  string `json:"tag"`
	Up   uint64 `json:"up"`
	Down uint64 `json:"down"`
}

// ConnectionInfo 连接信息（sing-box Clash API）。
type ConnectionInfo struct {
	ID       string
	Host     string
	Network  string
	Rule     string
	Chain    string
	Outbound string
	Upload   int64
	Download int64
	Start    string
}

// TrafficSnapshot 实时流量快照。
type TrafficSnapshot struct {
	Up        uint64
	Down      uint64
	UpSpeed   uint64
	DownSpeed uint64
	Outbounds []OutboundStat
	Conns     []ConnectionInfo
}
