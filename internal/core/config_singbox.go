package core

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"prxtui/internal/model"
)

const singboxRulesetURLTemplate = "https://raw.githubusercontent.com/2dust/sing-box-rules/rule-set-%s/%s.srs"

func configSingBox(in BuildInput) ([]byte, error) {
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
	if !model.SupportsSingBox(active.ConfigType) {
		return nil, fmt.Errorf("sing-box 核心不支持协议 %s", model.TypeName(active.ConfigType))
	}

	root := map[string]any{
		"log": map[string]any{"level": singboxLogLevel(cfg), "timestamp": true},
	}

	inbounds := []any{singboxInbound(cfg)}
	if cfg.Tun.Enable {
		inbounds = append(inbounds, singboxTunInbound(cfg))
	}
	root["inbounds"] = inbounds

	proxyOB, proxyEndpoint, err := singboxProxyOutbound(active, model.TagProxy, cfg)
	if err != nil {
		return nil, err
	}

	extraOutbounds := []any{}
	extraEndpoints := []any{}
	extraByTag := map[string]bool{}

	type sbTarget struct {
		tag    string
		reject bool
	}
	resolveTag := func(ref string) sbTarget {
		ref = strings.TrimSpace(ref)
		switch ref {
		case "", model.TagProxy:
			return sbTarget{tag: model.TagProxy}
		case model.TagDirect:
			return sbTarget{tag: model.TagDirect}
		case model.TagBlock:
			return sbTarget{reject: true}
		case model.TagDNSOut:
			return sbTarget{tag: model.TagDirect}
		}
		p := FindProfile(in.Profiles, ref)
		if p == nil || !model.SupportsSingBox(p.ConfigType) {
			return sbTarget{tag: model.TagProxy}
		}
		if p.ID == active.ID {
			return sbTarget{tag: model.TagProxy}
		}
		tag := "proxy-" + p.ID
		if !extraByTag[tag] {
			ob, endpoint, err := singboxProxyOutbound(p, tag, cfg)
			if err != nil {
				return sbTarget{tag: model.TagProxy}
			}
			extraByTag[tag] = true
			if endpoint {
				extraEndpoints = append(extraEndpoints, ob)
			} else {
				extraOutbounds = append(extraOutbounds, ob)
			}
		}
		return sbTarget{tag: tag}
	}

	usedRuleSets := map[string]bool{}
	addRuleSet := func(tag string) {
		if tag != "" {
			usedRuleSets[tag] = true
		}
	}

	var rules []any
	if cfg.Inbound.SniffingEnabled {
		rules = append(rules, map[string]any{"action": "sniff"})
	}
	if cfg.Tun.Enable {
		rules = append(rules,
			map[string]any{"action": "reject", "network": []string{"udp"}, "port": []int{135, 137, 138, 139, 5353}},
			map[string]any{"action": "reject", "ip_cidr": []string{"224.0.0.0/3", "ff00::/8"}},
			map[string]any{"inbound": []string{"tun"}, "protocol": []string{"dns"}, "action": "hijack-dns"},
		)
	}

	routingItem := in.Routing
	finalTarget := sbTarget{tag: model.TagProxy}
	if cfg.RuleMode == model.RuleModeDirect {
		finalTarget = sbTarget{tag: model.TagDirect}
	} else if cfg.RuleMode == model.RuleModeRule && routingItem != nil {
		finalTarget = resolveTag(routingItem.FinalOutbound())
	}

	if cfg.RuleMode == model.RuleModeRule && routingItem != nil {
		for _, r := range routingItem.Rules {
			if !r.Enabled {
				continue
			}
			rule := map[string]any{}
			target := resolveTag(r.OutboundTag)
			if target.reject {
				rule["action"] = "reject"
			} else {
				rule["outbound"] = target.tag
			}
			cond := false
			if ports, ranges := parsePortSpec(r.Port); len(ports) > 0 || len(ranges) > 0 {
				if len(ports) == 1 && len(ranges) == 0 {
					rule["port"] = ports[0]
				} else if len(ports) > 0 {
					rule["port"] = ports
				}
				if len(ranges) > 0 {
					rule["port_range"] = ranges
				}
				cond = true
			}
			if n := strings.TrimSpace(r.Network); n != "" {
				rule["network"] = splitListLower(n)
				cond = true
			}
			if inbound := cleanRuleList(r.InboundTag); len(inbound) > 0 {
				rule["inbound"] = inbound
				cond = true
			}
			if proc := cleanRuleList(r.Process); len(proc) > 0 {
				rule["process_name"] = proc
				cond = true
			}
			if proto := cleanRuleList(r.Protocol); len(proto) > 0 {
				filtered := make([]string, 0, len(proto))
				for _, pr := range proto {
					if strings.EqualFold(pr, "bittorrent") {
						continue
					}
					filtered = append(filtered, pr)
				}
				if len(filtered) > 0 {
					rule["protocol"] = filtered
					cond = true
				}
			}
			if sbRuleSets, ok := applySingboxDomains(rule, r.Domain, addRuleSet); ok {
				cond = true
				_ = sbRuleSets
			}
			if applySingboxIPs(rule, r.IP, addRuleSet) {
				cond = true
			}
			if !cond {
				continue
			}
			rules = append(rules, rule)
		}
	}

	route := map[string]any{
		"rules": rules,
		"final": finalTarget.tag,
	}
	if cfg.Tun.Enable {
		route["auto_detect_interface"] = true
	}

	dns, hasLocalDNS, err := singboxDNS(cfg, addRuleSet)
	if err != nil {
		return nil, err
	}
	root["dns"] = dns
	if hasLocalDNS {
		route["default_domain_resolver"] = "local"
	}

	if len(usedRuleSets) > 0 {
		tags := make([]string, 0, len(usedRuleSets))
		for tag := range usedRuleSets {
			tags = append(tags, tag)
		}
		sort.Strings(tags)
		ruleSets := make([]any, 0, len(tags))
		needRemote := false
		for _, tag := range tags {
			if in.Home != "" {
				local := RuleSetLocalPath(in.Home, tag)
				if info, err := os.Stat(local); err == nil && !info.IsDir() && info.Size() > 0 {
					ruleSets = append(ruleSets, map[string]any{
						"tag":    tag,
						"type":   "local",
						"format": "binary",
						"path":   local,
					})
					continue
				}
			}
			needRemote = true
			ruleSets = append(ruleSets, map[string]any{
				"tag":         tag,
				"type":        "remote",
				"format":      "binary",
				"url":         ruleSetURL(tag),
				"http_client": "srs-download",
			})
		}
		if needRemote {
			root["http_clients"] = []any{map[string]any{
				"tag":    "srs-download",
				"detour": model.TagProxy,
			}}
		}
		route["rule_set"] = ruleSets
	}
	root["route"] = route

	outbounds := []any{}
	if !proxyEndpoint {
		outbounds = append(outbounds, proxyOB)
	}
	outbounds = append(outbounds, extraOutbounds...)
	outbounds = append(outbounds, map[string]any{"type": "direct", "tag": model.TagDirect})
	root["outbounds"] = outbounds
	if proxyEndpoint || len(extraEndpoints) > 0 {
		endpoints := []any{}
		if proxyEndpoint {
			endpoints = append(endpoints, proxyOB)
		}
		endpoints = append(endpoints, extraEndpoints...)
		root["endpoints"] = endpoints
	}

	experimental := map[string]any{
		"clash_api": map[string]any{
			"external_controller": fmt.Sprintf("127.0.0.1:%d", cfg.ClashAPIPort),
		},
		"cache_file": map[string]any{"enabled": true},
	}
	if cfg.DNS.UseSimple && cfg.DNS.FakeIP {
		experimental["cache_file"] = map[string]any{"enabled": true, "store_fakeip": true}
	}
	root["experimental"] = experimental
	return json.Marshal(root)
}

