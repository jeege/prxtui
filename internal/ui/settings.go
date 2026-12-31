package ui

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"prxtui/internal/core"
	"prxtui/internal/model"
	"prxtui/internal/sysproxy"
)

// settingItem 描述设置页中的一项。
type settingItem struct {
	label  string
	value  string
	toggle func(a *App)
	edit   func(a *App, val string) error
	action func(a *App) tea.Cmd
}

func (a *App) dnsItems() []settingItem {
	cfg := a.st.Config
	d := &cfg.DNS
	boolVal := func(v bool) string {
		if v {
			return "开启"
		}
		return "关闭"
	}
	return []settingItem{
		{label: "使用简洁 DNS 配置", value: boolVal(d.UseSimple), toggle: func(a *App) { d.UseSimple = !d.UseSimple }},
		{label: "远程 DNS (RemoteDNS)", value: d.RemoteDNS, edit: func(a *App, v string) error { d.RemoteDNS = v; return nil }},
		{label: "直连 DNS (DirectDNS)", value: d.DirectDNS, edit: func(a *App, v string) error { d.DirectDNS = v; return nil }},
		{label: "引导 DNS (BootstrapDNS)", value: d.BootstrapDNS, edit: func(a *App, v string) error { d.BootstrapDNS = v; return nil }},
		{label: "使用系统 Hosts", value: boolVal(d.UseSystemHosts), toggle: func(a *App) { d.UseSystemHosts = !d.UseSystemHosts }},
		{label: "启用 FakeIP", value: boolVal(d.FakeIP), toggle: func(a *App) { d.FakeIP = !d.FakeIP }},
		{label: "FakeIP 网段", value: d.FakeIPRange, edit: func(a *App, v string) error { d.FakeIPRange = v; return nil }},
		{label: "阻止 AAAA 查询", value: boolVal(d.BlockAAAA), toggle: func(a *App) { d.BlockAAAA = !d.BlockAAAA }},
		{
			label: "直连流量 IP 策略", value: d.Strategy4Freedom,
			toggle: func(a *App) {
				d.Strategy4Freedom = nextOption([]string{"AsIs", "UseIP", "UseIPv4", "UseIPv6"}, d.Strategy4Freedom)
			},
		},
		{
			label: "代理流量 IP 策略", value: d.Strategy4Proxy,
			toggle: func(a *App) {
				d.Strategy4Proxy = nextOption([]string{"AsIs", "UseIP", "UseIPv4", "UseIPv6"}, d.Strategy4Proxy)
			},
		},
		{label: "启用自定义 Xray DNS", value: boolVal(d.CustomXrayEnabled), toggle: func(a *App) { d.CustomXrayEnabled = !d.CustomXrayEnabled }},
		{label: "自定义 Xray DNS (JSON)", value: d.CustomXrayDNS, edit: func(a *App, v string) error { d.CustomXrayDNS = v; return nil }},
		{label: "启用自定义 sing-box DNS", value: boolVal(d.CustomSingBoxEnabled), toggle: func(a *App) { d.CustomSingBoxEnabled = !d.CustomSingBoxEnabled }},
		{label: "自定义 sing-box DNS (JSON)", value: d.CustomSingBoxDNS, edit: func(a *App, v string) error { d.CustomSingBoxDNS = v; return nil }},
	}
}

func nextOption(options []string, cur string) string {
	for i, o := range options {
		if strings.EqualFold(o, cur) {
			return options[(i+1)%len(options)]
		}
	}
	return options[0]
}

func (a *App) viewDNS(height int) string {
	items := a.dnsItems()
	a.dnsCursor = clamp(a.dnsCursor, 0, len(items)-1)
	var lines []string
	lines = append(lines, titleStyle.Render("DNS 设置")+"  "+mutedStyle.Render("Enter 编辑/切换 | ↑↓ 移动"))
	visible := height - 2
	if visible < 1 {
		visible = 1
	}
	offset := window(a.dnsCursor, 0, visible, len(items))
	for i := offset; i < offset+visible && i < len(items); i++ {
		it := items[i]
		row := padRight(it.label, 28) + " " + padLeft("", 1) + " " + it.value
		if i == a.dnsCursor {
			lines = append(lines, highlightRow("▸ "+row, a.width))
		} else {
			lines = append(lines, "  "+row)
		}
	}
	return joinLines(lines, height)
}

