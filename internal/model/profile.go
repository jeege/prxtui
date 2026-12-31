// Package model 定义 prxtui 的核心数据结构。
package model

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 协议类型（与 v2rayN 的 EConfigType 对齐）。
const (
	TypeVMess       = "vmess"
	TypeVLESS       = "vless"
	TypeShadowsocks = "shadowsocks"
	TypeSocks       = "socks"
	TypeHTTP        = "http"
	TypeTrojan      = "trojan"
	TypeHysteria2   = "hysteria2"
	TypeTUIC        = "tuic"
	TypeWireGuard   = "wireguard"
	TypeAnytls      = "anytls"
	TypeNaive       = "naive"
)

// 核心类型。
const (
	CoreXray    = "xray"
	CoreSingBox = "sing-box"
	CoreAuto    = "auto"
)

// 传输层。
const (
	NetRaw         = "raw"
	NetWS          = "ws"
	NetGRPC        = "grpc"
	NetHTTPUpgrade = "httpupgrade"
	NetXHTTP       = "xhttp"
	NetKCP         = "kcp"
)

// 传输安全。
const (
	SecurityNone    = ""
	SecurityTLS     = "tls"
	SecurityReality = "reality"
)

// 规则模式。
const (
	RuleModeRule   = "rule"
	RuleModeGlobal = "global"
	RuleModeDirect = "direct"
)

// 系统代理模式。
const (
	SysProxyClear     = "clear"
	SysProxySet       = "set"
	SysProxyUnchanged = "unchanged"
)

// 出站标签。
const (
	TagProxy  = "proxy"
	TagDirect = "direct"
	TagBlock  = "block"
	TagDNSOut = "dns-out"
)

// DelayFailed 表示节点延迟测试失败。
const DelayFailed = -1

// ProtocolExtra 存放各协议特有参数。
type ProtocolExtra struct {
	AlterID           string `json:"alterId,omitempty"`
	VmessSecurity     string `json:"vmessSecurity,omitempty"`
	Flow              string `json:"flow,omitempty"`
	VlessEncryption   string `json:"vlessEncryption,omitempty"`
	SsMethod          string `json:"ssMethod,omitempty"`
	HttpHeaders       string `json:"httpHeaders,omitempty"`
	SalamanderPass    string `json:"salamanderPass,omitempty"`
	ObfsType          string `json:"obfsType,omitempty"`
	Ports             string `json:"ports,omitempty"`
	HopInterval       string `json:"hopInterval,omitempty"`
	UpMbps            int    `json:"upMbps,omitempty"`
	DownMbps          int    `json:"downMbps,omitempty"`
	CongestionControl string `json:"congestionControl,omitempty"`
	UdpRelayMode      string `json:"udpRelayMode,omitempty"`
	WgPublicKey       string `json:"wgPublicKey,omitempty"`
	WgPresharedKey    string `json:"wgPresharedKey,omitempty"`
	WgInterfaceAddr   string `json:"wgInterfaceAddress,omitempty"`
	WgReserved        string `json:"wgReserved,omitempty"`
	WgDns             string `json:"wgDns,omitempty"`
	WgMtu             int    `json:"wgMtu,omitempty"`
	NaiveQuic         bool   `json:"naiveQuic,omitempty"`
	Uot               bool   `json:"uot,omitempty"`
}

// TransportExtra 存放传输层特有参数。
type TransportExtra struct {
	Host            string `json:"host,omitempty"`
	Path            string `json:"path,omitempty"`
	RawHeaderType   string `json:"rawHeaderType,omitempty"`
	KcpSeed         string `json:"kcpSeed,omitempty"`
	KcpHeaderType   string `json:"kcpHeaderType,omitempty"`
	KcpMtu          int    `json:"kcpMtu,omitempty"`
	GrpcServiceName string `json:"grpcServiceName,omitempty"`
	GrpcAuthority   string `json:"grpcAuthority,omitempty"`
	GrpcMode        string `json:"grpcMode,omitempty"`
	XhttpMode       string `json:"xhttpMode,omitempty"`
	XhttpExtra      string `json:"xhttpExtra,omitempty"`
}