func singboxLogLevel(cfg *model.Config) string {
	if !cfg.Core.LogEnabled {
		return "error"
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Core.LogLevel)) {
	case "debug":
		return "debug"
	case "info":
		return "info"
	case "warning", "warn":
		return "warn"
	case "error":
		return "error"
	case "none":
		return "fatal"
	default:
		return "warn"
	}
}

func singboxInbound(cfg *model.Config) map[string]any {
	listen := "127.0.0.1"
	if cfg.Inbound.AllowLAN {
		listen = "0.0.0.0"
	}
	in := map[string]any{
		"type":        "mixed",
		"tag":         "mixed",
		"listen":      listen,
		"listen_port": cfg.Inbound.Port,
	}
	if cfg.Inbound.AuthUser != "" || cfg.Inbound.AuthPass != "" {
		in["users"] = []any{map[string]any{
			"username": cfg.Inbound.AuthUser,
			"password": cfg.Inbound.AuthPass,
		}}
	}
	return in
}

func singboxTunInbound(cfg *model.Config) map[string]any {
	address := []string{}
	if cfg.Tun.IPv4Address != "" {
		address = append(address, cfg.Tun.IPv4Address)
	}
	if cfg.Tun.IPv6Address != "" {
		address = append(address, cfg.Tun.IPv6Address)
	}
	stack := strings.TrimSpace(cfg.Tun.Stack)
	switch stack {
	case "system", "gvisor", "mixed":
	default:
		stack = "system"
	}
	tun := map[string]any{
		"type":           "tun",
		"tag":            "tun",
		"interface_name": "singbox_tun",
		"address":        address,
		"mtu":            cfg.Tun.Mtu,
		"auto_route":     cfg.Tun.AutoRoute,
		"strict_route":   cfg.Tun.StrictRoute,
		"stack":          stack,
	}
	return tun
}