func (a *App) updateDNS(msg tea.KeyMsg) tea.Cmd {
	items := a.dnsItems()
	switch msg.String() {
	case "up", "k":
		a.dnsCursor--
		if a.dnsCursor < 0 {
			a.dnsCursor = 0
		}
	case "down", "j":
		a.dnsCursor++
		if a.dnsCursor >= len(items) {
			a.dnsCursor = len(items) - 1
		}
		if a.dnsCursor < 0 {
			a.dnsCursor = 0
		}
	case "enter":
		a.dnsCursor = clamp(a.dnsCursor, 0, len(items)-1)
		a.activateSettingItem(items[a.dnsCursor])
	}
	return nil
}

func (a *App) activateSettingItem(it settingItem) tea.Cmd {
	if it.toggle != nil {
		it.toggle(a)
		return a.afterConfigChange(true, "已更新: "+it.label)
	}
	if it.edit != nil {
		label := it.label
		fn := it.edit
		a.prompt("修改 "+label, it.value, func(s string) tea.Cmd {
			if err := fn(a, s); err != nil {
				a.setError(err)
				return nil
			}
			return a.afterConfigChange(true, "已更新: "+label)
		})
		return nil
	}
	if it.action != nil {
		return it.action(a)
	}
	return nil
}

func (a *App) settingsItems() []settingItem {
	cfg := a.st.Config
	boolVal := func(v bool) string {
		if v {
			return "开启"
		}
		return "关闭"
	}
	parseInt := func(s string, min, max int, set func(int)) error {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			return fmt.Errorf("请输入有效整数")
		}
		if n < min || n > max {
			return fmt.Errorf("范围应为 %d-%d", min, max)
		}
		set(n)
		return nil
	}
	items := []settingItem{
		{label: "[入站] 本地监听端口", value: fmt.Sprint(cfg.Inbound.Port), edit: func(a *App, v string) error {
			return parseInt(v, 1, 65535, func(n int) { cfg.Inbound.Port = n })
		}},
		{label: "[入站] 允许局域网连接", value: boolVal(cfg.Inbound.AllowLAN), toggle: func(a *App) { cfg.Inbound.AllowLAN = !cfg.Inbound.AllowLAN }},
		{label: "[入站] 启用 UDP 转发", value: boolVal(cfg.Inbound.UdpEnabled), toggle: func(a *App) { cfg.Inbound.UdpEnabled = !cfg.Inbound.UdpEnabled }},
		{label: "[入站] 启用流量嗅探", value: boolVal(cfg.Inbound.SniffingEnabled), toggle: func(a *App) { cfg.Inbound.SniffingEnabled = !cfg.Inbound.SniffingEnabled }},
		{label: "[入站] 嗅探目标", value: strings.Join(cfg.Inbound.DestOverride, ","), edit: func(a *App, v string) error {
			cfg.Inbound.DestOverride = splitCSV(v)
			return nil
		}},
		{label: "[入站] 仅嗅探用于路由", value: boolVal(cfg.Inbound.RouteOnly), toggle: func(a *App) { cfg.Inbound.RouteOnly = !cfg.Inbound.RouteOnly }},
		{label: "[入站] 认证用户名", value: cfg.Inbound.AuthUser, edit: func(a *App, v string) error { cfg.Inbound.AuthUser = v; return nil }},
		{label: "[入站] 认证密码", value: cfg.Inbound.AuthPass, edit: func(a *App, v string) error { cfg.Inbound.AuthPass = v; return nil }},
		{label: "[核心] 核心偏好", value: cfg.Core.Preferred, toggle: func(a *App) {
			cfg.Core.Preferred = nextOption([]string{model.CoreAuto, model.CoreXray, model.CoreSingBox}, cfg.Core.Preferred)
		}},
		{label: "[核心] Xray 可执行文件路径", value: cfg.Core.XrayPath, edit: func(a *App, v string) error { cfg.Core.XrayPath = v; return nil }},
		{label: "[核心] sing-box 可执行文件路径", value: cfg.Core.SingBoxPath, edit: func(a *App, v string) error { cfg.Core.SingBoxPath = v; return nil }},
		{label: "[核心] 启动时自动启动核心", value: boolVal(cfg.Core.AutoStart), toggle: func(a *App) { cfg.Core.AutoStart = !cfg.Core.AutoStart }},
		{label: "[核心] 日志级别", value: cfg.Core.LogLevel, toggle: func(a *App) {
			cfg.Core.LogLevel = nextOption([]string{"debug", "info", "warning", "error"}, cfg.Core.LogLevel)
		}},
		{label: "[核心] 默认 uTLS 指纹", value: cfg.Core.DefFingerprint, toggle: func(a *App) {
			cfg.Core.DefFingerprint = nextOption([]string{"chrome", "firefox", "safari", "ios", "android", "edge", "random"}, cfg.Core.DefFingerprint)
		}},
		{label: "[核心] 默认 User-Agent", value: cfg.Core.DefUserAgent, toggle: func(a *App) {
			cfg.Core.DefUserAgent = nextOption([]string{"chrome", "firefox", "safari", "ios", "android", "edge"}, cfg.Core.DefUserAgent)
		}},
		{label: "[核心] 启用 Mux 多路复用", value: boolVal(cfg.Core.MuxEnabled), toggle: func(a *App) { cfg.Core.MuxEnabled = !cfg.Core.MuxEnabled }},
		{label: "[TUN] 启用 TUN 模式", value: boolVal(cfg.Tun.Enable), toggle: func(a *App) { cfg.Tun.Enable = !cfg.Tun.Enable }},
		{label: "[TUN] 自动路由", value: boolVal(cfg.Tun.AutoRoute), toggle: func(a *App) { cfg.Tun.AutoRoute = !cfg.Tun.AutoRoute }},
		{label: "[TUN] 严格路由", value: boolVal(cfg.Tun.StrictRoute), toggle: func(a *App) { cfg.Tun.StrictRoute = !cfg.Tun.StrictRoute }},
		{label: "[TUN] MTU", value: fmt.Sprint(cfg.Tun.Mtu), edit: func(a *App, v string) error {
			return parseInt(v, 576, 65535, func(n int) { cfg.Tun.Mtu = n })
		}},
		{label: "[TUN] 栈类型", value: cfg.Tun.Stack, toggle: func(a *App) {
			cfg.Tun.Stack = nextOption([]string{"system", "gvisor", "mixed"}, cfg.Tun.Stack)
		}},
		{label: "[系统代理] 模式", value: sysProxyLabel(cfg.Proxy.Type), toggle: func(a *App) {
			cfg.Proxy.Type = nextOption([]string{model.SysProxyClear, model.SysProxySet, model.SysProxyUnchanged}, cfg.Proxy.Type)
		}},
		{label: "[系统代理] 绕过列表", value: cfg.Proxy.Exceptions, edit: func(a *App, v string) error { cfg.Proxy.Exceptions = v; return nil }},
		{label: "[系统代理] 本地地址不代理", value: boolVal(cfg.Proxy.NotProxyLocal), toggle: func(a *App) { cfg.Proxy.NotProxyLocal = !cfg.Proxy.NotProxyLocal }},
		{label: "[测速] 超时时间（秒）", value: fmt.Sprint(cfg.SpeedTest.Timeout), edit: func(a *App, v string) error {
			return parseInt(v, 1, 120, func(n int) { cfg.SpeedTest.Timeout = n })
		}},
		{label: "[测速] 延迟测试 URL", value: cfg.SpeedTest.PingURL, edit: func(a *App, v string) error { cfg.SpeedTest.PingURL = v; return nil }},
		{label: "[测速] 下载测速 URL", value: cfg.SpeedTest.SpeedURL, edit: func(a *App, v string) error { cfg.SpeedTest.SpeedURL = v; return nil }},
		{label: "[测速] 并发数", value: fmt.Sprint(cfg.SpeedTest.Concurrency), edit: func(a *App, v string) error {
			return parseInt(v, 1, 64, func(n int) { cfg.SpeedTest.Concurrency = n })
		}},
		{label: "[统计] 启用流量统计", value: boolVal(cfg.Gui.EnableStatistics), toggle: func(a *App) { cfg.Gui.EnableStatistics = !cfg.Gui.EnableStatistics }},
		{label: "[统计] 显示实时速率", value: boolVal(cfg.Gui.DisplayRealTimeSpeed), toggle: func(a *App) { cfg.Gui.DisplayRealTimeSpeed = !cfg.Gui.DisplayRealTimeSpeed }},
		{label: "[端口] Xray Metrics 端口", value: fmt.Sprint(cfg.MetricsPort), edit: func(a *App, v string) error {
			return parseInt(v, 1, 65535, func(n int) { cfg.MetricsPort = n })
		}},
		{label: "[端口] sing-box Clash API 端口", value: fmt.Sprint(cfg.ClashAPIPort), edit: func(a *App, v string) error {
			return parseInt(v, 1, 65535, func(n int) { cfg.ClashAPIPort = n })
		}},
		{label: "[订阅] 默认自动更新间隔（分钟）", value: fmt.Sprint(cfg.AutoUpdateSub), edit: func(a *App, v string) error {
			return parseInt(v, 0, 1440, func(n int) { cfg.AutoUpdateSub = n })
		}},
		{label: "[订阅] 路由 IP 策略", value: cfg.Routing.DomainStrategy, toggle: func(a *App) {
			cfg.Routing.DomainStrategy = nextOption([]string{"AsIs", "IPIfNonMatch", "IPOnDemand"}, cfg.Routing.DomainStrategy)
		}},
		{label: "[订阅] sing-box 域名策略", value: cfg.Routing.DomainStrategy4SingBox, toggle: func(a *App) {
			cfg.Routing.DomainStrategy4SingBox = nextOption([]string{"prefer_ipv4", "prefer_ipv6", "ipv4_only", "ipv6_only"}, cfg.Routing.DomainStrategy4SingBox)
		}},
		{label: "[操作] 生成并保存配置预览", value: "按 Enter 执行", action: func(a *App) tea.Cmd {
			return a.previewConfigCmd()
		}},
		{label: "[操作] 应用系统代理", value: "按 Enter 执行", action: func(a *App) tea.Cmd {
			if cfg.Proxy.Type != model.SysProxySet {
				a.setError(fmt.Errorf("系统代理模式不是 set，请先将模式切换为 set"))
				return nil
			}
			c := *cfg
			addr := core.LocalProxyAddr(cfg)
			return func() tea.Msg {
				if err := sysproxy.Apply(&c, addr); err != nil {
					return opResultMsg{err: err}
				}
				return opResultMsg{note: "已应用系统代理: " + addr}
			}
		}},
		{label: "[操作] 清除系统代理", value: "按 Enter 执行", action: func(a *App) tea.Cmd {
			c := *cfg
			c.Proxy.Type = model.SysProxyClear
			return func() tea.Msg {
				if err := sysproxy.Apply(&c, ""); err != nil {
					return opResultMsg{err: err}
				}
				return opResultMsg{note: "已清除系统代理"}
			}
		}},
		{label: "[操作] 查看核心版本", value: "按 Enter 执行", action: func(a *App) tea.Cmd {
			return a.versionCmd()
		}},
		{label: "[核心] 下载/更新 Xray 核心", value: "按 Enter 执行", action: func(a *App) tea.Cmd {
			return a.downloadCoreCmd(model.CoreXray)
		}},
		{label: "[核心] 下载/更新 sing-box 核心", value: "按 Enter 执行", action: func(a *App) tea.Cmd {
			return a.downloadCoreCmd(model.CoreSingBox)
		}},
	}
	return items
}

