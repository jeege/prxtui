// Package subscription 负责订阅下载、内容解析（分享链接 / Base64 / Clash YAML / SIP008）。
package subscription

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/proxy"
	"gopkg.in/yaml.v3"

	"prxtui/internal/link"
	"prxtui/internal/model"
)

// FetchOptions 订阅下载选项。
type FetchOptions struct {
	UserAgent string
	ProxyAddr string // 本地混合代理地址，例如 127.0.0.1:10808
	Timeout   time.Duration
}

// DefaultUserAgent 默认订阅请求 UA。
const DefaultUserAgent = "prxtui/1.0"

// Update 下载并解析订阅，返回全部节点（已过滤并设置 SubID）。
func Update(sub model.Subscription, opt FetchOptions) ([]model.Profile, error) {
	urls := []string{sub.URL}
	if strings.TrimSpace(sub.MoreURL) != "" {
		for _, u := range strings.FieldsFunc(sub.MoreURL, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' || r == ';' }) {
			if u = strings.TrimSpace(u); u != "" {
				urls = append(urls, u)
			}
		}
	}
	var contents []string
	for _, u := range urls {
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return nil, fmt.Errorf("订阅地址无效: %s", u)
		}
		content, err := fetch(u, opt)
		if err != nil {
			return nil, err
		}
		contents = append(contents, content)
	}
	return ParseAndFilter(strings.Join(contents, "\n"), sub)
}

// ParseAndFilter 解析订阅内容并按订阅 Filter 过滤。
func ParseAndFilter(content string, sub model.Subscription) ([]model.Profile, error) {
	parsed, err := ParseContent(content)
	if err != nil {
		return nil, err
	}
	var re *regexp.Regexp
	if f := strings.TrimSpace(sub.Filter); f != "" {
		re, err = regexp.Compile(f)
		if err != nil {
			return nil, fmt.Errorf("订阅过滤正则无效: %w", err)
		}
	}
	out := make([]model.Profile, 0, len(parsed))
	for _, p := range parsed {
		if re != nil && !re.MatchString(p.Remarks) {
			continue
		}
		p.SubID = sub.ID
		p.IsSub = true
		p.CoreType = ""
		if p.CreatedAt == 0 {
			p.CreatedAt = model.Now()
		}
		p.UpdatedAt = model.Now()
		out = append(out, p)
	}
	return out, nil
}

func fetch(urlStr string, opt FetchOptions) (string, error) {
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ua := strings.TrimSpace(opt.UserAgent)
	if ua == "" {
		ua = DefaultUserAgent
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
	}
	if addr := strings.TrimSpace(opt.ProxyAddr); addr != "" {
		dialer, err := proxy.SOCKS5("tcp", addr, nil, proxy.Direct)
		if err != nil {
			return "", fmt.Errorf("初始化代理拨号失败: %w", err)
		}
		if cd, ok := dialer.(proxy.ContextDialer); ok {
			transport.DialContext = func(ctx context.Context, network, a string) (net.Conn, error) {
				return cd.DialContext(ctx, network, a)
			}
		} else {
			transport.DialContext = func(ctx context.Context, network, a string) (net.Conn, error) {
				return dialer.Dial(network, a)
			}
		}
		transport.Proxy = nil
	}
	client := &http.Client{Timeout: timeout, Transport: transport}
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "*/*")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return "", fmt.Errorf("读取响应失败: %w", err)
	}
	return string(data), nil
}

// ParseContent 自动识别订阅内容格式。
func ParseContent(content string) ([]model.Profile, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(content, "\ufeff"))
	if trimmed == "" {
		return nil, errors.New("订阅内容为空")
	}
	// Clash YAML
	if strings.Contains(trimmed, "proxies:") && !strings.Contains(trimmed, "://") {
		if ps, err := parseClashYAML(trimmed); err == nil && len(ps) > 0 {
			return ps, nil
		}
	}
	if strings.Contains(trimmed, "proxies:") {
		if ps, err := parseClashYAML(trimmed); err == nil && len(ps) > 0 {
			return ps, nil
		}
	}
	// SIP008 (Shadowsocks online config JSON)
	if strings.HasPrefix(trimmed, "{") {
		if ps, err := parseSIP008(trimmed); err == nil && len(ps) > 0 {
			return ps, nil
		}
	}
	profiles, errs := link.ParseBatch(trimmed)
	if len(profiles) == 0 {
		if len(errs) > 0 {
			return nil, fmt.Errorf("未能解析出有效节点: %v", errs[0])
		}
		return nil, errors.New("未能解析出有效节点")
	}
	return profiles, nil
}