// Profile 表示一个代理节点。
type Profile struct {
	ID             string         `json:"id"`
	ConfigType     string         `json:"configType"`
	CoreType       string         `json:"coreType,omitempty"`
	SubID          string         `json:"subId,omitempty"`
	IsSub          bool           `json:"isSub,omitempty"`
	Remarks        string         `json:"remarks"`
	Address        string         `json:"address"`
	Port           int            `json:"port"`
	Username       string         `json:"username,omitempty"`
	Password       string         `json:"password,omitempty"`
	Network        string         `json:"network,omitempty"`
	StreamSecurity string         `json:"streamSecurity,omitempty"`
	Sni            string         `json:"sni,omitempty"`
	Alpn           string         `json:"alpn,omitempty"`
	Fingerprint    string         `json:"fingerprint,omitempty"`
	AllowInsecure  bool           `json:"allowInsecure,omitempty"`
	PublicKey      string         `json:"publicKey,omitempty"`
	ShortID        string         `json:"shortId,omitempty"`
	SpiderX        string         `json:"spiderX,omitempty"`
	Mldsa65Verify  string         `json:"mldsa65Verify,omitempty"`
	EchConfigList  string         `json:"echConfigList,omitempty"`
	VerifyPeerCert string         `json:"verifyPeerCertByName,omitempty"`
	CertSha        string         `json:"certSha,omitempty"`
	Proto          ProtocolExtra  `json:"protoExtra"`
	Transport      TransportExtra `json:"transportExtra"`
	Delay          int            `json:"delay,omitempty"`
	Speed          float64        `json:"speed,omitempty"`
	CreatedAt      int64          `json:"createdAt,omitempty"`
	UpdatedAt      int64          `json:"updatedAt,omitempty"`
}

// NewID 生成一个随机的 16 位十六进制 ID。
func NewID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b)
}

// Now 返回当前 Unix 时间戳。
func Now() int64 { return time.Now().Unix() }

// NetworkName 返回规范化后的传输层名称。
func (p *Profile) NetworkName() string {
	n := strings.ToLower(strings.TrimSpace(p.Network))
	if n == "" || n == "tcp" {
		return NetRaw
	}
	return n
}

// SecurityName 返回规范化后的传输安全类型。
func (p *Profile) SecurityName() string {
	s := strings.ToLower(strings.TrimSpace(p.StreamSecurity))
	if s == "none" {
		return ""
	}
	return s
}

// TypeName 返回用于展示的协议名称。
func TypeName(t string) string {
	switch t {
	case TypeVMess:
		return "VMess"
	case TypeVLESS:
		return "VLESS"
	case TypeShadowsocks:
		return "SS"
	case TypeSocks:
		return "SOCKS"
	case TypeHTTP:
		return "HTTP"
	case TypeTrojan:
		return "Trojan"
	case TypeHysteria2:
		return "Hysteria2"
	case TypeTUIC:
		return "TUIC"
	case TypeWireGuard:
		return "WireGuard"
	case TypeAnytls:
		return "AnyTLS"
	case TypeNaive:
		return "Naive"
	default:
		return t
	}
}

// DisplayType 返回列表展示用的协议标签。
func (p *Profile) DisplayType() string {
	return TypeName(p.ConfigType)
}

// Addr 返回 address:port。
func (p *Profile) Addr() string {
	return fmt.Sprintf("%s:%d", p.Address, p.Port)
}

// TransportDisplay 返回传输层与安全类型的简要展示。
func (p *Profile) TransportDisplay() string {
	parts := []string{}
	n := p.NetworkName()
	if n != NetRaw {
		parts = append(parts, n)
	}
	if sec := p.SecurityName(); sec != "" {
		parts = append(parts, sec)
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, "/")
}

// DelayDisplay 返回延迟展示文本。
func (p *Profile) DelayDisplay() string {
	switch {
	case p.Delay == DelayFailed:
		return "失败"
	case p.Delay > 0:
		return fmt.Sprintf("%dms", p.Delay)
	default:
		return "-"
	}
}

// SpeedDisplay 返回测速展示文本（MB/s）。
func (p *Profile) SpeedDisplay() string {
	if p.Speed <= 0 {
		return "-"
	}
	return fmt.Sprintf("%.2fMB/s", p.Speed)
}

// RequiresSingBox 判断该协议是否必须使用 sing-box 核心。
func RequiresSingBox(configType string) bool {
	switch configType {
	case TypeTUIC, TypeAnytls, TypeNaive:
		return true
	}
	return false
}