func singboxProxyOutbound(p *model.Profile, tag string, cfg *model.Config) (map[string]any, bool, error) {
	if p == nil {
		return nil, false, fmt.Errorf("节点为空")
	}
	if err := p.Validate(); err != nil {
		return nil, false, fmt.Errorf("节点 %s 配置无效: %w", p.Remarks, err)
	}
	ob := map[string]any{
		"tag":         tag,
		"server":      p.Address,
		"server_port": p.Port,
	}

	switch p.ConfigType {
	case model.TypeVMess:
		ob["type"] = "vmess"
		ob["uuid"] = p.Password
		ob["alter_id"] = 0
		if v, err := strconv.Atoi(strings.TrimSpace(p.Proto.AlterID)); err == nil && v > 0 {
			ob["alter_id"] = v
		}
		sec := p.Proto.VmessSecurity
		switch sec {
		case "auto", "aes-128-gcm", "chacha20-poly1305", "none", "zero":
		default:
			sec = "auto"
		}
		ob["security"] = sec
		if tr := singboxTransport(p, cfg); tr != nil {
			ob["transport"] = tr
		}
		if tls := singboxTLS(p, cfg, false, true); tls != nil {
			ob["tls"] = tls
		}
		if cfg.Core.MuxEnabled {
			ob["multiplex"] = map[string]any{"enabled": true, "protocol": "smux"}
		}
	case model.TypeVLESS:
		ob["type"] = "vless"
		ob["uuid"] = p.Password
		ob["packet_encoding"] = "xudp"
		if flow := strings.TrimSpace(p.Proto.Flow); flow != "" {
			ob["flow"] = flow
		}
		if tr := singboxTransport(p, cfg); tr != nil {
			ob["transport"] = tr
		}
		if tls := singboxTLS(p, cfg, false, true); tls != nil {
			ob["tls"] = tls
		}
		if cfg.Core.MuxEnabled {
			ob["multiplex"] = map[string]any{"enabled": true, "protocol": "smux"}
		}
	case model.TypeTrojan:
		ob["type"] = "trojan"
		ob["password"] = p.Password
		if tr := singboxTransport(p, cfg); tr != nil {
			ob["transport"] = tr
		}
		if tls := singboxTLS(p, cfg, false, true); tls != nil {
			ob["tls"] = tls
		}
	case model.TypeShadowsocks:
		return singboxShadowsocks(p, tag, cfg), false, nil
	case model.TypeSocks:
		ob["type"] = "socks"
		ob["version"] = "5"
		if p.Username != "" || p.Password != "" {
			ob["username"] = p.Username
			ob["password"] = p.Password
		}
	case model.TypeHTTP:
		ob["type"] = "http"
		if p.Username != "" || p.Password != "" {
			ob["username"] = p.Username
			ob["password"] = p.Password
		}
	case model.TypeHysteria2:
		ob["type"] = "hysteria2"
		ob["password"] = p.Password
		if p.Proto.UpMbps > 0 {
			ob["up_mbps"] = p.Proto.UpMbps
		}
		if p.Proto.DownMbps > 0 {
			ob["down_mbps"] = p.Proto.DownMbps
		}
		if strings.EqualFold(p.Proto.ObfsType, "salamander") && p.Proto.SalamanderPass != "" {
			ob["obfs"] = map[string]any{"type": "salamander", "password": p.Proto.SalamanderPass}
		}
		if tls := singboxTLS(p, cfg, true, false); tls != nil {
			ob["tls"] = tls
		}
	case model.TypeTUIC:
		ob["type"] = "tuic"
		ob["uuid"] = p.Username
		ob["password"] = p.Password
		if cc := firstNonEmpty(p.Proto.CongestionControl, "bbr"); cc != "" {
			ob["congestion_control"] = strings.ToLower(cc)
		}
		if mode := strings.TrimSpace(p.Proto.UdpRelayMode); mode != "" {
			ob["udp_relay_mode"] = strings.ToLower(mode)
		}
		if tls := singboxTLS(p, cfg, true, false); tls != nil {
			ob["tls"] = tls
		}
	case model.TypeAnytls:
		ob["type"] = "anytls"
		ob["password"] = p.Password
		if tls := singboxTLS(p, cfg, true, true); tls != nil {
			ob["tls"] = tls
		}
	case model.TypeNaive:
		ob["type"] = "naive"
		ob["username"] = p.Username
		ob["password"] = p.Password
		if p.Proto.NaiveQuic {
			ob["quic"] = true
		}
		if tls := singboxTLS(p, cfg, true, false); tls != nil {
			ob["tls"] = tls
		}
	case model.TypeWireGuard:
		ep := singboxWireGuardEndpoint(p, tag)
		return ep, true, nil
	default:
		return nil, false, fmt.Errorf("sing-box 核心不支持协议 %s", model.TypeName(p.ConfigType))
	}
	return ob, false, nil
}