// ParseClashYAML 解析 Clash 配置中的 proxies 列表。
func parseClashYAML(content string) ([]model.Profile, error) {
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		return nil, err
	}
	rawList, ok := doc["proxies"].([]any)
	if !ok {
		return nil, errors.New("未找到 proxies 节点")
	}
	var out []model.Profile
	for _, item := range rawList {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if p, ok := clashProxyToProfile(m); ok {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("未解析出任何 Clash 节点")
	}
	return out, nil
}

func yStr(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case int:
		return fmt.Sprint(t)
	case int64:
		return fmt.Sprint(t)
	case uint64:
		return fmt.Sprint(t)
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprint(t)
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(t)
	}
}

func yInt(m map[string]any, key string, def int) int {
	s := yStr(m, key)
	if s == "" {
		return def
	}
	var n int
	if _, err := fmt.Sscanf(s, "%d", &n); err != nil {
		return def
	}
	return n
}

func yBool(m map[string]any, key string) bool {
	v, ok := m[key]
	if !ok {
		return false
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		l := strings.ToLower(t)
		return l == "true" || l == "1" || l == "yes"
	case int:
		return t != 0
	}
	return false
}

func yMap(m map[string]any, key string) map[string]any {
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return nil
}

func yList(m map[string]any, key string) []string {
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	switch t := v.(type) {
	case []any:
		out := make([]string, 0, len(t))
		for _, it := range t {
			out = append(out, fmt.Sprint(it))
		}
		return out
	case string:
		if t == "" {
			return nil
		}
		return []string{t}
	}
	return nil
}

// normalizeClashType 将 Clash 协议类型别名归一化为内部协议常量。
func normalizeClashType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "ss", "shadowsocks":
		return model.TypeShadowsocks
	case "socks5", "socks":
		return model.TypeSocks
	case "hy2", "hysteria2":
		return model.TypeHysteria2
	case "hysteria":
		return "hysteria"
	case "vless", "vmess", "trojan", "tuic", "wireguard", "http", "anytls", "naive":
		return strings.ToLower(strings.TrimSpace(t))
	default:
		return strings.ToLower(strings.TrimSpace(t))
	}
}

