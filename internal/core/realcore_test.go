package core

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"prxtui/internal/model"
)

// TestDownloadCores 仅在显式设置 PRXTUI_TEST_HOME 时下载真实核心，用于本地验证。
func TestDownloadCores(t *testing.T) {
	home := os.Getenv("PRXTUI_TEST_HOME")
	if home == "" {
		t.Skip("未设置 PRXTUI_TEST_HOME")
	}
	for _, coreType := range []string{model.CoreXray, model.CoreSingBox} {
		version, path, err := UpdateCore(coreType, home, nil)
		if err != nil {
			t.Fatalf("download %s: %v", coreType, err)
		}
		t.Logf("%s %s -> %s", coreType, version, path)
	}
}

// TestRealCoreStartStop 使用真实核心验证进程启动、端口监听与停止。
func TestRealCoreStartStop(t *testing.T) {
	home := os.Getenv("PRXTUI_TEST_HOME")
	if home == "" {
		t.Skip("未设置 PRXTUI_TEST_HOME")
	}
	for _, wantCore := range []string{model.CoreXray, model.CoreSingBox} {
		if _, err := FindBinary(model.DefaultConfig(), home, wantCore); err != nil {
			t.Skipf("%s 未下载: %v", wantCore, err)
		}
		wantCore := wantCore
		t.Run(wantCore, func(t *testing.T) {
			p := model.Profile{
				ID: "probe", ConfigType: model.TypeTrojan, Remarks: "probe",
				Address: "127.0.0.1", Port: 1, Password: "secret",
				Network: model.NetRaw, StreamSecurity: model.SecurityTLS, Sni: "example.com", AllowInsecure: true,
			}
			in := testInput(p)
			in.Core = wantCore
			in.Config.Inbound.Port = 21080
			in.Config.MetricsPort = 21111
			in.Config.ClashAPIPort = 19090
			m := NewManager(home)
			defer func() { _ = m.Stop() }()
			coreType, err := m.Start(in)
			if err != nil {
				t.Fatalf("start failed: %v\nlogs: %v", err, m.Logs())
			}
			if coreType != wantCore {
				t.Fatalf("core = %s, want %s", coreType, wantCore)
			}
			if !m.Running() {
				t.Fatal("core not running")
			}
			var conn net.Conn
			for i := 0; i < 40; i++ {
				conn, err = net.DialTimeout("tcp", "127.0.0.1:21080", 200*time.Millisecond)
				if err == nil {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if err != nil {
				t.Fatalf("inbound not listening: %v\nlogs: %v", err, m.Logs())
			}
			conn.Close()
			if err := m.Stop(); err != nil {
				t.Fatalf("stop failed: %v", err)
			}
			if m.Running() {
				t.Fatal("core still running after stop")
			}
		})
	}
}

func validationProfiles() []model.Profile {
	return []model.Profile{
		{
			ID: "vless-reality", ConfigType: model.TypeVLESS, Remarks: "vless-reality",
			Address: "example.com", Port: 443, Password: "11111111-2222-3333-4444-555555555555",
			Network: model.NetRaw, StreamSecurity: model.SecurityReality,
			Sni: "www.microsoft.com", PublicKey: "jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0", ShortID: "0123abcd",
			Proto: model.ProtocolExtra{Flow: "xtls-rprx-vision"},
		},
		{
			ID: "vmess-ws-tls", ConfigType: model.TypeVMess, Remarks: "vmess-ws-tls",
			Address: "example.com", Port: 443, Password: "11111111-2222-3333-4444-555555555555",
			Network: model.NetWS, StreamSecurity: model.SecurityTLS, Sni: "example.com",
			Proto:     model.ProtocolExtra{VmessSecurity: "auto"},
			Transport: model.TransportExtra{Host: "example.com", Path: "/ray"},
		},
		{
			ID: "vmess-raw-http", ConfigType: model.TypeVMess, Remarks: "vmess-raw-http",
			Address: "example.com", Port: 80, Password: "11111111-2222-3333-4444-555555555555",
			Network: model.NetRaw, Proto: model.ProtocolExtra{VmessSecurity: "auto"},
			Transport: model.TransportExtra{Host: "example.com", Path: "/path", RawHeaderType: "http"},
		},
		{
			ID: "vless-grpc", ConfigType: model.TypeVLESS, Remarks: "vless-grpc",
			Address: "example.com", Port: 443, Password: "11111111-2222-3333-4444-555555555555",
			Network: model.NetGRPC, StreamSecurity: model.SecurityTLS, Sni: "example.com",
			Transport: model.TransportExtra{GrpcServiceName: "grpc-svc", GrpcMode: "gun"},
		},
		{
			ID: "vless-httpupgrade", ConfigType: model.TypeVLESS, Remarks: "vless-httpupgrade",
			Address: "example.com", Port: 443, Password: "11111111-2222-3333-4444-555555555555",
			Network: model.NetHTTPUpgrade, StreamSecurity: model.SecurityTLS, Sni: "example.com",
			Transport: model.TransportExtra{Host: "example.com", Path: "/up"},
		},
		{
			ID: "vless-xhttp", ConfigType: model.TypeVLESS, Remarks: "vless-xhttp",
			Address: "example.com", Port: 443, Password: "11111111-2222-3333-4444-555555555555",
			Network: model.NetXHTTP, StreamSecurity: model.SecurityTLS, Sni: "example.com",
			Transport: model.TransportExtra{Host: "example.com", Path: "/x", XhttpMode: "auto"},
		},
		{
			ID: "trojan-tls", ConfigType: model.TypeTrojan, Remarks: "trojan-tls",
			Address: "example.com", Port: 443, Password: "secret",
			Network: model.NetRaw, StreamSecurity: model.SecurityTLS, Sni: "example.com",
			Alpn: "h2,http/1.1",
		},
		{
			ID: "ss", ConfigType: model.TypeShadowsocks, Remarks: "ss",
			Address: "example.com", Port: 8388, Password: "ss-password",
			Network: model.NetRaw, Proto: model.ProtocolExtra{SsMethod: "aes-256-gcm"},
		},
		{
			ID: "ss-plugin", ConfigType: model.TypeShadowsocks, Remarks: "ss-plugin",
			Address: "example.com", Port: 443, Password: "ss-password",
			Network: model.NetWS, StreamSecurity: model.SecurityTLS,
			Proto: model.ProtocolExtra{SsMethod: "aes-256-gcm"}, Transport: model.TransportExtra{Path: "/ws", Host: "example.com"},
		},
		{
			ID: "hysteria2", ConfigType: model.TypeHysteria2, Remarks: "hysteria2",
			Address: "example.com", Port: 8443, Password: "hy2-pass",
			StreamSecurity: model.SecurityTLS, Sni: "example.com",
			Proto: model.ProtocolExtra{ObfsType: "salamander", SalamanderPass: "obfs-pass", UpMbps: 20, DownMbps: 100},
		},
		{
			ID: "tuic", ConfigType: model.TypeTUIC, Remarks: "tuic",
			Address: "example.com", Port: 8443, Username: "11111111-2222-3333-4444-555555555555", Password: "tuic-pass",
			StreamSecurity: model.SecurityTLS, Sni: "example.com",
			Proto: model.ProtocolExtra{CongestionControl: "bbr", UdpRelayMode: "native"},
		},
		{
			ID: "anytls", ConfigType: model.TypeAnytls, Remarks: "anytls",
			Address: "example.com", Port: 443, Password: "anytls-pass",
			StreamSecurity: model.SecurityTLS, Sni: "example.com",
		},
		{
			ID: "naive", ConfigType: model.TypeNaive, Remarks: "naive",
			Address: "example.com", Port: 443, Username: "user", Password: "pass",
			StreamSecurity: model.SecurityTLS, Sni: "example.com",
		},
		{
			ID: "wireguard", ConfigType: model.TypeWireGuard, Remarks: "wireguard",
			Address: "example.com", Port: 51820, Password: "eCtXsJZ27+4PbhDkHnB923tkUn2Gj59wZw5wFA75MnU=",
			Proto: model.ProtocolExtra{
				WgPublicKey:     "bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=",
				WgInterfaceAddr: "172.16.0.2/32", WgMtu: 1420,
			},
		},
		{
			ID: "socks", ConfigType: model.TypeSocks, Remarks: "socks",
			Address: "example.com", Port: 1080, Username: "u", Password: "p",
		},
		{
			ID: "http", ConfigType: model.TypeHTTP, Remarks: "http",
			Address: "example.com", Port: 8080, Username: "u", Password: "p",
		},
	}
}

func TestRealCoreConfigValidation(t *testing.T) {
	binDir := os.Getenv("PRXTUI_CORE_BIN_DIR")
	if binDir == "" {
		t.Skip("未设置 PRXTUI_CORE_BIN_DIR")
	}
	xrayBin := filepath.Join(binDir, "xray")
	sbBin := filepath.Join(binDir, "sing-box")
	if _, err := os.Stat(xrayBin); err != nil {
		xrayBin = ""
	}
	if _, err := os.Stat(sbBin); err != nil {
		sbBin = ""
	}
	if xrayBin == "" && sbBin == "" {
		t.Skip("目录中未找到 xray 或 sing-box")
	}
	dir := t.TempDir()
	validate := func(t *testing.T, name string, in BuildInput) {
		t.Helper()
		core, data, err := Build(in)
		if err != nil {
			t.Fatal(err)
		}
		cfgFile := filepath.Join(dir, name+".json")
		if err := os.WriteFile(cfgFile, data, 0o600); err != nil {
			t.Fatal(err)
		}
		var cmd *exec.Cmd
		if core == model.CoreXray {
			cmd = exec.Command(xrayBin, "run", "-test", "-c", cfgFile)
			cmd.Env = append(os.Environ(), "XRAY_LOCATION_ASSET="+binDir)
		} else {
			cmd = exec.Command(sbBin, "check", "-c", cfgFile)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s check failed: %v\n%s\nconfig:\n%s", core, err, string(out), string(data))
		}
		if code := cmd.ProcessState.ExitCode(); code != 0 {
			t.Fatalf("exit code %d:\n%s", code, string(out))
		}
		if strings.Contains(strings.ToLower(string(out)), "error") && core == model.CoreSingBox {
			t.Logf("sing-box output: %s", string(out))
		}
	}

	for _, p := range validationProfiles() {
		p := p
		for _, wantCore := range []string{model.CoreXray, model.CoreSingBox} {
			if wantCore == model.CoreXray && (!CanUseXray(&p) || xrayBin == "") {
				continue
			}
			if wantCore == model.CoreSingBox && (!model.SupportsSingBox(p.ConfigType) || sbBin == "") {
				continue
			}
			// sing-box 不支持 XHTTP 传输层。
			if wantCore == model.CoreSingBox && p.NetworkName() == model.NetXHTTP {
				continue
			}
			name := p.ID + "-" + wantCore
			t.Run(name, func(t *testing.T) {
				in := testInput(p)
				in.Core = wantCore
				validate(t, name, in)
			})
		}
	}

	// TUN、FakeIP、认证入站、允许局域网与多路复用组合校验。
	for _, wantCore := range []string{model.CoreXray, model.CoreSingBox} {
		if (wantCore == model.CoreXray && xrayBin == "") || (wantCore == model.CoreSingBox && sbBin == "") {
			continue
		}
		p := validationProfiles()[1]
		for _, advance := range []string{"tun", "fakeip", "auth", "mux"} {
			wantCore, advance := wantCore, advance
			name := "adv-" + advance + "-" + wantCore
			t.Run(name, func(t *testing.T) {
				in := testInput(p)
				in.Core = wantCore
				switch advance {
				case "tun":
					in.Config.Tun.Enable = true
				case "fakeip":
					in.Config.DNS.FakeIP = true
				case "auth":
					in.Config.Inbound.AllowLAN = true
					in.Config.Inbound.AuthUser = "user"
					in.Config.Inbound.AuthPass = "pass"
				case "mux":
					in.Config.Core.MuxEnabled = true
				}
				validate(t, name, in)
			})
		}
	}
}
