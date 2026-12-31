package model

// InboundConfig 本地入站设置。
type InboundConfig struct {
	Port            int      `json:"port"`
	AllowLAN        bool     `json:"allowLan"`
	UdpEnabled      bool     `json:"udpEnabled"`
	SniffingEnabled bool     `json:"sniffingEnabled"`
	DestOverride    []string `json:"destOverride"`
	RouteOnly       bool     `json:"routeOnly"`
	AuthUser        string   `json:"authUser,omitempty"`
	AuthPass        string   `json:"authPass,omitempty"`
}

// CoreConfig 核心相关设置。
type CoreConfig struct {
	Preferred      string `json:"preferred"` // auto | xray | sing-box
	XrayPath       string `json:"xrayPath,omitempty"`
	SingBoxPath    string `json:"singBoxPath,omitempty"`
	AutoStart      bool   `json:"autoStart"`
	LogEnabled     bool   `json:"logEnabled"`
	LogLevel       string `json:"logLevel"`
	DefFingerprint string `json:"defFingerprint"`
	DefUserAgent   string `json:"defUserAgent"`
	MuxEnabled     bool   `json:"muxEnabled"`
}

// ProxyConfig 系统代理设置。
type ProxyConfig struct {
	Type          string `json:"type"` // clear | set | unchanged
	Exceptions    string `json:"exceptions"`
	NotProxyLocal bool   `json:"notProxyLocal"`
}

// DNSSettings DNS 设置。
type DNSSettings struct {
	UseSimple            bool   `json:"useSimple"`
	UseSystemHosts       bool   `json:"useSystemHosts"`
	RemoteDNS            string `json:"remoteDns"`
	DirectDNS            string `json:"directDns"`
	BootstrapDNS         string `json:"bootstrapDns"`
	FakeIP               bool   `json:"fakeIp"`
	FakeIPRange          string `json:"fakeIpRange"`
	BlockAAAA            bool   `json:"blockAaaa"`
	Strategy4Freedom     string `json:"strategy4Freedom"`
	Strategy4Proxy       string `json:"strategy4Proxy"`
	CustomXrayEnabled    bool   `json:"customXrayEnabled"`
	CustomXrayDNS        string `json:"customXrayDns"`
	CustomSingBoxEnabled bool   `json:"customSingBoxEnabled"`
	CustomSingBoxDNS     string `json:"customSingBoxDns"`
}

// RoutingBasic 路由全局设置。
type RoutingBasic struct {
	DomainStrategy         string `json:"domainStrategy"`
	DomainStrategy4SingBox string `json:"domainStrategy4SingBox"`
}

// SpeedTestConfig 测速设置。
type SpeedTestConfig struct {
	Timeout     int    `json:"timeout"`
	PingURL     string `json:"pingUrl"`
	SpeedURL    string `json:"speedUrl"`
	Concurrency int    `json:"concurrency"`
}

// GUIConfig 统计/界面相关设置。
type GUIConfig struct {
	EnableStatistics     bool `json:"enableStatistics"`
	DisplayRealTimeSpeed bool `json:"displayRealTimeSpeed"`
}

// TunConfig TUN 模式设置。
type TunConfig struct {
	Enable      bool   `json:"enable"`
	AutoRoute   bool   `json:"autoRoute"`
	StrictRoute bool   `json:"strictRoute"`
	Mtu         int    `json:"mtu"`
	Stack       string `json:"stack"`
	IPv4Address string `json:"ipv4Address"`
	IPv6Address string `json:"ipv6Address"`
	DnsMode     string `json:"dnsMode"`
}

// Config 为全局配置（相当于 v2rayN 的 guiNConfig.json）。
type Config struct {
	Version       int             `json:"version"`
	IndexID       string          `json:"indexId"`
	RuleMode      string          `json:"ruleMode"`
	Inbound       InboundConfig   `json:"inbound"`
	Core          CoreConfig      `json:"core"`
	Proxy         ProxyConfig     `json:"proxy"`
	DNS           DNSSettings     `json:"dns"`
	Routing       RoutingBasic    `json:"routing"`
	SpeedTest     SpeedTestConfig `json:"speedTest"`
	Gui           GUIConfig       `json:"gui"`
	Tun           TunConfig       `json:"tun"`
	MetricsPort   int             `json:"metricsPort"`
	ClashAPIPort  int             `json:"clashApiPort"`
	AutoUpdateSub int             `json:"autoUpdateSubMinutes"`
}