func clashProxyToProfile(m map[string]any) (model.Profile, bool) {
	typ := normalizeClashType(yStr(m, "type"))
	p := model.Profile{
		ConfigType: typ,
		Remarks:    yStr(m, "name"),
		Address:    yStr(m, "server"),
		Port:       yInt(m, "port", 0),
		Network:    model.NetRaw,
	}
	if p.Address == "" || p.Port <= 0 {
		return p, false
	}
	// 通用传输选项
	if n := strings.ToLower(yStr(m, "network")); n != "" {
		switch n {
		case "tcp", "raw":
			p.Network = model.NetRaw
		case "ws":
			p.Network = model.NetWS
		case "grpc":
			p.Network = model.NetGRPC
		case "httpupgrade":
			p.Network = model.NetHTTPUpgrade
		case "xhttp", "splithttp":
			p.Network = model.NetXHTTP
		case "h2", "http":
			p.Network = model.NetRaw
			p.Transport.RawHeaderType = "http"
		default:
			p.Network = model.NetRaw
		}
	}
	if ws := yMap(m, "ws-opts"); ws != nil {
		p.Network = model.NetWS
		p.Transport.Path = yStr(ws, "path")
		if headers := yMap(ws, "headers"); headers != nil {
			p.Transport.Host = yStr(headers, "Host")
			if p.Transport.Host == "" {
				p.Transport.Host = yStr(headers, "host")
			}
		}
	}
	if grpc := yMap(m, "grpc-opts"); grpc != nil {
		p.Network = model.NetGRPC
		p.Transport.GrpcServiceName = yStr(grpc, "grpc-service-name")
		p.Transport.GrpcMode = "gun"
	}
	if xh := yMap(m, "xhttp-opts"); xh != nil {
		p.Network = model.NetXHTTP
		p.Transport.Path = yStr(xh, "path")
		if headers := yMap(xh, "headers"); headers != nil {
			p.Transport.Host = yStr(headers, "Host")
		}
	}
	// TLS 选项
	reality := yMap(m, "reality-opts")
	if reality != nil {
		p.StreamSecurity = model.SecurityReality
		p.PublicKey = yStr(reality, "public-key")
		p.ShortID = yStr(reality, "short-id")
	} else if yBool(m, "tls") || typ == model.TypeTrojan || typ == model.TypeHysteria2 || typ == model.TypeTUIC || typ == model.TypeAnytls {
		p.StreamSecurity = model.SecurityTLS
	}
	if sni := yStr(m, "servername"); sni != "" {
		p.Sni = sni
	} else if sni := yStr(m, "sni"); sni != "" {
		p.Sni = sni
	} else if h := yStr(m, "host"); h != "" {
		p.Sni = h
	}
	if alpn := yList(m, "alpn"); len(alpn) > 0 {
		p.Alpn = strings.Join(alpn, ",")
	}
	if fp := yStr(m, "client-fingerprint"); fp != "" {
		p.Fingerprint = fp
	}
	if yBool(m, "skip-cert-verify") {
		p.AllowInsecure = true
	}
	if yBool(m, "udp-over-tcp") {
		p.Proto.Uot = true
	}

	switch typ {
	case model.TypeVMess:
		p.Password = yStr(m, "uuid")
		p.Proto.AlterID = yStr(m, "alterId")
		p.Proto.VmessSecurity = yStr(m, "cipher")
		if p.Proto.VmessSecurity == "" {
			p.Proto.VmessSecurity = "auto"
		}
	case model.TypeVLESS:
		p.Password = yStr(m, "uuid")
		p.Proto.Flow = yStr(m, "flow")
		p.Proto.VlessEncryption = "none"
	case model.TypeTrojan:
		p.Password = yStr(m, "password")
	case model.TypeShadowsocks:
		p.Proto.SsMethod = strings.ToLower(yStr(m, "cipher"))
		p.Password = yStr(m, "password")
		if plugin := yStr(m, "plugin"); plugin != "" {
			applyClashSSPlugin(&p, plugin, yMap(m, "plugin-opts"))
		}
	case model.TypeHysteria2:
		p.Password = yStr(m, "password")
		if obfs := yStr(m, "obfs"); obfs != "" {
			p.Proto.ObfsType = obfs
			p.Proto.SalamanderPass = yStr(m, "obfs-password")
		}
		p.Proto.UpMbps = yInt(m, "up", 0)
		p.Proto.DownMbps = yInt(m, "down", 0)
		if ports := yStr(m, "ports"); ports != "" {
			p.Proto.Ports = ports
		}
	case model.TypeTUIC:
		p.Username = yStr(m, "uuid")
		p.Password = yStr(m, "password")
		p.Proto.CongestionControl = yStr(m, "congestion-controller")
		if p.Proto.CongestionControl == "" {
			p.Proto.CongestionControl = yStr(m, "congestion_control")
		}
		p.Proto.UdpRelayMode = yStr(m, "udp-relay-mode")
	case model.TypeWireGuard:
		p.Password = yStr(m, "private-key")
		p.Proto.WgPublicKey = yStr(m, "public-key")
		p.Proto.WgPresharedKey = yStr(m, "preshared-key")
		p.Proto.WgInterfaceAddr = strings.Join(yList(m, "ip"), ",")
		p.Proto.WgMtu = yInt(m, "mtu", 0)
		p.Proto.WgDns = strings.Join(yList(m, "dns"), ",")
		if reserved := yList(m, "reserved"); len(reserved) > 0 {
			p.Proto.WgReserved = strings.Join(reserved, ",")
		}
		// Clash 的 wireguard peers 形式
		if peers, ok := m["peers"].([]any); ok && len(peers) > 0 {
			if peer, ok := peers[0].(map[string]any); ok {
				if p.Proto.WgPublicKey == "" {
					p.Proto.WgPublicKey = yStr(peer, "public-key")
				}
				if p.Port == 0 {
					p.Port = yInt(peer, "port", 51820)
				}
			}
		}
	case model.TypeSocks:
		p.Username = yStr(m, "username")
		p.Password = yStr(m, "password")
	case model.TypeHTTP:
		p.Username = yStr(m, "username")
		p.Password = yStr(m, "password")
	case model.TypeAnytls:
		p.Password = yStr(m, "password")
	case model.TypeNaive:
		p.Username = yStr(m, "username")
		p.Password = yStr(m, "password")
	default:
		return p, false
	}
	if err := p.Validate(); err != nil {
		return p, false
	}
	return p, true
}

