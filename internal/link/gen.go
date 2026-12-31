package link

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"prxtui/internal/model"
)

// ToShareURI 将节点转换为分享链接（对齐 v2rayN 的 FmtHandler.GetShareUri）。
func ToShareURI(p model.Profile) (string, error) {
	switch p.ConfigType {
	case model.TypeVMess:
		return vmessURI(p)
	case model.TypeVLESS:
		return vlessURI(p)
	case model.TypeShadowsocks:
		return ssURI(p)
	case model.TypeTrojan:
		return trojanURI(p)
	case model.TypeHysteria2:
		return hysteria2URI(p)
	case model.TypeTUIC:
		return tuicURI(p)
	case model.TypeSocks:
		return socksURI(p)
	case model.TypeWireGuard:
		return wireguardURI(p)
	case model.TypeAnytls:
		return anytlsURI(p)
	case model.TypeNaive:
		return naiveURI(p)
	default:
		return "", fmt.Errorf("该协议不支持生成分享链接: %s", p.ConfigType)
	}
}

func hostPort(p model.Profile) string {
	return net.JoinHostPort(p.Address, strconv.Itoa(p.Port))
}

func remarkSuffix(p model.Profile) string {
	if strings.TrimSpace(p.Remarks) == "" {
		return ""
	}
	return "#" + url.PathEscape(p.Remarks)
}

// appendTransportQuery 将传输层与 TLS 参数写入 query。
func appendTransportQuery(p model.Profile, q url.Values) {
	if sec := p.SecurityName(); sec != "" {
		q.Set("security", sec)
	}
	if p.Sni != "" {
		q.Set("sni", p.Sni)
	}
	if p.Alpn != "" {
		q.Set("alpn", p.Alpn)
	}
	if p.Fingerprint != "" {
		q.Set("fp", p.Fingerprint)
	}
	if p.PublicKey != "" {
		q.Set("pbk", p.PublicKey)
	}
	if p.ShortID != "" {
		q.Set("sid", p.ShortID)
	}
	if p.SpiderX != "" {
		q.Set("spx", p.SpiderX)
	}
	if p.Mldsa65Verify != "" {
		q.Set("pqv", p.Mldsa65Verify)
	}
	if p.EchConfigList != "" {
		q.Set("ech", p.EchConfigList)
	}
	if p.VerifyPeerCert != "" {
		q.Set("vcn", p.VerifyPeerCert)
	}
	if p.CertSha != "" {
		q.Set("pcs", p.CertSha)
	}
	if p.AllowInsecure {
		q.Set("insecure", "1")
	}
	netName := p.NetworkName()
	if netName != model.NetRaw {
		q.Set("type", netName)
	}
	switch netName {
	case model.NetRaw:
		if p.Transport.RawHeaderType != "" {
			q.Set("type", model.NetRaw)
			q.Set("headerType", p.Transport.RawHeaderType)
		}
		if p.Transport.Host != "" {
			q.Set("host", p.Transport.Host)
		}
		if p.Transport.Path != "" {
			q.Set("path", p.Transport.Path)
		}
	case model.NetWS, model.NetHTTPUpgrade:
		if p.Transport.Host != "" {
			q.Set("host", p.Transport.Host)
		}
		if p.Transport.Path != "" {
			q.Set("path", p.Transport.Path)
		}
	case model.NetXHTTP:
		if p.Transport.Host != "" {
			q.Set("host", p.Transport.Host)
		}
		if p.Transport.Path != "" {
			q.Set("path", p.Transport.Path)
		}
		if p.Transport.XhttpMode != "" {
			q.Set("mode", p.Transport.XhttpMode)
		}
		if p.Transport.XhttpExtra != "" {
			q.Set("extra", p.Transport.XhttpExtra)
		}
	case model.NetGRPC:
		if p.Transport.GrpcAuthority != "" {
			q.Set("authority", p.Transport.GrpcAuthority)
		}
		if p.Transport.GrpcServiceName != "" {
			q.Set("serviceName", p.Transport.GrpcServiceName)
		}
		if p.Transport.GrpcMode != "" {
			q.Set("mode", p.Transport.GrpcMode)
		}
	case model.NetKCP:
		if p.Transport.KcpHeaderType != "" {
			q.Set("headerType", p.Transport.KcpHeaderType)
		}
		if p.Transport.KcpSeed != "" {
			q.Set("seed", p.Transport.KcpSeed)
		}
		if p.Transport.KcpMtu > 0 {
			q.Set("mtu", strconv.Itoa(p.Transport.KcpMtu))
		}
	}
}