// SupportsXray 判断 Xray 是否支持该协议。
func SupportsXray(configType string) bool {
	switch configType {
	case TypeVMess, TypeVLESS, TypeShadowsocks, TypeSocks, TypeHTTP, TypeTrojan, TypeHysteria2, TypeWireGuard:
		return true
	}
	return false
}

// SupportsSingBox 判断 sing-box 是否支持该协议。
func SupportsSingBox(configType string) bool {
	switch configType {
	case TypeVMess, TypeVLESS, TypeShadowsocks, TypeSocks, TypeHTTP, TypeTrojan, TypeHysteria2, TypeTUIC, TypeWireGuard, TypeAnytls, TypeNaive:
		return true
	}
	return false
}

// Validate 校验节点基本字段是否合法。
func (p *Profile) Validate() error {
	if strings.TrimSpace(p.Address) == "" {
		return fmt.Errorf("服务器地址不能为空")
	}
	if p.Port <= 0 || p.Port > 65535 {
		return fmt.Errorf("端口必须在 1-65535 之间")
	}
	switch p.ConfigType {
	case TypeVLESS, TypeVMess, TypeTrojan:
		if strings.TrimSpace(p.Password) == "" {
			return fmt.Errorf("%s 缺少用户凭据", TypeName(p.ConfigType))
		}
	case TypeShadowsocks:
		if strings.TrimSpace(p.Password) == "" || strings.TrimSpace(p.Proto.SsMethod) == "" {
			return fmt.Errorf("Shadowsocks 缺少加密方式或密码")
		}
	case TypeHysteria2, TypeTUIC:
		if strings.TrimSpace(p.Password) == "" {
			return fmt.Errorf("%s 缺少认证密码", TypeName(p.ConfigType))
		}
	}
	if t := p.ConfigType; !SupportsXray(t) && !SupportsSingBox(t) {
		return fmt.Errorf("不支持的协议类型: %s", t)
	}
	if p.SecurityName() == SecurityReality && p.ConfigType != TypeAnytls && strings.TrimSpace(p.PublicKey) == "" {
		return fmt.Errorf("Reality 缺少公钥 (pbk)")
	}
	return nil
}

// Clone 返回节点副本。
func (p Profile) Clone() Profile {
	return p
}

// ConfigKey 返回节点配置指纹（忽略 ID、备注、订阅来源与测速结果等非配置字段），用于去重。
func (p *Profile) ConfigKey() string {
	c := *p
	c.ID = ""
	c.CoreType = ""
	c.SubID = ""
	c.IsSub = false
	c.Remarks = ""
	c.Delay = 0
	c.Speed = 0
	c.CreatedAt = 0
	c.UpdatedAt = 0
	c.Address = strings.ToLower(strings.TrimSpace(c.Address))
	c.Network = c.NetworkName()
	c.StreamSecurity = c.SecurityName()
	b, _ := json.Marshal(c)
	return string(b)
}

// SortProfilesByDelay 返回按延迟排序的副本：已测成功按延迟升序，未测其次，失败最后。
func SortProfilesByDelay(profiles []Profile) []Profile {
	out := append([]Profile(nil), profiles...)
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := delaySortRank(out[i].Delay), delaySortRank(out[j].Delay)
		if ri != rj {
			return ri < rj
		}
		if ri == 0 {
			return out[i].Delay < out[j].Delay
		}
		return false
	})
	return out
}

func delaySortRank(delay int) int {
	switch {
	case delay > 0:
		return 0
	case delay == DelayFailed:
		return 2
	default:
		return 1
	}
}

// FilterProfiles 按订阅、关键字过滤节点。
func FilterProfiles(profiles []Profile, subID, keyword string) []Profile {
	kw := strings.ToLower(strings.TrimSpace(keyword))
	out := make([]Profile, 0, len(profiles))
	for _, p := range profiles {
		if subID != "" {
			if subID == "__ungrouped__" {
				if p.SubID != "" {
					continue
				}
			} else if p.SubID != subID {
				continue
			}
		}
		if kw != "" {
			hay := strings.ToLower(p.Remarks + " " + p.Address + " " + p.ConfigType + " " + fmt.Sprint(p.Port))
			if !strings.Contains(hay, kw) {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}
