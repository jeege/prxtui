package subscription

import (
	"encoding/base64"
	"strings"
	"testing"

	"prxtui/internal/model"
)

func TestParseClashYAML(t *testing.T) {
	content := `
port: 7890
proxies:
  - name: "HK VMess"
    type: vmess
    server: hk.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    alterId: 0
    cipher: auto
    udp: true
    tls: true
    servername: hk.example.com
    network: ws
    ws-opts:
      path: /ray
      headers:
        Host: hk.example.com
  - name: "JP Trojan"
    type: trojan
    server: jp.example.com
    port: 443
    password: secret
    sni: jp.example.com
    skip-cert-verify: true
    alpn:
      - h2
      - http/1.1
  - name: "US VLESS Reality"
    type: vless
    server: us.example.com
    port: 443
    uuid: 22222222-3333-4444-5555-666666666666
    flow: xtls-rprx-vision
    tls: true
    servername: www.microsoft.com
    client-fingerprint: chrome
    reality-opts:
      public-key: PUBKEY123
      short-id: abcd
    network: tcp
  - name: "SS Node"
    type: ss
    server: ss.example.com
    port: 8388
    cipher: aes-256-gcm
    password: ss-password
  - name: "H2 Node"
    type: hysteria2
    server: h2.example.com
    port: 8443
    password: h2pass
    obfs: salamander
    obfs-password: obfs
    sni: h2.example.com
proxy-groups:
  - name: Proxy
    type: select
    proxies:
      - HK VMess
`
	profiles, err := parseClashYAML(content)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 5 {
		t.Fatalf("expected 5 profiles, got %d: %+v", len(profiles), profiles)
	}
	hk := profiles[0]
	if hk.ConfigType != model.TypeVMess || hk.Address != "hk.example.com" || hk.Transport.Path != "/ray" || hk.Transport.Host != "hk.example.com" || hk.StreamSecurity != "tls" {
		t.Fatalf("vmess clash wrong: %+v", hk)
	}
	jp := profiles[1]
	if jp.ConfigType != model.TypeTrojan || !jp.AllowInsecure || jp.Alpn != "h2,http/1.1" {
		t.Fatalf("trojan clash wrong: %+v", jp)
	}
	us := profiles[2]
	if us.StreamSecurity != "reality" || us.PublicKey != "PUBKEY123" || us.ShortID != "abcd" || us.Proto.Flow != "xtls-rprx-vision" {
		t.Fatalf("vless clash wrong: %+v", us)
	}
	h2 := profiles[4]
	if h2.ConfigType != model.TypeHysteria2 || h2.Proto.SalamanderPass != "obfs" || h2.Password != "h2pass" {
		t.Fatalf("hy2 clash wrong: %+v", h2)
	}
}

func TestParseSIP008(t *testing.T) {
	content := `{"version":1,"servers":[{"id":"1","remarks":"SS1","server":"1.2.3.4","server_port":8388,"method":"chacha20-ietf-poly1305","password":"pw"}]}`
	profiles, err := ParseContent(content)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles[0].Remarks != "SS1" || profiles[0].Proto.SsMethod != "chacha20-ietf-poly1305" {
		t.Fatalf("sip008 wrong: %+v", profiles)
	}
}

func TestParseAndFilter(t *testing.T) {
	links := "vless://u@a.example.com:443?security=tls#香港 01\ntrojan://p@b.example.com:443#日本 02\n"
	content := base64.StdEncoding.EncodeToString([]byte(links))
	sub := model.Subscription{ID: "sub1", Remarks: "test", Filter: "香港|HK"}
	profiles, err := ParseAndFilter(content, sub)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || !strings.Contains(profiles[0].Remarks, "香港") {
		t.Fatalf("filter wrong: %+v", profiles)
	}
	if profiles[0].SubID != "sub1" || !profiles[0].IsSub {
		t.Fatalf("sub meta wrong: %+v", profiles[0])
	}
}

func TestMergeIntoPreservesID(t *testing.T) {
	old := []model.Profile{{
		ID: "keepme", ConfigType: model.TypeVLESS, Address: "a.example.com", Port: 443,
		Password: "u", SubID: "sub1", IsSub: true, Delay: 88, Remarks: "old",
	}, {
		ID: "other", ConfigType: model.TypeTrojan, Address: "x.example.com", Port: 443, Password: "p",
	}}
	parsed := []model.Profile{{
		ConfigType: model.TypeVLESS, Address: "a.example.com", Port: 443, Password: "u",
		SubID: "sub1", IsSub: true, Remarks: "new",
	}}
	merged := MergeInto(old, "sub1", parsed)
	if len(merged) != 2 {
		t.Fatalf("merged len = %d", len(merged))
	}
	if merged[0].ID != "other" {
		t.Fatalf("non-sub profile should be kept first: %+v", merged)
	}
	if merged[1].ID != "keepme" || merged[1].Delay != 88 {
		t.Fatalf("id/delay not preserved: %+v", merged[1])
	}
}
