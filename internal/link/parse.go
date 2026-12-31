// Package link 实现各类代理分享链接与 Profile 之间的相互转换。
package link

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"prxtui/internal/model"
)

// ErrUnsupported 表示无法识别的链接格式。
var ErrUnsupported = errors.New("不支持的分享链接格式")

// ParseShareLink 解析单条分享链接。
func ParseShareLink(raw string) (model.Profile, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return model.Profile{}, errors.New("链接为空")
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "vmess://"):
		return parseVMess(s)
	case strings.HasPrefix(lower, "vless://"):
		return parseVLESS(s)
	case strings.HasPrefix(lower, "ss://"):
		return parseShadowsocks(s)
	case strings.HasPrefix(lower, "trojan://"):
		return parseTrojan(s)
	case strings.HasPrefix(lower, "hysteria2://"), strings.HasPrefix(lower, "hy2://"):
		return parseHysteria2(s)
	case strings.HasPrefix(lower, "tuic://"):
		return parseTUIC(s)
	case strings.HasPrefix(lower, "socks://"), strings.HasPrefix(lower, "socks5://"), strings.HasPrefix(lower, "socks4://"):
		return parseSocks(s)
	case strings.HasPrefix(lower, "wireguard://"):
		return parseWireGuard(s)
	case strings.HasPrefix(lower, "anytls://"):
		return parseAnytls(s)
	case strings.HasPrefix(lower, "naive://"), strings.HasPrefix(lower, "naive+https://"), strings.HasPrefix(lower, "naive+quic://"):
		return parseNaive(s)
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		return model.Profile{}, errors.New("HTTP(S) 链接请作为订阅地址添加，或使用手动添加创建 HTTP 节点")
	default:
		return model.Profile{}, ErrUnsupported
	}
}

// ParseBatch 解析批量文本：支持多行分享链接、整段 Base64 编码的链接列表。
func ParseBatch(text string) ([]model.Profile, []error) {
	content := strings.TrimSpace(text)
	if content == "" {
		return nil, nil
	}
	// 整段内容可能是 Base64。
	if decoded, ok := tryBase64String(content); ok && !strings.Contains(content, "://") {
		content = decoded
	}
	var profiles []model.Profile
	var errs []error
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p, err := ParseShareLink(line)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", truncate(line, 40), err))
			continue
		}
		key := p.Addr() + "|" + p.Password + "|" + p.ConfigType
		if seen[key] {
			continue
		}
		seen[key] = true
		profiles = append(profiles, p)
	}
	return profiles, errs
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// tryBase64String 尝试将字符串按常见 Base64 变体解码为 UTF-8 文本。
func tryBase64String(s string) (string, bool) {
	clean := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	b, err := decodeBase64(clean)
	if err != nil {
		return "", false
	}
	str := strings.TrimSpace(string(b))
	if str == "" || !isMostlyPrintable(str) {
		return "", false
	}
	return str, true
}

func isMostlyPrintable(s string) bool {
	total, printable := 0, 0
	for _, r := range s {
		total++
		if r == '\n' || r == '\r' || r == '\t' || (r >= 0x20 && r != 0xFFFD) {
			printable++
		}
	}
	return total > 0 && float64(printable)/float64(total) > 0.9
}

// decodeBase64 兼容标准/URL 安全、带/不带填充的 Base64。
func decodeBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, "=")
	var errs []error
	for _, enc := range []*base64.Encoding{
		base64.RawStdEncoding, base64.RawURLEncoding,
		base64.StdEncoding, base64.URLEncoding,
	} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		} else {
			errs = append(errs, err)
		}
	}
	// 常见兼容：把 URL 安全字符换回标准字符再试。
	rep := strings.NewReplacer("-", "+", "_", "/")
	if b, err := base64.RawStdEncoding.DecodeString(rep.Replace(s)); err == nil {
		return b, nil
	}
	return nil, fmt.Errorf("base64 解码失败: %w", errs[0])
}

func b64Std(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
func b64RawURL(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}

func parseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, err
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("缺少服务器地址")
	}
	return u, nil
}

func portOrDefault(u *url.URL, def int) int {
	if ps := u.Port(); ps != "" {
		if n, err := strconv.Atoi(ps); err == nil {
			return n
		}
	}
	return def
}