func vlessURI(p model.Profile) (string, error) {
	q := url.Values{}
	enc := p.Proto.VlessEncryption
	if enc == "" {
		enc = "none"
	}
	q.Set("encryption", enc)
	if p.Proto.Flow != "" {
		q.Set("flow", p.Proto.Flow)
	}
	appendTransportQuery(p, q)
	u := fmt.Sprintf("vless://%s@%s?%s%s", url.PathEscape(p.Password), hostPort(p), q.Encode(), remarkSuffix(p))
	return u, nil
}

func trojanURI(p model.Profile) (string, error) {
	q := url.Values{}
	appendTransportQuery(p, q)
	if q.Get("security") == "" {
		q.Set("security", model.SecurityTLS)
	}
	return fmt.Sprintf("trojan://%s@%s?%s%s", url.User(p.Password).String(), hostPort(p), q.Encode(), remarkSuffix(p)), nil
}

func anytlsURI(p model.Profile) (string, error) {
	q := url.Values{}
	appendTransportQuery(p, q)
	return fmt.Sprintf("anytls://%s@%s?%s%s", url.PathEscape(p.Password), hostPort(p), q.Encode(), remarkSuffix(p)), nil
}

func naiveURI(p model.Profile) (string, error) {
	scheme := "naive+https"
	if p.Proto.NaiveQuic {
		scheme = "naive+quic"
	}
	userInfo := url.PathEscape(p.Password)
	if p.Username != "" {
		userInfo = url.PathEscape(p.Username) + ":" + url.PathEscape(p.Password)
	}
	q := url.Values{}
	appendTransportQuery(p, q)
	qs := ""
	if len(q) > 0 {
		qs = "?" + q.Encode()
	}
	return fmt.Sprintf("%s://%s@%s%s%s", scheme, userInfo, hostPort(p), qs, remarkSuffix(p)), nil
}

func vmessURI(p model.Profile) (string, error) {
	netName := p.NetworkName()
	obj := map[string]string{
		"v":    "2",
		"ps":   p.Remarks,
		"add":  p.Address,
		"port": strconv.Itoa(p.Port),
		"id":   p.Password,
		"aid":  defaultStr(p.Proto.AlterID, "0"),
		"scy":  defaultStr(p.Proto.VmessSecurity, "auto"),
		"net":  netName,
	}
	host, path, typ := "", "", ""
	switch netName {
	case model.NetRaw:
		typ = p.Transport.RawHeaderType
		host = p.Transport.Host
		path = p.Transport.Path
		if typ == "" {
			obj["net"] = "tcp"
		}
	case model.NetWS, model.NetHTTPUpgrade, model.NetXHTTP:
		host, path = p.Transport.Host, p.Transport.Path
		if netName == model.NetXHTTP {
			typ = p.Transport.XhttpMode
			if p.Transport.XhttpExtra != "" {
				obj["extra"] = p.Transport.XhttpExtra
			}
		}
	case model.NetGRPC:
		host, path = p.Transport.GrpcAuthority, p.Transport.GrpcServiceName
		typ = defaultStr(p.Transport.GrpcMode, "gun")
	case model.NetKCP:
		path = p.Transport.KcpSeed
		typ = p.Transport.KcpHeaderType
	}
	obj["type"] = typ
	obj["host"] = host
	obj["path"] = path
	if sec := p.SecurityName(); sec != "" {
		obj["tls"] = sec
	}
	if p.Sni != "" {
		obj["sni"] = p.Sni
	}
	if p.Alpn != "" {
		obj["alpn"] = p.Alpn
	}
	if p.Fingerprint != "" {
		obj["fp"] = p.Fingerprint
	}
	if p.AllowInsecure {
		obj["insecure"] = "1"
	}
	if p.VerifyPeerCert != "" {
		obj["vcn"] = p.VerifyPeerCert
	}
	if p.CertSha != "" {
		obj["pcs"] = p.CertSha
	}
	if p.Mldsa65Verify != "" {
		obj["pqv"] = p.Mldsa65Verify
	}
	if p.EchConfigList != "" {
		obj["ech"] = p.EchConfigList
	}
	data, err := json.Marshal(obj)
	if err != nil {
		return "", err
	}
	return "vmess://" + b64Std(string(data)), nil
}

