package core

import (
	"encoding/json"
	"strings"
	"testing"

	"prxtui/internal/model"
)

func testInput(active model.Profile) BuildInput {
	cfg := model.DefaultConfig()
	routings := model.DefaultRoutings()
	routing := routings[0].Clone()
	profiles := []model.Profile{active}
	return BuildInput{
		Config:   cfg,
		Profiles: profiles,
		Active:   &profiles[0],
		Routing:  &routing,
	}
}

func decodeJSON(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, string(data))
	}
	return m
}

func TestBuildXrayVLESSReality(t *testing.T) {
	p := model.Profile{
		ID: "n1", ConfigType: model.TypeVLESS, Remarks: "US Reality",
		Address: "us.example.com", Port: 443, Password: "uuid-1",
		Network: model.NetRaw, StreamSecurity: model.SecurityReality,
		Sni: "www.microsoft.com", PublicKey: "PUBKEY", ShortID: "abcd",
		Proto: model.ProtocolExtra{Flow: "xtls-rprx-vision"},
	}
	in := testInput(p)
	core, data, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if core != model.CoreXray {
		t.Fatalf("core = %s, want xray", core)
	}
	root := decodeJSON(t, data)
	if root["metrics"] == nil || root["stats"] == nil || root["policy"] == nil {
		t.Fatalf("statistics config missing: %v", root)
	}
	routing := root["routing"].(map[string]any)
	rules := routing["rules"].([]any)
	if len(rules) < 4 {
		t.Fatalf("unexpected rules: %v", rules)
	}
	// 最后一条规则为兜底规则
	last := rules[len(rules)-1].(map[string]any)
	if last["outboundTag"] != model.TagProxy {
		t.Fatalf("final rule = %v", last)
	}
	outbounds := root["outbounds"].([]any)
	proxy := outbounds[0].(map[string]any)
	if proxy["protocol"] != "vless" {
		t.Fatalf("proxy protocol = %v", proxy["protocol"])
	}
	ss := proxy["streamSettings"].(map[string]any)
	if ss["security"] != "reality" {
		t.Fatalf("stream security = %v", ss["security"])
	}
	rs := ss["realitySettings"].(map[string]any)
	if rs["publicKey"] != "PUBKEY" || rs["shortId"] != "abcd" {
		t.Fatalf("reality settings = %v", rs)
	}
	inbounds := root["inbounds"].([]any)
	ib := inbounds[0].(map[string]any)
	if ib["protocol"] != "mixed" || ib["port"].(float64) != 10808 {
		t.Fatalf("inbound = %v", ib)
	}
	if root["dns"] == nil {
		t.Fatal("dns missing")
	}
}