func queryBool(q url.Values, keys ...string) bool {
	for _, k := range keys {
		v := strings.ToLower(strings.TrimSpace(q.Get(k)))
		if v == "1" || v == "true" || v == "yes" {
			return true
		}
	}
	return false
}

// applyQuery 解析通用 URI 查询参数（对齐 v2rayN BaseFmt.ResolveUriQuery）。
func applyQuery(p *model.Profile, q url.Values) {
	if v := q.Get("security"); v != "" {
		p.StreamSecurity = strings.ToLower(v)
	}
	if v := q.Get("sni"); v != "" {
		p.Sni = v
	}
	if v := q.Get("alpn"); v != "" {
		p.Alpn = strings.Join(splitList(v), ",")
	}
	if v := q.Get("fp"); v != "" {
		p.Fingerprint = v
	}
	if v := q.Get("pbk"); v != "" {
		p.PublicKey = v
	}
	if v := q.Get("sid"); v != "" {
		p.ShortID = v
	}
	if v := q.Get("spx"); v != "" {
		p.SpiderX = v
	}
	if v := q.Get("pqv"); v != "" {
		p.Mldsa65Verify = v
	}
	if v := q.Get("ech"); v != "" {
		p.EchConfigList = v
	}
	if v := q.Get("vcn"); v != "" {
		p.VerifyPeerCert = v
	}
	if v := q.Get("pcs"); v != "" {
		p.CertSha = v
	}
	if queryBool(q, "insecure", "allowInsecure", "allow_insecure", "allowinsecure", "skip-cert-verify") {
		p.AllowInsecure = true
	}

	net := strings.ToLower(q.Get("type"))
	if net == "" {
		net = model.NetRaw
	}
	if net == "tcp" {
		net = model.NetRaw
	}
	headerType := q.Get("headerType")
	switch net {
	case model.NetRaw:
		p.Network = model.NetRaw
		p.Transport.RawHeaderType = headerType
		p.Transport.Host = q.Get("host")
		p.Transport.Path = q.Get("path")
	case "http", "h2":
		// 部分链接把 h2/http 伪装写成 type=http，这里按 tcp+http header 处理。
		p.Network = model.NetRaw
		p.Transport.RawHeaderType = "http"
		p.Transport.Host = q.Get("host")
		p.Transport.Path = q.Get("path")
	case model.NetKCP:
		p.Network = model.NetKCP
		p.Transport.KcpHeaderType = headerType
		p.Transport.KcpSeed = q.Get("seed")
		if n, err := strconv.Atoi(q.Get("mtu")); err == nil {
			p.Transport.KcpMtu = n
		}
	case model.NetWS:
		p.Network = model.NetWS
		p.Transport.Host = q.Get("host")
		p.Transport.Path = defaultStr(q.Get("path"), "/")
	case model.NetHTTPUpgrade:
		p.Network = model.NetHTTPUpgrade
		p.Transport.Host = q.Get("host")
		p.Transport.Path = defaultStr(q.Get("path"), "/")
	case model.NetXHTTP:
		p.Network = model.NetXHTTP
		p.Transport.Host = q.Get("host")
		p.Transport.Path = defaultStr(q.Get("path"), "/")
		p.Transport.XhttpMode = q.Get("mode")
		p.Transport.XhttpExtra = q.Get("extra")
	case model.NetGRPC:
		p.Network = model.NetGRPC
		p.Transport.GrpcAuthority = firstNonEmpty(q.Get("authority"), q.Get("host"))
		p.Transport.GrpcServiceName = firstNonEmpty(q.Get("serviceName"), q.Get("path"))
		p.Transport.GrpcMode = defaultStr(q.Get("mode"), "gun")
	default:
		p.Network = model.NetRaw
		p.Transport.RawHeaderType = headerType
		p.Transport.Host = q.Get("host")
		p.Transport.Path = q.Get("path")
	}
}