func ssURI(p model.Profile) (string, error) {
	userInfo := b64RawURL(p.Proto.SsMethod + ":" + p.Password)
	q := url.Values{}
	if p.NetworkName() == model.NetWS {
		plugin := "v2ray-plugin;mode=websocket"
		if p.Transport.Path != "" {
			plugin += ";path=" + p.Transport.Path
		}
		if p.Transport.Host != "" {
			plugin += ";host=" + p.Transport.Host
		}
		if p.SecurityName() == model.SecurityTLS {
			plugin += ";tls"
		}
		q.Set("plugin", plugin)
	}
	qs := ""
	if len(q) > 0 {
		qs = "/?" + q.Encode()
	}
	return fmt.Sprintf("ss://%s@%s%s%s", userInfo, hostPort(p), qs, remarkSuffix(p)), nil
}

func hysteria2URI(p model.Profile) (string, error) {
	q := url.Values{}
	if p.Sni != "" {
		q.Set("sni", p.Sni)
	}
	if p.Alpn != "" {
		q.Set("alpn", p.Alpn)
	}
	if p.Fingerprint != "" {
		q.Set("fp", p.Fingerprint)
	}
	if p.CertSha != "" {
		q.Set("pinSHA256", p.CertSha)
	}
	if p.EchConfigList != "" {
		q.Set("ech", p.EchConfigList)
	}
	if p.AllowInsecure {
		q.Set("insecure", "1")
	}
	if p.Proto.SalamanderPass != "" {
		q.Set("obfs", defaultStr(p.Proto.ObfsType, "salamander"))
		q.Set("obfs-password", p.Proto.SalamanderPass)
	}
	if p.Proto.Ports != "" {
		q.Set("mport", strings.ReplaceAll(p.Proto.Ports, ":", "-"))
	}
	if p.Proto.UpMbps > 0 {
		q.Set("upmbps", strconv.Itoa(p.Proto.UpMbps))
	}
	if p.Proto.DownMbps > 0 {
		q.Set("downmbps", strconv.Itoa(p.Proto.DownMbps))
	}
	return fmt.Sprintf("hysteria2://%s@%s?%s%s", url.PathEscape(p.Password), hostPort(p), q.Encode(), remarkSuffix(p)), nil
}

func tuicURI(p model.Profile) (string, error) {
	q := url.Values{}
	if p.Proto.CongestionControl != "" {
		q.Set("congestion_control", p.Proto.CongestionControl)
	}
	if p.Proto.UdpRelayMode != "" {
		q.Set("udp_relay_mode", p.Proto.UdpRelayMode)
	}
	if p.Alpn != "" {
		q.Set("alpn", p.Alpn)
	}
	if p.Sni != "" {
		q.Set("sni", p.Sni)
	}
	if p.AllowInsecure {
		q.Set("allow_insecure", "1")
	}
	userInfo := url.PathEscape(p.Username) + ":" + url.PathEscape(p.Password)
	if p.Username == "" {
		userInfo = url.PathEscape(p.Password)
	}
	return fmt.Sprintf("tuic://%s@%s?%s%s", userInfo, hostPort(p), q.Encode(), remarkSuffix(p)), nil
}

func socksURI(p model.Profile) (string, error) {
	userInfo := b64RawURL(p.Username + ":" + p.Password)
	return fmt.Sprintf("socks://%s@%s%s", userInfo, hostPort(p), remarkSuffix(p)), nil
}

func wireguardURI(p model.Profile) (string, error) {
	q := url.Values{}
	if p.Proto.WgPublicKey != "" {
		q.Set("publickey", p.Proto.WgPublicKey)
	}
	if p.Proto.WgPresharedKey != "" {
		q.Set("presharedkey", p.Proto.WgPresharedKey)
	}
	if p.Proto.WgReserved != "" {
		q.Set("reserved", p.Proto.WgReserved)
	}
	if p.Proto.WgInterfaceAddr != "" {
		q.Set("address", p.Proto.WgInterfaceAddr)
	}
	if p.Proto.WgDns != "" {
		q.Set("dns", p.Proto.WgDns)
	}
	if p.Proto.WgMtu > 0 {
		q.Set("mtu", strconv.Itoa(p.Proto.WgMtu))
	}
	return fmt.Sprintf("wireguard://%s@%s?%s%s", url.PathEscape(p.Password), hostPort(p), q.Encode(), remarkSuffix(p)), nil
}
