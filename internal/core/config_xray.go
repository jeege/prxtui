package core

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"

	"prxtui/internal/model"
)

func configXray(in BuildInput) ([]byte, error) {
	cfg := in.Config
	if cfg == nil {
		cfg = model.DefaultConfig()
	}
	active := in.Active
	if active == nil {
		return nil, fmt.Errorf("未选择激活节点")
	}
	if err := active.Validate(); err != nil {
		return nil, fmt.Errorf("节点配置无效: %w", err)
	}
	if !model.SupportsXray(active.ConfigType) {
		return nil, fmt.Errorf("Xray 核心不支持协议 %s", model.TypeName(active.ConfigType))
	}

	root := map[string]any{
		"log": xrayLog(cfg),
	}
	if cfg.Gui.EnableStatistics || cfg.Gui.DisplayRealTimeSpeed {
		root["stats"] = map[string]any{}
		root["metrics"] = map[string]any{"listen": fmt.Sprintf("127.0.0.1:%d", cfg.MetricsPort)}
		root["policy"] = map[string]any{
			"system": map[string]any{
				"statsOutboundUplink":   true,
				"statsOutboundDownlink": true,
			},
		}
	}

	inbounds := []any{xrayInbound(cfg)}
	if cfg.Tun.Enable {
		inbounds = append(inbounds, xrayTunInbound(cfg))
	}
	root["inbounds"] = inbounds

	proxy, err := xrayProxyOutbound(active, model.TagProxy, cfg)
	if err != nil {
		return nil, err
	}

	// 路由规则可能引用额外节点（按 ID 或备注），在生成规则时按需添加出站。
	extraOutbounds := []any{}
	extraByTag := map[string]bool{}
	resolveTag := func(ref string) string {
		ref = strings.TrimSpace(ref)
		switch ref {
		case "", model.TagProxy:
			return model.TagProxy
		case model.TagDirect:
			return model.TagDirect
		case model.TagBlock:
			return model.TagBlock
		case model.TagDNSOut:
			return model.TagDNSOut
		}
		p := FindProfile(in.Profiles, ref)
		if p == nil || !CanUseXray(p) {
			return model.TagProxy
		}
		if p.ID == active.ID {
			return model.TagProxy
		}
		tag := "proxy-" + p.ID
		if !extraByTag[tag] {
			ob, err := xrayProxyOutbound(p, tag, cfg)
			if err != nil {
				return model.TagProxy
			}
			extraByTag[tag] = true
			extraOutbounds = append(extraOutbounds, ob)
		}
		return tag
	}

	routingItem := in.Routing
	finalTag := model.TagProxy
	if cfg.RuleMode == model.RuleModeDirect {
		finalTag = model.TagDirect
	} else if cfg.RuleMode == model.RuleModeRule && routingItem != nil {
		finalTag = resolveTag(routingItem.FinalOutbound())
	}

	var rules []any
	if cfg.Tun.Enable {
		rules = append(rules,
			map[string]any{"type": "field", "network": "udp", "port": "135,137-139,5353", "outboundTag": model.TagBlock},
			map[string]any{"type": "field", "ip": []string{"224.0.0.0/3", "ff00::/8"}, "outboundTag": model.TagBlock},
			map[string]any{"type": "field", "inboundTag": []string{"tun"}, "port": "53", "outboundTag": model.TagDNSOut},
		)
	}
	// 内置 DNS 模块发出的请求按标签路由。
	rules = append(rules,
		map[string]any{"type": "field", "inboundTag": []string{"dns"}, "outboundTag": finalTag},
		map[string]any{"type": "field", "inboundTag": []string{"direct-dns"}, "outboundTag": model.TagDirect},
	)
	if cfg.RuleMode == model.RuleModeRule && routingItem != nil {
		for _, r := range routingItem.Rules {
			if !r.Enabled {
				continue
			}
			item := xrayRule(r, resolveTag(r.OutboundTag))
			if item != nil {
				rules = append(rules, item)
			}
		}
	}
	rules = append(rules, map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": finalTag})

	domainStrategy := cfg.Routing.DomainStrategy
	if domainStrategy == "" {
		domainStrategy = "AsIs"
	}
	if routingItem != nil && strings.TrimSpace(routingItem.DomainStrategy) != "" {
		domainStrategy = routingItem.DomainStrategy
	}
	root["routing"] = map[string]any{
		"domainStrategy": domainStrategy,
		"rules":          rules,
	}

	direct := map[string]any{
		"tag":      model.TagDirect,
		"protocol": "freedom",
		"settings": map[string]any{},
	}
	if s := cfg.DNS.Strategy4Freedom; s != "" && !strings.EqualFold(s, "AsIs") {
		direct["streamSettings"] = map[string]any{"sockopt": map[string]any{"domainStrategy": s}}
	}

	outbounds := []any{proxy}
	outbounds = append(outbounds, extraOutbounds...)
	outbounds = append(outbounds,
		direct,
		map[string]any{"tag": model.TagBlock, "protocol": "blackhole", "settings": map[string]any{}},
		map[string]any{"tag": model.TagDNSOut, "protocol": "dns", "settings": map[string]any{}},
	)
	root["outbounds"] = outbounds

	dns, err := xrayDNS(cfg)
	if err != nil {
		return nil, err
	}
	root["dns"] = dns
	if cfg.DNS.UseSimple && cfg.DNS.FakeIP {
		root["fakedns"] = map[string]any{
			"ipPool":   cfg.DNS.FakeIPRange,
			"poolSize": 65535,
		}
	}
	return json.Marshal(root)
}

func xrayLog(cfg *model.Config) map[string]any {
	if !cfg.Core.LogEnabled {
		return map[string]any{"loglevel": "none"}
	}
	level := strings.ToLower(strings.TrimSpace(cfg.Core.LogLevel))
	switch level {
	case "debug", "info", "warning", "error", "none":
	default:
		level = "warning"
	}
	return map[string]any{"loglevel": level}
}

func xrayInbound(cfg *model.Config) map[string]any {
	listen := "127.0.0.1"
	if cfg.Inbound.AllowLAN {
		listen = "0.0.0.0"
	}
	settings := map[string]any{"udp": cfg.Inbound.UdpEnabled}
	if cfg.Inbound.AuthUser != "" || cfg.Inbound.AuthPass != "" {
		settings["auth"] = "password"
		settings["accounts"] = []any{map[string]any{
			"user": cfg.Inbound.AuthUser,
			"pass": cfg.Inbound.AuthPass,
		}}
	}
	in := map[string]any{
		"tag":      "socks",
		"listen":   listen,
		"port":     cfg.Inbound.Port,
		"protocol": "mixed",
		"settings": settings,
	}
	if cfg.Inbound.SniffingEnabled {
		dest := cfg.Inbound.DestOverride
		if len(dest) == 0 {
			dest = []string{"http", "tls", "quic"}
		}
		in["sniffing"] = map[string]any{
			"enabled":      true,
			"destOverride": dest,
			"routeOnly":    cfg.Inbound.RouteOnly,
		}
	} else {
		in["sniffing"] = map[string]any{"enabled": false}
	}
	return in
}

func xrayTunInbound(cfg *model.Config) map[string]any {
	gateway := []string{}
	if cfg.Tun.IPv4Address != "" {
		gateway = append(gateway, cfg.Tun.IPv4Address)
	}
	if cfg.Tun.IPv6Address != "" {
		gateway = append(gateway, cfg.Tun.IPv6Address)
	}
	settings := map[string]any{
		"name":    "xray_tun",
		"MTU":     cfg.Tun.Mtu,
		"gateway": gateway,
		"dns":     []string{"1.1.1.1", "8.8.8.8"},
	}
	if cfg.Tun.AutoRoute {
		settings["autoSystemRoutingTable"] = []string{"0.0.0.0/0", "::/0"}
		settings["autoOutboundsInterface"] = "auto"
	}
	dest := cfg.Inbound.DestOverride
	if len(dest) == 0 {
		dest = []string{"http", "tls", "quic"}
	}
	return map[string]any{
		"tag":      "tun",
		"protocol": "tun",
		"settings": settings,
		"sniffing": map[string]any{"enabled": true, "destOverride": dest},
	}
}

func xrayRule(r model.Rule, outboundTag string) map[string]any {
	item := map[string]any{"type": "field", "outboundTag": outboundTag}
	hasCond := false
	if strings.TrimSpace(r.Port) != "" {
		item["port"] = strings.TrimSpace(r.Port)
		hasCond = true
	}
	if strings.TrimSpace(r.Network) != "" {
		item["network"] = strings.TrimSpace(r.Network)
		hasCond = true
	}
	if domains := cleanRuleList(r.Domain); len(domains) > 0 {
		item["domain"] = domains
		hasCond = true
	}
	if ips := cleanRuleList(r.IP); len(ips) > 0 {
		item["ip"] = ips
		hasCond = true
	}
	if protocols := cleanRuleList(r.Protocol); len(protocols) > 0 {
		item["protocol"] = protocols
		hasCond = true
	}
	if inbound := cleanRuleList(r.InboundTag); len(inbound) > 0 {
		item["inboundTag"] = inbound
		hasCond = true
	}
	if proc := cleanRuleList(r.Process); len(proc) > 0 {
		item["process"] = proc
		hasCond = true
	}
	if !hasCond {
		return nil
	}
	return item
}

func cleanRuleList(items []string) []string {
	out := make([]string, 0, len(items))
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		out = append(out, s)
	}
	return out
}