func defaultStr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// splitList 拆分逗号/分号/空白分隔的列表。
func splitList(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func parseVLESS(raw string) (model.Profile, error) {
	u, err := parseURL(raw)
	if err != nil {
		return model.Profile{}, err
	}
	p := model.Profile{
		ConfigType: model.TypeVLESS,
		Remarks:    u.Fragment,
		Address:    u.Hostname(),
		Port:       portOrDefault(u, 443),
		Network:    model.NetRaw,
	}
	p.Password, _ = url.PathUnescape(u.User.Username())
	if pw, ok := u.User.Password(); ok && p.Password == "" {
		p.Password = pw
	}
	q := u.Query()
	p.Proto.VlessEncryption = defaultStr(q.Get("encryption"), "none")
	p.Proto.Flow = q.Get("flow")
	applyQuery(&p, q)
	if p.Sni == "" && p.Transport.Host != "" {
		// 允许后续在生成阶段从 host 推断，这里保持原始值。
	}
	return p, p.Validate()
}

func parseTrojan(raw string) (model.Profile, error) {
	u, err := parseURL(raw)
	if err != nil {
		return model.Profile{}, err
	}
	p := model.Profile{
		ConfigType:     model.TypeTrojan,
		Remarks:        u.Fragment,
		Address:        u.Hostname(),
		Port:           portOrDefault(u, 443),
		Network:        model.NetRaw,
		StreamSecurity: model.SecurityTLS,
	}
	p.Password, _ = url.PathUnescape(u.User.Username())
	q := u.Query()
	if q.Get("security") == "" {
		// trojan 默认使用 TLS
		q.Set("security", model.SecurityTLS)
	}
	applyQuery(&p, q)
	return p, p.Validate()
}

func parseHysteria2(raw string) (model.Profile, error) {
	// 兼容 hy2:// 前缀
	if strings.HasPrefix(strings.ToLower(raw), "hy2://") {
		raw = "hysteria2://" + raw[len("hy2://"):]
	}
	u, err := parseURL(raw)
	if err != nil {
		return model.Profile{}, err
	}
	p := model.Profile{
		ConfigType:     model.TypeHysteria2,
		Remarks:        u.Fragment,
		Address:        u.Hostname(),
		Port:           portOrDefault(u, 443),
		Network:        model.NetRaw,
		StreamSecurity: model.SecurityTLS,
	}
	p.Password, _ = url.PathUnescape(u.User.Username())
	if pw, ok := u.User.Password(); ok && p.Password == "" {
		p.Password = pw
	}
	q := u.Query()
	if v := q.Get("sni"); v != "" {
		p.Sni = v
	}
	if v := q.Get("alpn"); v != "" {
		p.Alpn = strings.Join(splitList(v), ",")
	}
	if v := q.Get("fp"); v != "" {
		p.Fingerprint = v
	}
	if v := q.Get("pinSHA256"); v != "" {
		p.CertSha = v
	}
	if v := q.Get("ech"); v != "" {
		p.EchConfigList = v
	}
	if queryBool(q, "insecure") {
		p.AllowInsecure = true
	}
	if obfs := strings.ToLower(q.Get("obfs")); obfs != "" && obfs != "none" {
		p.Proto.ObfsType = obfs
		p.Proto.SalamanderPass = q.Get("obfs-password")
	}
	if v := q.Get("mport"); v != "" {
		p.Proto.Ports = strings.ReplaceAll(v, ":", "-")
	} else if v := q.Get("ports"); v != "" {
		p.Proto.Ports = v
	}
	if v := q.Get("upmbps"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			p.Proto.UpMbps = n
		}
	}
	if v := q.Get("downmbps"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			p.Proto.DownMbps = n
		}
	}
	return p, p.Validate()
}