func TestBuildSingBoxForSingBoxOnlyProtocols(t *testing.T) {
	cases := []struct {
		name string
		p    model.Profile
	}{
		{"tuic", model.Profile{ID: "t1", ConfigType: model.TypeTUIC, Address: "t.example.com", Port: 443, Username: "u", Password: "p"}},
		{"anytls", model.Profile{ID: "t2", ConfigType: model.TypeAnytls, Address: "a.example.com", Port: 443, Password: "p"}},
		{"naive", model.Profile{ID: "t3", ConfigType: model.TypeNaive, Address: "n.example.com", Port: 443, Username: "u", Password: "p"}},
		{"ss-plugin", model.Profile{ID: "t4", ConfigType: model.TypeShadowsocks, Address: "s.example.com", Port: 443, Password: "p", Network: model.NetWS, StreamSecurity: model.SecurityTLS, Proto: model.ProtocolExtra{SsMethod: "aes-256-gcm"}, Transport: model.TransportExtra{Path: "/ws", Host: "s.example.com"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := testInput(tc.p)
			core, data, err := Build(in)
			if err != nil {
				t.Fatal(err)
			}
			if core != model.CoreSingBox {
				t.Fatalf("core = %s, want sing-box", core)
			}
			root := decodeJSON(t, data)
			if root["route"] == nil || root["experimental"] == nil || root["dns"] == nil {
				t.Fatalf("missing sections: %v", root)
			}
			route := root["route"].(map[string]any)
			ruleSet := route["rule_set"].([]any)
			found := false
			for _, rs := range ruleSet {
				m := rs.(map[string]any)
				if strings.Contains(m["url"].(string), "sing-box-rules/rule-set-geosite/geosite-cn.srs") {
					found = true
				}
			}
			if !found {
				t.Fatalf("geosite-cn ruleset not found: %v", ruleSet)
			}
			exp := root["experimental"].(map[string]any)
			clash := exp["clash_api"].(map[string]any)
			if clash["external_controller"] != "127.0.0.1:9090" {
				t.Fatalf("clash api = %v", clash)
			}
		})
	}
}

func TestRuleSpecificOutboundAddsExtraOutbound(t *testing.T) {
	cfg := model.DefaultConfig()
	active := model.Profile{ID: "a", ConfigType: model.TypeTrojan, Remarks: "A", Address: "a.example.com", Port: 443, Password: "p"}
	extra := model.Profile{ID: "b", ConfigType: model.TypeTrojan, Remarks: "B", Address: "b.example.com", Port: 443, Password: "p"}
	routing := model.RoutingItem{
		ID: "r", Remarks: "custom", Enabled: true, IsActive: true,
		Rules: []model.Rule{
			{ID: "1", OutboundTag: "b", Domain: []string{"full:special.example.com"}, Enabled: true},
		},
	}
	in := BuildInput{Config: cfg, Profiles: []model.Profile{active, extra}, Active: &active, Routing: &routing}

	_, xr, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	root := decodeJSON(t, xr)
	outbounds := root["outbounds"].([]any)
	found := false
	for _, ob := range outbounds {
		m := ob.(map[string]any)
		if m["tag"] == "proxy-b" {
			found = true
		}
	}
	if !found {
		t.Fatalf("extra outbound not generated: %v", outbounds)
	}

	_, sb, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	sbRoot := decodeJSON(t, sb)
	sbOutbounds := sbRoot["outbounds"].([]any)
	found = false
	for _, ob := range sbOutbounds {
		m := ob.(map[string]any)
		if m["tag"] == "proxy-b" {
			found = true
		}
	}
	if !found {
		t.Fatalf("sing-box extra outbound not generated: %v", sbOutbounds)
	}
}

func TestRuleModesAndTun(t *testing.T) {
	p := model.Profile{ID: "a", ConfigType: model.TypeVMess, Address: "a.example.com", Port: 443, Password: "uuid", Network: model.NetWS, Transport: model.TransportExtra{Path: "/x"}}
	in := testInput(p)
	in.Config.RuleMode = model.RuleModeGlobal
	in.Config.Tun.Enable = true
	core, data, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if core != model.CoreXray {
		t.Fatalf("core = %s", core)
	}
	root := decodeJSON(t, data)
	inbounds := root["inbounds"].([]any)
	if len(inbounds) != 2 {
		t.Fatalf("expected mixed + tun inbound: %v", inbounds)
	}
	if inbounds[1].(map[string]any)["protocol"] != "tun" {
		t.Fatalf("tun inbound missing: %v", inbounds[1])
	}
	rules := root["routing"].(map[string]any)["rules"].([]any)
	last := rules[len(rules)-1].(map[string]any)
	if last["outboundTag"] != model.TagProxy {
		t.Fatalf("global mode final should be proxy: %v", last)
	}

	// sing-box TUN
	in2 := testInput(p)
	in2.Active.CoreType = model.CoreSingBox
	in2.Config.Tun.Enable = true
	in2.Config.RuleMode = model.RuleModeDirect
	_, sb, err := Build(in2)
	if err != nil {
		t.Fatal(err)
	}
	sbRoot := decodeJSON(t, sb)
	route := sbRoot["route"].(map[string]any)
	if route["final"] != model.TagDirect {
		t.Fatalf("direct mode final = %v", route["final"])
	}
	sbInbounds := sbRoot["inbounds"].([]any)
	if len(sbInbounds) != 2 || sbInbounds[1].(map[string]any)["type"] != "tun" {
		t.Fatalf("sing-box tun inbound missing: %v", sbInbounds)
	}
}

func TestCustomDNSInvalidJSON(t *testing.T) {
	p := model.Profile{ID: "a", ConfigType: model.TypeTrojan, Address: "a.example.com", Port: 443, Password: "p"}
	in := testInput(p)
	in.Config.DNS.CustomXrayEnabled = true
	in.Config.DNS.CustomXrayDNS = "{invalid"
	if _, _, err := Build(in); err == nil {
		t.Fatal("expected error for invalid custom xray dns")
	}
}

func TestDNSHostnamesExtraction(t *testing.T) {
	hosts := dnsServerHostnames("https://cloudflare-dns.com/dns-query", "223.5.5.5,https://doh.pub/dns-query")
	if len(hosts) != 2 || hosts[0] != "cloudflare-dns.com" || hosts[1] != "doh.pub" {
		t.Fatalf("hosts = %v", hosts)
	}
}
