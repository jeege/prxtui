package link

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"prxtui/internal/model"
)

func TestParseVLESSReality(t *testing.T) {
	raw := "vless://11111111-2222-3333-4444-555555555555@example.com:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=ABCDEF123&sid=6ba8&spx=%2F&type=tcp&headerType=none#%E9%A6%99%E6%B8%AF%E8%8A%82%E7%82%B9"
	p, err := ParseShareLink(raw)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if p.ConfigType != model.TypeVLESS || p.Address != "example.com" || p.Port != 443 {
		t.Fatalf("unexpected basic fields: %+v", p)
	}
	if p.Remarks != "香港节点" {
		t.Fatalf("remark = %q", p.Remarks)
	}
	if p.Password != "11111111-2222-3333-4444-555555555555" || p.Proto.Flow != "xtls-rprx-vision" {
		t.Fatalf("credential/flow wrong: %+v", p)
	}
	if p.StreamSecurity != "reality" || p.PublicKey != "ABCDEF123" || p.ShortID != "6ba8" || p.Sni != "www.microsoft.com" || p.Fingerprint != "chrome" {
		t.Fatalf("reality fields wrong: %+v", p)
	}
	uri, err := ToShareURI(p)
	if err != nil {
		t.Fatalf("to uri: %v", err)
	}
	p2, err := ParseShareLink(uri)
	if err != nil {
		t.Fatalf("reparse: %v", err)
	}
	if p2.Address != p.Address || p2.Port != p.Port || p2.Password != p.Password || p2.PublicKey != p.PublicKey || p2.ShortID != p.ShortID || p2.Proto.Flow != p.Proto.Flow || p2.Remarks != p.Remarks {
		t.Fatalf("round trip mismatch:\n%+v\n%+v\nuri=%s", p, p2, uri)
	}
}

func TestParseVLESSWS(t *testing.T) {
	raw := "vless://uuid-1@1.2.3.4:8443?encryption=none&security=tls&sni=cdn.example.com&type=ws&host=cdn.example.com&path=%2Fws%3Fed%3D2048#WS"
	p, err := ParseShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.Network != model.NetWS || p.Transport.Host != "cdn.example.com" || p.Transport.Path != "/ws?ed=2048" {
		t.Fatalf("ws fields wrong: %+v", p)
	}
	if p.StreamSecurity != "tls" || p.Sni != "cdn.example.com" {
		t.Fatalf("tls fields wrong: %+v", p)
	}
}

func TestParseVMessBase64(t *testing.T) {
	obj := map[string]any{
		"v": "2", "ps": "test-vmess", "add": "v.example.com", "port": "443",
		"id": "abcd-uuid", "aid": "0", "scy": "auto", "net": "ws",
		"type": "none", "host": "v.example.com", "path": "/ray", "tls": "tls",
		"sni": "v.example.com", "alpn": "h2,http/1.1", "fp": "chrome",
	}
	data, _ := json.Marshal(obj)
	raw := "vmess://" + base64.StdEncoding.EncodeToString(data)
	p, err := ParseShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.Address != "v.example.com" || p.Port != 443 || p.Password != "abcd-uuid" {
		t.Fatalf("basic wrong: %+v", p)
	}
	if p.Network != model.NetWS || p.Transport.Path != "/ray" || p.StreamSecurity != "tls" || p.Alpn != "h2,http/1.1" {
		t.Fatalf("transport wrong: %+v", p)
	}
	uri, err := ToShareURI(p)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := ParseShareLink(uri)
	if err != nil {
		t.Fatal(err)
	}
	if p2.Address != p.Address || p2.Port != p.Port || p2.Password != p.Password || p2.Transport.Path != p.Transport.Path || p2.Remarks != p.Remarks {
		t.Fatalf("roundtrip mismatch: %+v vs %+v", p, p2)
	}
}

func TestParseVMessStdURI(t *testing.T) {
	raw := "vmess://11111111-2222-3333-4444-555555555555@example.com:443?encryption=auto&security=tls&sni=example.com&type=grpc&serviceName=svc&mode=multi#g"
	p, err := ParseShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.Network != model.NetGRPC || p.Transport.GrpcServiceName != "svc" || p.Transport.GrpcMode != "multi" {
		t.Fatalf("grpc wrong: %+v", p)
	}
}

func TestParseShadowsocks(t *testing.T) {
	// SIP002
	ui := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:pass word"))
	raw := "ss://" + ui + "@ss.example.com:8388#SSNode"
	p, err := ParseShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.Proto.SsMethod != "aes-256-gcm" || p.Password != "pass word" || p.Address != "ss.example.com" || p.Port != 8388 || p.Remarks != "SSNode" {
		t.Fatalf("ss wrong: %+v", p)
	}
	uri, _ := ToShareURI(p)
	p2, err := ParseShareLink(uri)
	if err != nil {
		t.Fatal(err)
	}
	if p2.Proto.SsMethod != p.Proto.SsMethod || p2.Password != p.Password || p2.Address != p.Address {
		t.Fatalf("roundtrip: %+v vs %+v (%s)", p, p2, uri)
	}
	// legacy
	raw2 := "ss://" + base64.StdEncoding.EncodeToString([]byte("chacha20-ietf-poly1305:pwd@1.2.3.4:443")) + "#legacy"
	p3, err := ParseShareLink(raw2)
	if err != nil {
		t.Fatal(err)
	}
	if p3.Address != "1.2.3.4" || p3.Port != 443 || p3.Password != "pwd" {
		t.Fatalf("legacy ss wrong: %+v", p3)
	}
}