func singboxShadowsocks(p *model.Profile, tag string, cfg *model.Config) map[string]any {
	ob := map[string]any{
		"type":        "shadowsocks",
		"tag":         tag,
		"server":      p.Address,
		"server_port": p.Port,
		"method":      p.Proto.SsMethod,
		"password":    p.Password,
	}
	if p.Proto.Uot {
		ob["udp_over_tcp"] = map[string]any{"enabled": true, "version": 2}
	}
	network := p.NetworkName()
	host := strings.TrimSpace(p.Transport.Host)
	path := strings.TrimSpace(p.Transport.Path)
	if network == model.NetRaw && p.Transport.RawHeaderType == "http" {
		ob["plugin"] = "obfs-local"
		ob["plugin_opts"] = fmt.Sprintf("obfs=http;obfs-host=%s", host)
		return ob
	}
	if network == model.NetWS {
		args := []string{"mode=websocket"}
		if host != "" {
			args = append(args, "host="+host)
		}
		escapedPath := strings.NewReplacer("\\", "\\\\", "=", "\\=", ",", "\\,").Replace(path)
		args = append(args, "path="+escapedPath)
		if p.SecurityName() == model.SecurityTLS {
			args = append(args, "tls")
		}
		args = append(args, "mux=0")
		ob["plugin"] = "v2ray-plugin"
		ob["plugin_opts"] = strings.Join(args, ";")
		return ob
	}
	if cfg.Core.MuxEnabled {
		ob["multiplex"] = map[string]any{"enabled": true, "protocol": "smux"}
	}
	return ob
}

func singboxWireGuardEndpoint(p *model.Profile, tag string) map[string]any {
	address := splitList(p.Proto.WgInterfaceAddr)
	if len(address) == 0 {
		address = []string{"172.16.0.2/32"}
	}
	mtu := p.Proto.WgMtu
	if mtu <= 0 {
		mtu = 1420
	}
	peer := map[string]any{
		"address":     p.Address,
		"port":        p.Port,
		"public_key":  p.Proto.WgPublicKey,
		"allowed_ips": []string{"0.0.0.0/0", "::/0"},
	}
	if p.Proto.WgPresharedKey != "" {
		peer["pre_shared_key"] = p.Proto.WgPresharedKey
	}
	if reserved := splitList(p.Proto.WgReserved); len(reserved) > 0 {
		ints := make([]int, 0, len(reserved))
		for _, r := range reserved {
			if n, err := strconv.Atoi(r); err == nil {
				ints = append(ints, n)
			}
		}
		if len(ints) > 0 {
			peer["reserved"] = ints
		}
	}
	ep := map[string]any{
		"type":        "wireguard",
		"tag":         tag,
		"address":     address,
		"private_key": p.Password,
		"mtu":         mtu,
		"peers":       []any{peer},
	}
	return ep
}