// DefaultConfig 返回默认配置。
func DefaultConfig() *Config {
	return &Config{
		Version:  1,
		RuleMode: RuleModeRule,
		Inbound: InboundConfig{
			Port:            10808,
			AllowLAN:        false,
			UdpEnabled:      true,
			SniffingEnabled: true,
			DestOverride:    []string{"http", "tls", "quic"},
			RouteOnly:       false,
		},
		Core: CoreConfig{
			Preferred:      CoreAuto,
			AutoStart:      false,
			LogEnabled:     true,
			LogLevel:       "warning",
			DefFingerprint: "chrome",
			DefUserAgent:   "chrome",
			MuxEnabled:     false,
		},
		Proxy: ProxyConfig{
			Type:          SysProxyClear,
			Exceptions:    "localhost,127.0.0.1,::1,*.local",
			NotProxyLocal: true,
		},
		DNS: DNSSettings{
			UseSimple:        true,
			UseSystemHosts:   false,
			RemoteDNS:        "https://cloudflare-dns.com/dns-query",
			DirectDNS:        "223.5.5.5",
			BootstrapDNS:     "119.29.29.29",
			FakeIP:           false,
			FakeIPRange:      "198.18.0.0/15",
			BlockAAAA:        false,
			Strategy4Freedom: "AsIs",
			Strategy4Proxy:   "AsIs",
			CustomXrayDNS:    "{}",
			CustomSingBoxDNS: "{}",
		},
		Routing: RoutingBasic{
			DomainStrategy:         "AsIs",
			DomainStrategy4SingBox: "prefer_ipv4",
		},
		SpeedTest: SpeedTestConfig{
			Timeout:     10,
			PingURL:     "https://www.gstatic.com/generate_204",
			SpeedURL:    "https://speed.cloudflare.com/__down?bytes=10000000",
			Concurrency: 8,
		},
		Gui: GUIConfig{
			EnableStatistics:     true,
			DisplayRealTimeSpeed: true,
		},
		Tun: TunConfig{
			Enable:      false,
			AutoRoute:   true,
			StrictRoute: true,
			Mtu:         9000,
			Stack:       "system",
			IPv4Address: "172.18.0.1/30",
			IPv6Address: "fdfe:dcba:9876::1/126",
			DnsMode:     "default",
		},
		MetricsPort:   11111,
		ClashAPIPort:  9090,
		AutoUpdateSub: 60,
	}
}

// Normalize 补全缺省字段，兼容手工编辑或旧版本配置。
func (c *Config) Normalize() {
	def := DefaultConfig()
	if c.Version == 0 {
		c.Version = def.Version
	}
	if c.RuleMode == "" {
		c.RuleMode = def.RuleMode
	}
	if c.Inbound.Port <= 0 || c.Inbound.Port > 65535 {
		c.Inbound.Port = def.Inbound.Port
	}
	if len(c.Inbound.DestOverride) == 0 {
		c.Inbound.DestOverride = def.Inbound.DestOverride
	}
	if c.Core.Preferred == "" {
		c.Core.Preferred = def.Core.Preferred
	}
	if c.Core.LogLevel == "" {
		c.Core.LogLevel = def.Core.LogLevel
	}
	if c.Core.DefFingerprint == "" {
		c.Core.DefFingerprint = def.Core.DefFingerprint
	}
	if c.Core.DefUserAgent == "" {
		c.Core.DefUserAgent = def.Core.DefUserAgent
	}
	if c.Proxy.Type == "" {
		c.Proxy.Type = def.Proxy.Type
	}
	if c.DNS.RemoteDNS == "" {
		c.DNS.RemoteDNS = def.DNS.RemoteDNS
	}
	if c.DNS.DirectDNS == "" {
		c.DNS.DirectDNS = def.DNS.DirectDNS
	}
	if c.DNS.BootstrapDNS == "" {
		c.DNS.BootstrapDNS = def.DNS.BootstrapDNS
	}
	if c.DNS.FakeIPRange == "" {
		c.DNS.FakeIPRange = def.DNS.FakeIPRange
	}
	if c.DNS.Strategy4Freedom == "" {
		c.DNS.Strategy4Freedom = def.DNS.Strategy4Freedom
	}
	if c.DNS.Strategy4Proxy == "" {
		c.DNS.Strategy4Proxy = def.DNS.Strategy4Proxy
	}
	if c.Routing.DomainStrategy == "" {
		c.Routing.DomainStrategy = def.Routing.DomainStrategy
	}
	if c.Routing.DomainStrategy4SingBox == "" {
		c.Routing.DomainStrategy4SingBox = def.Routing.DomainStrategy4SingBox
	}
	if c.SpeedTest.Timeout < 3 {
		c.SpeedTest.Timeout = def.SpeedTest.Timeout
	}
	if c.SpeedTest.PingURL == "" {
		c.SpeedTest.PingURL = def.SpeedTest.PingURL
	}
	if c.SpeedTest.SpeedURL == "" {
		c.SpeedTest.SpeedURL = def.SpeedTest.SpeedURL
	}
	if c.SpeedTest.Concurrency <= 0 {
		c.SpeedTest.Concurrency = def.SpeedTest.Concurrency
	}
	if c.Tun.Mtu <= 0 {
		c.Tun.Mtu = def.Tun.Mtu
	}
	if c.Tun.Stack == "" {
		c.Tun.Stack = def.Tun.Stack
	}
	if c.Tun.IPv4Address == "" {
		c.Tun.IPv4Address = def.Tun.IPv4Address
	}
	if c.MetricsPort <= 0 {
		c.MetricsPort = def.MetricsPort
	}
	if c.ClashAPIPort <= 0 {
		c.ClashAPIPort = def.ClashAPIPort
	}
	if c.AutoUpdateSub <= 0 {
		c.AutoUpdateSub = def.AutoUpdateSub
	}
}