func parseTUIC(raw string) (model.Profile, error) {
	u, err := parseURL(raw)
	if err != nil {
		return model.Profile{}, err
	}
	p := model.Profile{
		ConfigType:     model.TypeTUIC,
		Remarks:        u.Fragment,
		Address:        u.Hostname(),
		Port:           portOrDefault(u, 443),
		Network:        model.NetRaw,
		StreamSecurity: model.SecurityTLS,
	}
	if ui := u.User.Username(); ui != "" {
		p.Username, _ = url.PathUnescape(ui)
	}
	if pw, ok := u.User.Password(); ok {
		p.Password, _ = url.PathUnescape(pw)
	}
	// tuic 也支持 uuid 作为 username、密码作为 password
	q := u.Query()
	p.Proto.CongestionControl = q.Get("congestion_control")
	p.Proto.UdpRelayMode = q.Get("udp_relay_mode")
	if v := q.Get("alpn"); v != "" {
		p.Alpn = strings.Join(splitList(v), ",")
	}
	if v := q.Get("sni"); v != "" {
		p.Sni = v
	}
	if v := q.Get("congestion_type"); v != "" && p.Proto.CongestionControl == "" {
		p.Proto.CongestionControl = v
	}
	if queryBool(q, "allow_insecure", "insecure", "allowInsecure") {
		p.AllowInsecure = true
	}
	if p.Password == "" && p.Username != "" {
		// 少数链接格式为 tuic://uuid@host:port?password=...
		p.Password = q.Get("password")
	}
	return p, p.Validate()
}

func parseSocks(raw string) (model.Profile, error) {
	lower := strings.ToLower(raw)
	p := model.Profile{ConfigType: model.TypeSocks, Network: model.NetRaw}
	// 先尝试标准 URL 解析（带端口）。
	if u, err := url.Parse(raw); err == nil && u.Hostname() != "" && u.Port() != "" {
		p.Remarks = u.Fragment
		p.Address = u.Hostname()
		p.Port = portOrDefault(u, 1080)
		ui := u.User.Username()
		if ui != "" {
			decoded := ui
			if !strings.Contains(ui, ":") {
				if b, err := decodeBase64(ui); err == nil && strings.Contains(string(b), ":") {
					decoded = string(b)
				}
			}
			if parts := strings.SplitN(decoded, ":", 2); len(parts) == 2 {
				p.Username, p.Password = parts[0], parts[1]
			} else {
				p.Username = decoded
			}
			if pw, ok := u.User.Password(); ok {
				p.Password = pw
			}
		}
		return p, p.Validate()
	}
	// 旧式 socks://base64(user:pass@host:port)
	body := raw
	if idx := strings.Index(lower, "://"); idx >= 0 {
		body = raw[idx+3:]
	}
	if idx := strings.Index(body, "#"); idx >= 0 {
		p.Remarks, _ = url.QueryUnescape(body[idx+1:])
		body = body[:idx]
	}
	if b, err := decodeBase64(body); err == nil {
		body = string(b)
	}
	at := strings.LastIndex(body, "@")
	if at < 0 {
		// 无认证信息 host:port
		host, port, err := splitHostPort(body, 1080)
		if err != nil {
			return model.Profile{}, err
		}
		p.Address, p.Port = host, port
		return p, p.Validate()
	}
	userInfo, server := body[:at], body[at+1:]
	host, port, err := splitHostPort(server, 1080)
	if err != nil {
		return model.Profile{}, err
	}
	p.Address, p.Port = host, port
	if parts := strings.SplitN(userInfo, ":", 2); len(parts) == 2 {
		p.Username, p.Password = parts[0], parts[1]
	} else {
		p.Username = userInfo
	}
	return p, p.Validate()
}

func parseWireGuard(raw string) (model.Profile, error) {
	u, err := parseURL(raw)
	if err != nil {
		return model.Profile{}, err
	}
	p := model.Profile{
		ConfigType: model.TypeWireGuard,
		Remarks:    u.Fragment,
		Address:    u.Hostname(),
		Port:       portOrDefault(u, 51820),
		Network:    model.NetRaw,
	}
	p.Password, _ = url.PathUnescape(u.User.Username())
	q := u.Query()
	p.Proto.WgPublicKey = q.Get("publickey")
	p.Proto.WgPresharedKey = q.Get("presharedkey")
	p.Proto.WgReserved = q.Get("reserved")
	p.Proto.WgInterfaceAddr = q.Get("address")
	p.Proto.WgDns = q.Get("dns")
	if n, err := strconv.Atoi(q.Get("mtu")); err == nil {
		p.Proto.WgMtu = n
	}
	return p, p.Validate()
}

