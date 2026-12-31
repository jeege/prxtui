// Package stats 采集核心流量统计信息。
package stats

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"prxtui/internal/model"
)

// Snapshot 是一次流量统计快照。
type Snapshot struct {
	Up        int64 // 每秒上传字节
	Down      int64 // 每秒下载字节
	UpTotal   int64 // 累计上传字节
	DownTotal int64 // 累计下载字节
	Conns     int   // 当前连接数
	Memory    int64 // 内存占用（若可用）
	OK        bool  // 是否成功采集
}

// FormatBytes 将字节数格式化为易读字符串。
func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// FormatRate 格式化速率。
func FormatRate(bps int64) string {
	return FormatBytes(bps) + "/s"
}

// Poller 按秒轮询核心统计接口。
type Poller struct {
	core      string
	metrics   string
	clashPort int
	client    *http.Client
	prevUp    int64
	prevDown  int64
	hasPrev   bool
}

// NewPoller 创建统计轮询器。
func NewPoller(core string, metricsPort, clashPort int) *Poller {
	return &Poller{
		core:      core,
		metrics:   fmt.Sprintf("http://127.0.0.1:%d", metricsPort),
		clashPort: clashPort,
		client:    &http.Client{Timeout: 2 * time.Second},
	}
}

// Run 启动轮询，直到 ctx 取消。每秒调用一次 onUpdate。
func (p *Poller) Run(ctx context.Context, onUpdate func(Snapshot)) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			snap := p.poll(ctx)
			if onUpdate != nil {
				onUpdate(snap)
			}
		}
	}
}

func (p *Poller) poll(ctx context.Context) Snapshot {
	if p.core == model.CoreSingBox {
		return p.pollSingBox(ctx)
	}
	return p.pollXray(ctx)
}

// Snapshot 立即采集一次统计数据。
func (p *Poller) Snapshot(ctx context.Context) Snapshot {
	return p.poll(ctx)
}

// ConnInfo 描述一条代理连接。
type ConnInfo struct {
	Host      string
	Network   string
	Rule      string
	Chain     string
	Outbound  string
	Upload    int64
	Download  int64
	StartTime string
}

// FetchConnections 获取当前连接列表（目前仅 sing-box Clash API 支持）。
func FetchConnections(core string, clashPort int) ([]ConnInfo, error) {
	if core != model.CoreSingBox {
		return nil, nil
	}
	client := &http.Client{Timeout: 2 * time.Second}
	url := fmt.Sprintf("http://127.0.0.1:%d/connections", clashPort)
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var body struct {
		Connections []struct {
			Metadata struct {
				Host          string `json:"host"`
				DestinationIP string `json:"destinationIP"`
				Network       string `json:"network"`
			} `json:"metadata"`
			Upload      int64    `json:"upload"`
			Download    int64    `json:"download"`
			Rule        string   `json:"rule"`
			RulePayload string   `json:"rulePayload"`
			Chains      []string `json:"chains"`
			Start       string   `json:"start"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return nil, err
	}
	out := make([]ConnInfo, 0, len(body.Connections))
	for _, c := range body.Connections {
		host := c.Metadata.Host
		if host == "" {
			host = c.Metadata.DestinationIP
		}
		out = append(out, ConnInfo{
			Host:      host,
			Network:   c.Metadata.Network,
			Rule:      strings.TrimSpace(c.Rule + " " + c.RulePayload),
			Chain:     strings.Join(c.Chains, " <- "),
			Outbound:  outboundOf(c.Chains),
			Upload:    c.Upload,
			Download:  c.Download,
			StartTime: c.Start,
		})
	}
	return out, nil
}

func outboundOf(chains []string) string {
	if len(chains) == 0 {
		return ""
	}
	return chains[len(chains)-1]
}

func (p *Poller) pollXray(ctx context.Context) Snapshot {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.metrics+"/debug/vars", nil)
	if err != nil {
		return Snapshot{}
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return Snapshot{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Snapshot{}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Snapshot{}
	}
	var root struct {
		Stats struct {
			Outbound map[string]json.RawMessage `json:"outbound"`
		} `json:"stats"`
	}
	if err := json.Unmarshal(data, &root); err != nil {
		return Snapshot{}
	}
	var up, down int64
	for key, raw := range root.Stats.Outbound {
		if !strings.HasPrefix(key, model.TagProxy) {
			continue
		}
		u, d := parseOutboundStat(raw)
		up += u
		down += d
	}
	return p.diff(up, down, 0)
}

func parseOutboundStat(raw json.RawMessage) (int64, int64) {
	// 兼容 {"uplink":1,"downlink":2} 与直接数字 1（key 形如 proxy>>>uplink）。
	trimmed := strings.TrimSpace(string(raw))
	if len(trimmed) == 0 {
		return 0, 0
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			trimmed = s
		}
	}
	if strings.HasPrefix(trimmed, "{") {
		var m struct {
			Uplink   int64 `json:"uplink"`
			Downlink int64 `json:"downlink"`
		}
		if err := json.Unmarshal([]byte(trimmed), &m); err == nil {
			return m.Uplink, m.Downlink
		}
		return 0, 0
	}
	var n int64
	if err := json.Unmarshal([]byte(trimmed), &n); err == nil {
		return n, 0
	}
	return 0, 0
}

func (p *Poller) pollSingBox(ctx context.Context) Snapshot {
	url := fmt.Sprintf("http://127.0.0.1:%d/connections", p.clashPort)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Snapshot{}
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return Snapshot{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Snapshot{}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Snapshot{}
	}
	var body struct {
		DownloadTotal int64 `json:"downloadTotal"`
		UploadTotal   int64 `json:"uploadTotal"`
		Connections   []any `json:"connections"`
		Memory        int64 `json:"memory"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return Snapshot{}
	}
	snap := p.diff(body.UploadTotal, body.DownloadTotal, len(body.Connections))
	snap.Memory = body.Memory
	return snap
}

func (p *Poller) diff(upTotal, downTotal int64, conns int) Snapshot {
	snap := Snapshot{
		UpTotal:   upTotal,
		DownTotal: downTotal,
		Conns:     conns,
		OK:        true,
	}
	if p.hasPrev {
		if upTotal >= p.prevUp {
			snap.Up = upTotal - p.prevUp
		}
		if downTotal >= p.prevDown {
			snap.Down = downTotal - p.prevDown
		}
	}
	p.prevUp = upTotal
	p.prevDown = downTotal
	p.hasPrev = true
	return snap
}