func applyClashSSPlugin(p *model.Profile, plugin string, opts map[string]any) {
	switch strings.ToLower(plugin) {
	case "v2ray-plugin":
		if strings.EqualFold(yStr(opts, "mode"), "websocket") || yStr(opts, "mode") == "" {
			p.Network = model.NetWS
			if opts != nil {
				p.Transport.Host = yStr(opts, "host")
				p.Transport.Path = yStr(opts, "path")
				if yBool(opts, "tls") {
					p.StreamSecurity = model.SecurityTLS
				}
			}
		}
	}
}

type sip008 struct {
	Servers []struct {
		ID       string `json:"id"`
		Remarks  string `json:"remarks"`
		Server   string `json:"server"`
		Port     int    `json:"server_port"`
		Method   string `json:"method"`
		Password string `json:"password"`
		Plugin   string `json:"plugin"`
		Opts     string `json:"plugin_opts"`
	} `json:"servers"`
}

func parseSIP008(content string) ([]model.Profile, error) {
	var cfg sip008
	if err := json.Unmarshal([]byte(content), &cfg); err != nil {
		return nil, err
	}
	if len(cfg.Servers) == 0 {
		return nil, errors.New("SIP008 配置为空")
	}
	out := make([]model.Profile, 0, len(cfg.Servers))
	for _, s := range cfg.Servers {
		if s.Server == "" || s.Port <= 0 || s.Method == "" {
			continue
		}
		p := model.Profile{
			ConfigType: model.TypeShadowsocks,
			Remarks:    s.Remarks,
			Address:    s.Server,
			Port:       s.Port,
			Password:   s.Password,
			Network:    model.NetRaw,
			Proto:      model.ProtocolExtra{SsMethod: strings.ToLower(s.Method)},
		}
		if s.Plugin != "" {
			plugin := s.Plugin
			if s.Opts != "" {
				plugin += ";" + s.Opts
			}
			// 复用分享链接插件解析逻辑
			if tmp, err := link.ParseShareLink("ss://" + encodeSSUser(s.Method, s.Password) + "@" + net.JoinHostPort(s.Server, fmt.Sprint(s.Port)) + "/?plugin=" + quotePlugin(plugin)); err == nil {
				p = tmp
				p.Remarks = s.Remarks
			}
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("SIP008 中没有可用节点")
	}
	return out, nil
}

func encodeSSUser(method, password string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(method + ":" + password))
}

func quotePlugin(s string) string {
	r := strings.NewReplacer(";", "%3B", "=", "%3D", " ", "%20")
	return r.Replace(s)
}

// MergeInto 用新解析出的节点替换某订阅的旧节点，尽量保留旧节点 ID、延迟与测速结果。
func MergeInto(existing []model.Profile, subID string, parsed []model.Profile) []model.Profile {
	oldByKey := map[string]model.Profile{}
	for _, p := range existing {
		if p.SubID == subID && p.IsSub {
			oldByKey[ProfileKey(p)] = p
		}
	}
	kept := make([]model.Profile, 0, len(existing)+len(parsed))
	for _, p := range existing {
		if p.SubID == subID && p.IsSub {
			continue
		}
		kept = append(kept, p)
	}
	seen := map[string]bool{}
	for _, p := range parsed {
		key := ProfileKey(p)
		if seen[key] {
			continue
		}
		seen[key] = true
		if old, ok := oldByKey[key]; ok {
			p.ID = old.ID
			p.Delay = old.Delay
			p.Speed = old.Speed
			p.CreatedAt = old.CreatedAt
			if old.CoreType != "" {
				p.CoreType = old.CoreType
			}
		}
		if p.ID == "" {
			p.ID = model.NewID()
		}
		kept = append(kept, p)
	}
	return kept
}

// ProfileKey 用于判断两个节点是否等价（用于去重与保留 ID）。
func ProfileKey(p model.Profile) string {
	return p.ConfigKey()
}