func parseAnytls(raw string) (model.Profile, error) {
	u, err := parseURL(raw)
	if err != nil {
		return model.Profile{}, err
	}
	p := model.Profile{
		ConfigType:     model.TypeAnytls,
		Remarks:        u.Fragment,
		Address:        u.Hostname(),
		Port:           portOrDefault(u, 443),
		Network:        model.NetRaw,
		StreamSecurity: model.SecurityTLS,
	}
	p.Password, _ = url.PathUnescape(u.User.Username())
	if pw, ok := u.User.Password(); ok && p.Password == "" {
		p.Password = pw
	}
	q := u.Query()
	applyQuery(&p, q)
	if q.Get("security") == "" {
		p.StreamSecurity = model.SecurityTLS
	}
	return p, p.Validate()
}

func parseNaive(raw string) (model.Profile, error) {
	lower := strings.ToLower(raw)
	isQuic := strings.Contains(lower, "quic://")
	u, err := parseURL(raw)
	if err != nil {
		return model.Profile{}, err
	}
	p := model.Profile{
		ConfigType:     model.TypeNaive,
		Remarks:        u.Fragment,
		Address:        u.Hostname(),
		Port:           portOrDefault(u, 443),
		Network:        model.NetRaw,
		StreamSecurity: model.SecurityTLS,
	}
	if ui := u.User.Username(); ui != "" {
		p.Username, _ = url.PathUnescape(ui)
	}
	if pw, ok := u.User.Password(); ok {
		p.Password, _ = url.PathUnescape(pw)
	}
	if p.Password == "" && p.Username != "" {
		p.Password = p.Username
		p.Username = ""
	}
	p.Proto.NaiveQuic = isQuic
	q := u.Query()
	applyQuery(&p, q)
	// naive 的 TLS 不受 security 参数控制
	p.StreamSecurity = model.SecurityTLS
	return p, p.Validate()
}

// vmessQRCode 对应 v2rayN 的 VmessQRCode。
type vmessQRCode struct {
	V        string `json:"v"`
	PS       string `json:"ps"`
	Add      string `json:"add"`
	Port     any    `json:"port"`
	ID       string `json:"id"`
	Aid      any    `json:"aid"`
	Scy      string `json:"scy"`
	Net      string `json:"net"`
	Type     string `json:"type"`
	Host     string `json:"host"`
	Path     string `json:"path"`
	TLS      string `json:"tls"`
	SNI      string `json:"sni"`
	Alpn     string `json:"alpn"`
	Fp       string `json:"fp"`
	Insecure any    `json:"insecure"`
	Vcn      string `json:"vcn"`
	Pcs      string `json:"pcs"`
	Pqv      string `json:"pqv"`
	Ech      string `json:"ech"`
}

func anyToString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	case json.Number:
		return t.String()
	default:
		return fmt.Sprint(t)
	}
}