func sysProxyLabel(t string) string {
	switch t {
	case model.SysProxySet:
		return "set (设置系统代理)"
	case model.SysProxyClear:
		return "clear (清除系统代理)"
	case model.SysProxyUnchanged:
		return "unchanged (保持不变)"
	}
	return t
}

func splitCSV(s string) []string {
	var out []string
	for _, item := range strings.Split(s, ",") {
		if v := strings.TrimSpace(item); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (a *App) viewSettings(height int) string {
	items := a.settingsItems()
	a.settingCursor = clamp(a.settingCursor, 0, len(items)-1)
	visible := height - 2
	if visible < 1 {
		visible = 1
	}
	offset := window(a.settingCursor, a.settingOffset, visible, len(items))
	a.settingOffset = offset
	var lines []string
	title := "全局设置"
	if a.downloading != "" {
		title += "  " + warnStyle.Render("正在下载 "+a.downloading+" 核心，请稍候...")
	}
	lines = append(lines, titleStyle.Render(title)+"  "+mutedStyle.Render("Enter 编辑/切换/执行 | ↑↓ 移动"))
	for i := offset; i < offset+visible && i < len(items); i++ {
		it := items[i]
		row := padRight(it.label, 32) + " " + it.value
		if i == a.settingCursor {
			lines = append(lines, highlightRow("▸ "+row, a.width))
		} else {
			lines = append(lines, "  "+row)
		}
	}
	lines = append(lines, mutedStyle.Render("数据目录: "+a.st.Home+"  配置文件: "+a.st.ConfigPath("config.json")))
	return joinLines(lines, height)
}

func (a *App) updateSettings(msg tea.KeyMsg) tea.Cmd {
	items := a.settingsItems()
	switch msg.String() {
	case "up", "k":
		a.settingCursor--
		if a.settingCursor < 0 {
			a.settingCursor = 0
		}
	case "down", "j":
		a.settingCursor++
		if a.settingCursor >= len(items) {
			a.settingCursor = len(items) - 1
		}
		if a.settingCursor < 0 {
			a.settingCursor = 0
		}
	case "enter":
		a.settingCursor = clamp(a.settingCursor, 0, len(items)-1)
		return a.activateSettingItem(items[a.settingCursor])
	}
	return nil
}

func (a *App) versionCmd() tea.Cmd {
	cfg := a.st.Config
	home := a.st.Home
	return func() tea.Msg {
		var parts []string
		for _, coreType := range []string{model.CoreXray, model.CoreSingBox} {
			bin, err := core.FindBinary(cfg, home, coreType)
			if err != nil {
				parts = append(parts, coreType+": 未安装")
				continue
			}
			parts = append(parts, coreType+": "+core.Version(bin))
		}
		return opResultMsg{note: strings.Join(parts, " | ")}
	}
}

func (a *App) downloadCoreCmd(coreType string) tea.Cmd {
	if a.downloading != "" {
		a.setError(fmt.Errorf("正在下载 %s，请等待完成", a.downloading))
		return nil
	}
	a.downloading = coreType
	a.setStatus("正在下载 " + coreType + " 核心...")
	home := a.st.Home
	cfg := a.st.Config
	return func() tea.Msg {
		version, _, err := core.UpdateCore(coreType, home, nil)
		if err != nil {
			return downloadResultMsg{core: coreType, err: err}
		}
		// 确认安装后的文件可用。
		path, ferr := core.FindBinary(cfg, home, coreType)
		if ferr == nil {
			_ = os.Chmod(path, 0o755)
		}
		return downloadResultMsg{core: coreType, version: version}
	}
}