func xrayProxyOutbound(p *model.Profile, tag string, cfg *model.Config) (map[string]any, error) {
	if p == nil {
		return nil, fmt.Errorf("节点为空")
	}
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("节点 %s 配置无效: %w", p.Remarks, err)
	}
	ob := map[string]any{"tag": tag}
	switch p.ConfigType {
	case model.TypeVMess:
		ob["protocol"] = "vmess"
		alterID := 0
		if v, err := strconv.Atoi(strings.TrimSpace(p.Proto.AlterID)); err == nil && v > 0 {
			alterID = v
		}
		security := p.Proto.VmessSecurity
		switch security {
		case "auto", "aes-128-gcm", "chacha20-poly1305", "none", "zero":
		default:
			security = "auto"
		}
		settings := map[string]any{
			"address":  p.Address,
			"port":     p.Port,
			"id":       p.Password,
			"alterId":  alterID,
			"security": security,
			"email":    "prxtui",
		}
		if cfg.Core.MuxEnabled {
			settings["multiplex"] = map[string]any{"enabled": true}
		}
		ob["settings"] = settings
	case model.TypeVLESS:
		ob["protocol"] = "vless"
		enc := firstNonEmpty(p.Proto.VlessEncryption, "none")
		settings := map[string]any{
			"address":    p.Address,
			"port":       p.Port,
			"id":         p.Password,
			"encryption": enc,
			"email":      "prxtui",
		}
		if flow := strings.TrimSpace(p.Proto.Flow); flow != "" {
			settings["flow"] = flow
		} else if cfg.Core.MuxEnabled {
			settings["multiplex"] = map[string]any{"enabled": true}
		}
		ob["settings"] = settings
	case model.TypeTrojan:
		ob["protocol"] = "trojan"
		ob["settings"] = map[string]any{
			"address":  p.Address,
			"port":     p.Port,
			"password": p.Password,
			"ota":      false,
			"level":    1,
		}
	case model.TypeShadowsocks:
		ob["protocol"] = "shadowsocks"
		method := p.Proto.SsMethod
		if method == "" || method == "none" {
			method = "none"
		}
		settings := map[string]any{
			"address":  p.Address,
			"port":     p.Port,
			"method":   method,
			"password": p.Password,
			"ota":      false,
			"level":    1,
		}
		if p.Proto.Uot {
			settings["uot"] = true
		}
		ob["settings"] = settings
	case model.TypeSocks:
		ob["protocol"] = "socks"
		settings := map[string]any{"address": p.Address, "port": p.Port}
		if p.Username != "" || p.Password != "" {
			settings["user"] = p.Username
			settings["pass"] = p.Password
			settings["level"] = 1
			settings["email"] = "prxtui"
		}
		ob["settings"] = settings
	case model.TypeHTTP:
		ob["protocol"] = "http"
		settings := map[string]any{"address": p.Address, "port": p.Port}
		if p.Username != "" || p.Password != "" {
			settings["user"] = p.Username
			settings["pass"] = p.Password
			settings["level"] = 1
			settings["email"] = "prxtui"
		}
		if headers := strings.TrimSpace(p.Proto.HttpHeaders); headers != "" {
			var obj map[string]any
			if err := json.Unmarshal([]byte(headers), &obj); err == nil && len(obj) > 0 {
				settings["headers"] = obj
			}
		}
		ob["settings"] = settings
	case model.TypeHysteria2:
		return xrayHysteria2Outbound(p, tag, cfg), nil
	case model.TypeWireGuard:
		return xrayWireGuardOutbound(p, tag, cfg), nil
	default:
		return nil, fmt.Errorf("Xray 核心不支持协议 %s", model.TypeName(p.ConfigType))
	}

	ob["streamSettings"] = xrayStreamSettings(p, cfg)
	if s := cfg.DNS.Strategy4Proxy; s != "" && !strings.EqualFold(s, "AsIs") {
		ob["targetStrategy"] = s
	}
	return ob, nil
}