func parseVMess(raw string) (model.Profile, error) {
	body := raw[len("vmess://"):]
	body = strings.TrimSpace(body)
	if strings.Contains(body, "@") {
		// 标准 VMess URI 形式。
		u, err := parseURL(raw)
		if err != nil {
			return model.Profile{}, err
		}
		p := model.Profile{
			ConfigType: model.TypeVMess,
			Remarks:    u.Fragment,
			Address:    u.Hostname(),
			Port:       portOrDefault(u, 443),
			Network:    model.NetRaw,
			Proto:      model.ProtocolExtra{VmessSecurity: "auto"},
		}
		p.Password, _ = url.PathUnescape(u.User.Username())
		q := u.Query()
		if enc := q.Get("encryption"); enc != "" {
			p.Proto.VmessSecurity = enc
		}
		applyQuery(&p, q)
		return p, p.Validate()
	}
	// Base64 JSON 形式。
	if idx := strings.Index(body, "#"); idx >= 0 {
		body = body[:idx]
	}
	decoded, err := decodeBase64(body)
	if err != nil {
		return model.Profile{}, fmt.Errorf("vmess 链接解码失败: %w", err)
	}
	var v v2JSON
	if err := json.Unmarshal(decoded, &v); err != nil {
		return model.Profile{}, fmt.Errorf("vmess JSON 解析失败: %w", err)
	}
	p := model.Profile{
		ConfigType: model.TypeVMess,
		Remarks:    v.PS,
		Address:    strings.TrimSpace(v.Add),
		Password:   v.ID,
		Network:    model.NetRaw,
		Proto: model.ProtocolExtra{
			AlterID:       defaultStr(anyToString(v.Aid), "0"),
			VmessSecurity: defaultStr(v.Scy, "auto"),
		},
	}
	port, _ := strconv.Atoi(anyToString(v.Port))
	p.Port = port

	net := strings.ToLower(v.Net)
	switch net {
	case "", "tcp", "raw":
		p.Network = model.NetRaw
		p.Transport.RawHeaderType = v.Type
		p.Transport.Host = v.Host
		p.Transport.Path = v.Path
	case "ws":
		p.Network = model.NetWS
		p.Transport.Host = v.Host
		p.Transport.Path = defaultStr(v.Path, "/")
	case "httpupgrade":
		p.Network = model.NetHTTPUpgrade
		p.Transport.Host = v.Host
		p.Transport.Path = defaultStr(v.Path, "/")
	case "xhttp", "splithttp":
		p.Network = model.NetXHTTP
		p.Transport.Host = v.Host
		p.Transport.Path = defaultStr(v.Path, "/")
		p.Transport.XhttpMode = v.Type
		p.Transport.XhttpExtra = v.Extra
	case "grpc":
		p.Network = model.NetGRPC
		p.Transport.GrpcAuthority = v.Host
		p.Transport.GrpcServiceName = v.Path
		p.Transport.GrpcMode = defaultStr(v.Type, "gun")
	case "kcp":
		p.Network = model.NetKCP
		p.Transport.KcpHeaderType = v.Type
		p.Transport.KcpSeed = v.Path
	default:
		p.Network = model.NetRaw
		p.Transport.RawHeaderType = v.Type
		p.Transport.Host = v.Host
		p.Transport.Path = v.Path
	}
	if v.TLS != "" {
		p.StreamSecurity = strings.ToLower(v.TLS)
	}
	p.Sni = v.SNI
	p.Alpn = strings.Join(splitList(v.Alpn), ",")
	p.Fingerprint = v.Fp
	p.VerifyPeerCert = v.Vcn
	p.CertSha = v.Pcs
	p.Mldsa65Verify = v.Pqv
	p.EchConfigList = v.Ech
	ins := strings.ToLower(anyToString(v.Insecure))
	if ins == "1" || ins == "true" {
		p.AllowInsecure = true
	}
	return p, p.Validate()
}

// v2JSON 为 VMess JSON 的内部解析结构（支持额外未知字段）。
type v2JSON struct {
	V        string `json:"v"`
	PS       string `json:"ps"`
	Add      string `json:"add"`
	Port     any    `json:"port"`
	ID       string `json:"id"`
	Aid      any    `json:"aid"`
	Scy      string `json:"scy"`
	Net      string `json:"net"`
	Type     string `json:"type"`
	Host     string `json:"host"`
	Path     string `json:"path"`
	TLS      string `json:"tls"`
	SNI      string `json:"sni"`
	Alpn     string `json:"alpn"`
	Fp       string `json:"fp"`
	Insecure any    `json:"insecure"`
	Vcn      string `json:"vcn"`
	Pcs      string `json:"pcs"`
	Pqv      string `json:"pqv"`
	Ech      string `json:"ech"`
	Extra    string `json:"extra"`
}