func singboxTransport(p *model.Profile, cfg *model.Config) map[string]any {
	network := p.NetworkName()
	host := strings.TrimSpace(p.Transport.Host)
	path := strings.TrimSpace(p.Transport.Path)
	ua := rawHTTPUserAgent(cfg)

	switch network {
	case model.NetRaw:
		if p.Transport.RawHeaderType != "http" {
			return nil
		}
		tr := map[string]any{"type": "http"}
		if hosts := splitList(host); len(hosts) > 0 {
			tr["host"] = hosts
		}
		if path != "" {
			tr["path"] = path
		}
		if ua != "" {
			tr["headers"] = map[string]any{"User-Agent": ua}
		}
		return tr
	case model.NetWS:
		tr := map[string]any{"type": "ws"}
		if path != "" {
			tr["path"] = path
		}
		headers := map[string]any{}
		if host != "" {
			headers["Host"] = host
		}
		if ua != "" {
			headers["User-Agent"] = ua
		}
		if len(headers) > 0 {
			tr["headers"] = headers
		}
		return tr
	case model.NetHTTPUpgrade:
		tr := map[string]any{"type": "httpupgrade"}
		if path != "" {
			tr["path"] = path
		}
		if host != "" {
			tr["host"] = host
		}
		if ua != "" {
			tr["headers"] = map[string]any{"User-Agent": ua}
		}
		return tr
	case model.NetGRPC:
		tr := map[string]any{"type": "grpc"}
		if path != "" {
			tr["service_name"] = path
		}
		return tr
	}
	return nil
}