func xrayHysteria2Outbound(p *model.Profile, tag string, cfg *model.Config) map[string]any {
	ob := map[string]any{
		"tag":      tag,
		"protocol": "hysteria",
		"settings": map[string]any{
			"address": p.Address,
			"port":    p.Port,
			"version": 2,
		},
	}
	sni := firstNonEmpty(p.Sni, p.Transport.Host, p.Address)
	alpn := splitList(p.Alpn)
	if len(alpn) == 0 {
		alpn = []string{"h3"}
	}
	tls := map[string]any{
		"serverName": sni,
		"alpn":       alpn,
	}
	if p.AllowInsecure {
		tls["allowInsecure"] = true
	}
	stream := map[string]any{
		"network":          "hysteria",
		"security":         "tls",
		"tlsSettings":      tls,
		"hysteriaSettings": map[string]any{"version": 2, "auth": p.Password},
	}
	ob["streamSettings"] = stream
	return ob
}

func xrayWireGuardOutbound(p *model.Profile, tag string, cfg *model.Config) map[string]any {
	endpoint := net.JoinHostPort(p.Address, strconv.Itoa(p.Port))
	peer := map[string]any{
		"publicKey":  p.Proto.WgPublicKey,
		"endpoint":   endpoint,
		"allowedIPs": []string{"0.0.0.0/0", "::/0"},
	}
	if p.Proto.WgPresharedKey != "" {
		peer["preSharedKey"] = p.Proto.WgPresharedKey
	}
	address := splitList(p.Proto.WgInterfaceAddr)
	if len(address) == 0 {
		address = []string{"172.16.0.2/32"}
	}
	mtu := p.Proto.WgMtu
	if mtu <= 0 {
		mtu = 1420
	}
	settings := map[string]any{
		"secretKey": p.Password,
		"address":   address,
		"peers":     []any{peer},
		"mtu":       mtu,
	}
	if reserved := splitList(p.Proto.WgReserved); len(reserved) > 0 {
		ints := make([]int, 0, len(reserved))
		for _, r := range reserved {
			if n, err := strconv.Atoi(r); err == nil {
				ints = append(ints, n)
			}
		}
		if len(ints) > 0 {
			settings["reserved"] = ints
		}
	}
	if dns := splitList(p.Proto.WgDns); len(dns) > 0 {
		settings["remoteDNS"] = dns
	}
	return map[string]any{
		"tag":      tag,
		"protocol": "wireguard",
		"settings": settings,
	}
}