func parseShadowsocks(raw string) (model.Profile, error) {
	body := raw[len("ss://"):]
	remark := ""
	if idx := strings.Index(body, "#"); idx >= 0 {
		remark, _ = url.QueryUnescape(body[idx+1:])
		body = body[:idx]
	}
	// 分离 query（plugin 等）
	queryStr := ""
	if idx := strings.Index(body, "?"); idx >= 0 {
		queryStr = body[idx+1:]
		body = body[:idx]
	}
	body = strings.TrimSuffix(body, "/")

	var method, password, host string
	var port int
	if at := strings.LastIndex(body, "@"); at >= 0 {
		userInfo := body[:at]
		server := body[at+1:]
		if decoded, err := decodeBase64(userInfo); err == nil && strings.Contains(string(decoded), ":") {
			userInfo = string(decoded)
		} else if unescaped, err := url.QueryUnescape(userInfo); err == nil {
			userInfo = unescaped
		}
		parts := strings.SplitN(userInfo, ":", 2)
		if len(parts) != 2 {
			return model.Profile{}, errors.New("ss 链接缺少加密方式或密码")
		}
		method, password = parts[0], parts[1]
		h, pt, err := splitHostPort(server, 0)
		if err != nil {
			return model.Profile{}, err
		}
		host, port = h, pt
	} else {
		// 旧式整体 Base64：method:password@host:port
		decoded, err := decodeBase64(body)
		if err != nil {
			return model.Profile{}, fmt.Errorf("ss 链接解码失败: %w", err)
		}
		text := string(decoded)
		at := strings.LastIndex(text, "@")
		if at < 0 {
			return model.Profile{}, errors.New("ss 链接格式不正确")
		}
		userInfo, server := text[:at], text[at+1:]
		parts := strings.SplitN(userInfo, ":", 2)
		if len(parts) != 2 {
			return model.Profile{}, errors.New("ss 链接缺少加密方式或密码")
		}
		method, password = parts[0], parts[1]
		h, pt, err := splitHostPort(server, 0)
		if err != nil {
			return model.Profile{}, err
		}
		host, port = h, pt
	}

	p := model.Profile{
		ConfigType: model.TypeShadowsocks,
		Remarks:    remark,
		Address:    host,
		Port:       port,
		Password:   password,
		Network:    model.NetRaw,
		Proto:      model.ProtocolExtra{SsMethod: strings.ToLower(method)},
	}
	if queryStr != "" {
		q, _ := url.ParseQuery(queryStr)
		if plugin := q.Get("plugin"); plugin != "" {
			applySSPlugin(&p, plugin)
		}
	}
	return p, p.Validate()
}

// applySSPlugin 解析 SIP003 插件（支持 v2ray-plugin websocket 与 obfs 忽略处理）。
func applySSPlugin(p *model.Profile, plugin string) {
	parts := strings.Split(plugin, ";")
	if len(parts) == 0 {
		return
	}
	name := strings.ToLower(parts[0])
	opts := map[string]string{}
	for _, kv := range parts[1:] {
		if k, v, ok := strings.Cut(kv, "="); ok {
			opts[strings.ToLower(k)] = v
		} else if kv != "" {
			opts[strings.ToLower(kv)] = "true"
		}
	}
	switch {
	case strings.Contains(name, "v2ray-plugin"):
		if strings.EqualFold(opts["mode"], "websocket") || opts["mode"] == "" {
			p.Network = model.NetWS
			p.Transport.Path = defaultStr(opts["path"], "/")
			p.Transport.Host = opts["host"]
			if _, ok := opts["tls"]; ok || strings.EqualFold(opts["tls"], "true") {
				p.StreamSecurity = model.SecurityTLS
				if p.Sni == "" {
					p.Sni = opts["host"]
				}
			}
		}
	case strings.Contains(name, "obfs"):
		// 简单 obfs 暂不做传输映射，仅保留备注提示。
	}
}

// splitHostPort 解析 host:port，支持 IPv6 字面量。
func splitHostPort(s string, defPort int) (string, int, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "/")
	if s == "" {
		return "", 0, errors.New("缺少地址")
	}
	if strings.HasPrefix(s, "[") {
		if h, pstr, err := netSplitHostPort(s); err == nil {
			pt, err := strconv.Atoi(pstr)
			if err != nil {
				return "", 0, fmt.Errorf("端口无效: %s", pstr)
			}
			return h, pt, nil
		}
	}
	idx := strings.LastIndex(s, ":")
	if idx < 0 {
		if defPort > 0 {
			return s, defPort, nil
		}
		return "", 0, errors.New("缺少端口")
	}
	host := strings.Trim(s[:idx], "[]")
	pt, err := strconv.Atoi(s[idx+1:])
	if err != nil {
		return "", 0, fmt.Errorf("端口无效: %s", s[idx+1:])
	}
	return host, pt, nil
}

func netSplitHostPort(s string) (string, string, error) {
	// 延迟使用标准库 net 包，避免循环依赖。
	u, err := url.Parse("x://" + s)
	if err != nil {
		return "", "", err
	}
	return u.Hostname(), u.Port(), nil
}