func singboxTLS(p *model.Profile, cfg *model.Config, always bool, allowUTLS bool) map[string]any {
	sec := p.SecurityName()
	if !always && sec != model.SecurityTLS && sec != model.SecurityReality {
		return nil
	}
	sni := firstNonEmpty(p.Sni, firstHostToken(p.Transport.Host), p.Transport.GrpcAuthority, p.Address)
	tls := map[string]any{"enabled": true}
	if sni != "" {
		tls["server_name"] = sni
	}
	if p.AllowInsecure {
		tls["insecure"] = true
	}
	if alpn := splitList(p.Alpn); len(alpn) > 0 {
		tls["alpn"] = alpn
	}
	if sec == model.SecurityReality {
		tls["reality"] = map[string]any{
			"enabled":    true,
			"public_key": p.PublicKey,
			"short_id":   p.ShortID,
		}
		delete(tls, "insecure")
		// sing-box 的 Reality 客户端必须启用 uTLS。
		if allowUTLS {
			fp := firstNonEmpty(p.Fingerprint, cfg.Core.DefFingerprint, "chrome")
			tls["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
		}
		return tls
	}
	if allowUTLS {
		if fp := firstNonEmpty(p.Fingerprint, cfg.Core.DefFingerprint); fp != "" {
			tls["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
		}
	}
	return tls
}

func applySingboxDomains(rule map[string]any, domains []string, addRuleSet func(string)) ([]string, bool) {
	var (
		ruleSets []string
		plain    []string
		suffixes []string
		keywords []string
		regexes  []string
	)
	for _, d := range domains {
		d = strings.TrimSpace(d)
		if d == "" || strings.HasPrefix(d, "#") {
			continue
		}
		lower := strings.ToLower(d)
		switch {
		case strings.HasPrefix(lower, "geosite:"):
			tag := "geosite-" + strings.TrimSpace(d[len("geosite:"):])
			ruleSets = append(ruleSets, tag)
			addRuleSet(tag)
		case strings.HasPrefix(lower, "domain:"):
			suffixes = append(suffixes, strings.TrimSpace(d[len("domain:"):]))
		case strings.HasPrefix(lower, "full:"):
			plain = append(plain, strings.TrimSpace(d[len("full:"):]))
		case strings.HasPrefix(lower, "keyword:"):
			keywords = append(keywords, strings.TrimSpace(d[len("keyword:"):]))
		case strings.HasPrefix(lower, "regexp:"):
			regexes = append(regexes, d[len("regexp:"):])
		default:
			suffixes = append(suffixes, d)
		}
	}
	ok := false
	if len(ruleSets) > 0 {
		rule["rule_set"] = ruleSets
		ok = true
	}
	if len(plain) > 0 {
		rule["domain"] = plain
		ok = true
	}
	if len(suffixes) > 0 {
		rule["domain_suffix"] = suffixes
		ok = true
	}
	if len(keywords) > 0 {
		rule["domain_keyword"] = keywords
		ok = true
	}
	if len(regexes) > 0 {
		rule["domain_regex"] = regexes
		ok = true
	}
	return ruleSets, ok
}

func applySingboxIPs(rule map[string]any, ips []string, addRuleSet func(string)) bool {
	var (
		cidrs    []string
		ruleSets []string
	)
	for _, ip := range ips {
		ip = strings.TrimSpace(ip)
		if ip == "" || strings.HasPrefix(ip, "#") {
			continue
		}
		lower := strings.ToLower(ip)
		if strings.HasPrefix(lower, "geoip:") {
			tag := "geoip-" + strings.TrimSpace(ip[len("geoip:"):])
			ruleSets = append(ruleSets, tag)
			addRuleSet(tag)
			continue
		}
		cidrs = append(cidrs, ip)
	}
	ok := false
	if len(ruleSets) > 0 {
		existing := ruleSets
		if prev, exists := rule["rule_set"]; exists {
			if prevList, ok := prev.([]string); ok {
				existing = append(prevList, ruleSets...)
			}
		}
		rule["rule_set"] = existing
		ok = true
	}
	if len(cidrs) > 0 {
		rule["ip_cidr"] = cidrs
		ok = true
	}
	return ok
}

// singboxDNS 生成 DNS 配置，返回配置以及是否存在本地解析服务器 tag "local"。
func singboxDNS(cfg *model.Config, addRuleSet func(string)) (map[string]any, bool, error) {
	d := cfg.DNS
	if d.CustomSingBoxEnabled && strings.TrimSpace(d.CustomSingBoxDNS) != "" {
		var obj map[string]any
		if err := json.Unmarshal([]byte(d.CustomSingBoxDNS), &obj); err != nil {
			return nil, false, fmt.Errorf("自定义 sing-box DNS 不是有效 JSON: %w", err)
		}
		if len(obj) > 0 {
			hasLocal := false
			if servers, ok := obj["servers"].([]any); ok {
				for _, s := range servers {
					if m, ok := s.(map[string]any); ok && m["tag"] == "local" {
						hasLocal = true
					}
				}
			}
			return obj, hasLocal, nil
		}
	}

	servers := []any{}
	hasLocal := false
	if bootstrap := strings.TrimSpace(d.BootstrapDNS); bootstrap != "" {
		if srv := singboxDNSServer(bootstrap, "local", "", ""); srv != nil {
			srv["tag"] = "local"
			servers = append(servers, srv)
			hasLocal = true
		}
	}

	directTags := []string{}
	for i, addr := range splitList(d.DirectDNS) {
		tag := fmt.Sprintf("direct-%d", i+1)
		srv := singboxDNSServer(addr, tag, "", "local")
		if srv == nil {
			continue
		}
		if hasLocal {
			srv["domain_resolver"] = "local"
		}
		servers = append(servers, srv)
		directTags = append(directTags, tag)
	}

	remoteTags := []string{}
	for i, addr := range splitList(d.RemoteDNS) {
		tag := fmt.Sprintf("remote-%d", i+1)
		srv := singboxDNSServer(addr, tag, model.TagProxy, "local")
		if srv == nil {
			continue
		}
		if hasLocal {
			srv["domain_resolver"] = "local"
		}
		servers = append(servers, srv)
		remoteTags = append(remoteTags, tag)
	}

	fakeIPTag := ""
	if d.FakeIP {
		fakeIPTag = "fakeip"
		servers = append(servers, map[string]any{
			"tag":         fakeIPTag,
			"type":        "fakeip",
			"inet4_range": d.FakeIPRange,
		})
	}

	rules := []any{}
	if len(directTags) > 0 && len(remoteTags) > 0 {
		addRuleSet("geosite-cn")
		addRuleSet("geosite-private")
		rules = append(rules, map[string]any{
			"action":   "route",
			"rule_set": []string{"geosite-cn", "geosite-private"},
			"server":   directTags[0],
		})
	}
	if d.FakeIP && fakeIPTag != "" {
		// 匹配直连列表之外的 A 记录返回 FakeIP，其余类型继续走真实 DNS。
		rules = append(rules, map[string]any{
			"action":     "route",
			"query_type": []string{"A"},
			"server":     fakeIPTag,
		})
	}

	finalTag := ""
	switch {
	case len(remoteTags) > 0:
		finalTag = remoteTags[0]
	case len(directTags) > 0:
		finalTag = directTags[0]
	case hasLocal:
		finalTag = "local"
	}
	if finalTag == "" && len(servers) == 0 {
		return map[string]any{
			"servers": []any{map[string]any{"tag": "local", "type": "local"}},
			"final":   "local",
		}, true, nil
	}

	dns := map[string]any{
		"servers": servers,
	}
	if finalTag != "" {
		dns["final"] = finalTag
	}
	if len(rules) > 0 {
		dns["rules"] = rules
	}
	if d.BlockAAAA {
		dns["strategy"] = "ipv4_only"
	} else if s := strings.TrimSpace(cfg.Routing.DomainStrategy4SingBox); s != "" {
		dns["strategy"] = s
	}
	return dns, hasLocal, nil
}

// singboxDNSServer 根据常见 DNS 地址格式构造 sing-box 1.12+ 的 typed DNS 服务器。
func singboxDNSServer(raw, tag, detour, resolver string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	srv := map[string]any{"tag": tag}
	setDetour := func() {
		if detour != "" {
			srv["detour"] = detour
		}
		if resolver != "" {
			srv["domain_resolver"] = resolver
		}
	}

	lower := strings.ToLower(raw)
	if lower == "local" || lower == "system" {
		srv["type"] = "local"
		return srv
	}

	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return nil
		}
		host := u.Hostname()
		portStr := u.Port()
		port := 0
		if portStr != "" {
			port, _ = strconv.Atoi(portStr)
		}
		switch strings.ToLower(u.Scheme) {
		case "udp":
			srv["type"] = "udp"
			srv["server"] = host
			if port > 0 && port != 53 {
				srv["server_port"] = port
			}
		case "tcp":
			srv["type"] = "tcp"
			srv["server"] = host
			if port > 0 && port != 53 {
				srv["server_port"] = port
			}
		case "tls", "dot":
			srv["type"] = "tls"
			srv["server"] = host
			srv["server_port"] = portOrDefault(port, 853)
		case "quic", "doq":
			srv["type"] = "quic"
			srv["server"] = host
			srv["server_port"] = portOrDefault(port, 853)
		case "h3":
			srv["type"] = "h3"
			srv["server"] = host
			srv["server_port"] = portOrDefault(port, 443)
			if u.Path != "" && u.Path != "/" {
				srv["path"] = u.Path
			}
		case "https", "http":
			if strings.HasPrefix(lower, "https") {
				srv["type"] = "https"
			} else {
				srv["type"] = "http"
			}
			srv["server"] = host
			srv["server_port"] = portOrDefault(port, 443)
			path := u.Path
			if path == "" || path == "/" {
				path = "/dns-query"
			}
			srv["path"] = path
		default:
			return nil
		}
		if !isValidIP(host) {
			setDetour()
		} else {
			if detour != "" {
				srv["detour"] = detour
			}
		}
		return srv
	}

	// 纯 IP 或 host[:port]
	host := raw
	port := 0
	if h, p, err := net.SplitHostPort(raw); err == nil {
		host = h
		port, _ = strconv.Atoi(p)
	}
	srv["type"] = "udp"
	srv["server"] = host
	if port > 0 && port != 53 {
		srv["server_port"] = port
	}
	if detour != "" {
		srv["detour"] = detour
	}
	return srv
}

func portOrDefault(port, def int) int {
	if port > 0 {
		return port
	}
	return def
}