func xrayStreamSettings(p *model.Profile, cfg *model.Config) map[string]any {
	network := p.NetworkName()
	security := p.SecurityName()
	host := strings.TrimSpace(p.Transport.Host)
	path := strings.TrimSpace(p.Transport.Path)
	sni := firstNonEmpty(p.Sni, firstHostToken(host), p.Address)

	ss := map[string]any{"network": network}
	if security == model.SecurityTLS || security == model.SecurityReality {
		ss["security"] = security
		fp := firstNonEmpty(p.Fingerprint, cfg.Core.DefFingerprint, "chrome")
		if security == model.SecurityTLS {
			tls := map[string]any{}
			if sni != "" {
				tls["serverName"] = sni
			}
			if alpn := splitList(p.Alpn); len(alpn) > 0 {
				tls["alpn"] = alpn
			}
			if fp != "" {
				tls["fingerprint"] = fp
			}
			// Xray 26 已移除 allowInsecure；需要跳过证书校验时用证书指纹或名称校验。
			if p.CertSha != "" {
				tls["pinnedPeerCertSha256"] = p.CertSha
			}
			if p.EchConfigList != "" {
				tls["echConfigList"] = p.EchConfigList
			}
			if p.VerifyPeerCert != "" {
				tls["verifyPeerCertByName"] = p.VerifyPeerCert
			}
			ss["tlsSettings"] = tls
		} else {
			rs := map[string]any{
				"serverName":  sni,
				"fingerprint": fp,
				"publicKey":   p.PublicKey,
				"shortId":     p.ShortID,
				"spiderX":     p.SpiderX,
				"show":        false,
			}
			if p.Mldsa65Verify != "" {
				rs["mldsa65Verify"] = p.Mldsa65Verify
			}
			ss["realitySettings"] = rs
		}
	}

	switch network {
	case model.NetRaw:
		if p.Transport.RawHeaderType == "http" {
			hosts := splitList(host)
			if len(hosts) == 0 {
				hosts = []string{p.Address}
			}
			request := map[string]any{
				"version": "1.1",
				"method":  "GET",
				"path":    []string{firstNonEmpty(path, "/")},
				"headers": map[string]any{
					"Host":            hosts,
					"User-Agent":      []string{rawHTTPUserAgent(cfg)},
					"Accept-Encoding": []string{"gzip, deflate"},
					"Connection":      []string{"keep-alive"},
					"Pragma":          []string{"no-cache"},
				},
			}
			ss["rawSettings"] = map[string]any{
				"header": map[string]any{"type": "http", "request": request},
			}
		}
	case model.NetWS:
		ws := map[string]any{}
		if host != "" {
			ws["host"] = host
		}
		if path != "" {
			ws["path"] = path
		}
		if ua := rawHTTPUserAgent(cfg); ua != "" {
			ws["headers"] = map[string]any{"User-Agent": ua}
		}
		ss["wsSettings"] = ws
	case model.NetHTTPUpgrade:
		hu := map[string]any{}
		if host != "" {
			hu["host"] = host
		}
		if path != "" {
			hu["path"] = path
		}
		if ua := rawHTTPUserAgent(cfg); ua != "" {
			hu["headers"] = map[string]any{"User-Agent": ua}
		}
		ss["httpupgradeSettings"] = hu
	case model.NetXHTTP:
		xh := map[string]any{}
		if path != "" {
			xh["path"] = path
		}
		if host != "" {
			xh["host"] = host
		}
		if mode := strings.TrimSpace(p.Transport.XhttpMode); mode != "" {
			xh["mode"] = mode
		}
		if extra := strings.TrimSpace(p.Transport.XhttpExtra); extra != "" {
			var obj map[string]any
			if err := json.Unmarshal([]byte(extra), &obj); err == nil && len(obj) > 0 {
				xh["extra"] = obj
			}
		}
		ss["xhttpSettings"] = xh
	case model.NetGRPC:
		gs := map[string]any{
			"serviceName":           path,
			"multiMode":             strings.EqualFold(p.Transport.GrpcMode, "multi"),
			"idle_timeout":          60,
			"permit_without_stream": false,
		}
		if host != "" {
			gs["authority"] = host
		}
		if ua := rawHTTPUserAgent(cfg); ua != "" {
			gs["user_agent"] = ua
		}
		ss["grpcSettings"] = gs
	case model.NetKCP:
		kcp := map[string]any{}
		if p.Transport.KcpMtu > 0 {
			kcp["mtu"] = p.Transport.KcpMtu
		}
		if p.Transport.KcpHeaderType != "" {
			kcp["header"] = map[string]any{"type": p.Transport.KcpHeaderType}
		}
		if p.Transport.KcpSeed != "" {
			kcp["seed"] = p.Transport.KcpSeed
		}
		ss["kcpSettings"] = kcp
	}
	return ss
}