func TestParseShadowsocksPlugin(t *testing.T) {
	ui := base64.RawURLEncoding.EncodeToString([]byte("aes-128-gcm:pw"))
	raw := "ss://" + ui + "@example.com:443/?plugin=" + urlQueryEscape("v2ray-plugin;mode=websocket;tls;host=cdn.example.com;path=/ws") + "#ws-ss"
	p, err := ParseShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.Network != model.NetWS || p.StreamSecurity != "tls" || p.Transport.Host != "cdn.example.com" || p.Transport.Path != "/ws" {
		t.Fatalf("plugin mapping wrong: %+v", p)
	}
}

func urlQueryEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, ";", "%3B"), "=", "%3D")
}

func TestParseTrojanHysteria2TUIC(t *testing.T) {
	p, err := ParseShareLink("trojan://secret@trojan.example.com:443?security=tls&sni=trojan.example.com&type=ws&path=%2Ft#T")
	if err != nil {
		t.Fatal(err)
	}
	if p.ConfigType != model.TypeTrojan || p.Password != "secret" || p.Network != model.NetWS || p.Sni != "trojan.example.com" || p.StreamSecurity != "tls" {
		t.Fatalf("trojan wrong: %+v", p)
	}
	h, err := ParseShareLink("hy2://letmein@h2.example.com:8443?sni=h2.example.com&insecure=1&obfs=salamander&obfs-password=obfspw&mport=20000-30000#H2")
	if err != nil {
		t.Fatal(err)
	}
	if h.ConfigType != model.TypeHysteria2 || h.Port != 8443 || h.Password != "letmein" || !h.AllowInsecure || h.Proto.SalamanderPass != "obfspw" || h.Proto.Ports != "20000-30000" {
		t.Fatalf("hy2 wrong: %+v", h)
	}
	tuic, err := ParseShareLink("tuic://uuid-1:pw@t.example.com:443?congestion_control=bbr&alpn=h3&sni=t.example.com&allow_insecure=1#TUIC")
	if err != nil {
		t.Fatal(err)
	}
	if tuic.ConfigType != model.TypeTUIC || tuic.Username != "uuid-1" || tuic.Password != "pw" || tuic.Proto.CongestionControl != "bbr" || !tuic.AllowInsecure {
		t.Fatalf("tuic wrong: %+v", tuic)
	}
}

func TestParseSocksAndOthers(t *testing.T) {
	p, err := ParseShareLink("socks://" + base64.RawURLEncoding.EncodeToString([]byte("user:pass")) + "@1.2.3.4:1080#S")
	if err != nil {
		t.Fatal(err)
	}
	if p.Username != "user" || p.Password != "pass" || p.Address != "1.2.3.4" || p.Port != 1080 {
		t.Fatalf("socks wrong: %+v", p)
	}
	wg, err := ParseShareLink("wireguard://privkey@wg.example.com:51820?publickey=pubkey&address=172.16.0.2/32&mtu=1420#WG")
	if err != nil {
		t.Fatal(err)
	}
	if wg.ConfigType != model.TypeWireGuard || wg.Proto.WgPublicKey != "pubkey" || wg.Proto.WgMtu != 1420 {
		t.Fatalf("wg wrong: %+v", wg)
	}
	an, err := ParseShareLink("anytls://passwd@a.example.com:443?sni=a.example.com&insecure=1#Any")
	if err != nil {
		t.Fatal(err)
	}
	if an.ConfigType != model.TypeAnytls || an.Password != "passwd" || an.Port != 443 {
		t.Fatalf("anytls wrong: %+v", an)
	}
	nv, err := ParseShareLink("naive+quic://user:pass@n.example.com:443#Naive")
	if err != nil {
		t.Fatal(err)
	}
	if nv.ConfigType != model.TypeNaive || nv.Username != "user" || nv.Password != "pass" || !nv.Proto.NaiveQuic {
		t.Fatalf("naive wrong: %+v", nv)
	}
}

func TestParseBatchBase64(t *testing.T) {
	links := []string{
		"vless://u1@a.example.com:443?security=tls&type=tcp#A",
		"trojan://p2@b.example.com:443#B",
	}
	data := strings.Join(links, "\n")
	batch := base64.StdEncoding.EncodeToString([]byte(data))
	profiles, errs := ParseBatch(batch)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if len(profiles) != 2 || profiles[0].Remarks != "A" || profiles[1].Remarks != "B" {
		t.Fatalf("batch wrong: %+v", profiles)
	}
}

func TestParseShareLinkRejectsHTTP(t *testing.T) {
	if _, err := ParseShareLink("https://example.com/sub"); err == nil {
		t.Fatal("expected error for http(s) link")
	}
}