func firstHostToken(host string) string {
	items := splitList(host)
	if len(items) == 0 {
		return ""
	}
	return items[0]
}

func rawHTTPUserAgent(cfg *model.Config) string {
	switch strings.ToLower(strings.TrimSpace(cfg.Core.DefUserAgent)) {
	case "", "chrome":
		return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	case "firefox":
		return "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:132.0) Gecko/20100101 Firefox/132.0"
	case "safari":
		return "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.6 Safari/605.1.15"
	case "ios":
		return "Mozilla/5.0 (iPhone; CPU iPhone OS 17_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.6 Mobile/15E148 Safari/604.1"
	case "android":
		return "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36"
	case "edge":
		return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0"
	default:
		return cfg.Core.DefUserAgent
	}
}

func xrayDNS(cfg *model.Config) (map[string]any, error) {
	d := cfg.DNS
	if d.CustomXrayEnabled && strings.TrimSpace(d.CustomXrayDNS) != "" {
		var obj map[string]any
		if err := json.Unmarshal([]byte(d.CustomXrayDNS), &obj); err != nil {
			return nil, fmt.Errorf("自定义 Xray DNS 不是有效 JSON: %w", err)
		}
		if len(obj) > 0 {
			return obj, nil
		}
	}
	servers := []any{}
	if d.FakeIP {
		servers = append(servers, map[string]any{"address": "fakedns"})
	}
	hostnames := dnsServerHostnames(d.RemoteDNS, d.DirectDNS)
	if len(hostnames) > 0 && strings.TrimSpace(d.BootstrapDNS) != "" {
		servers = append(servers, map[string]any{
			"address":      d.BootstrapDNS,
			"domains":      prefixFull(hostnames),
			"skipFallback": true,
			"tag":          "direct-dns",
		})
	}
	if strings.TrimSpace(d.DirectDNS) != "" {
		servers = append(servers, map[string]any{
			"address":      d.DirectDNS,
			"domains":      []string{"geosite:cn", "geosite:private"},
			"skipFallback": true,
			"tag":          "direct-dns",
		})
	}
	for _, addr := range splitList(d.RemoteDNS) {
		servers = append(servers, addr)
	}
	dns := map[string]any{
		"tag":     "dns",
		"servers": servers,
	}
	if d.BlockAAAA {
		dns["queryStrategy"] = "UseIPv4"
	}
	return dns, nil
}

func prefixFull(hosts []string) []string {
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, "full:"+h)
	}
	return out
}
