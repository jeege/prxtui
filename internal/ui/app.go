// Package ui 实现基于 Bubble Tea 的终端界面。
package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"prxtui/internal/core"
	"prxtui/internal/model"
	"prxtui/internal/nettest"
	"prxtui/internal/stats"
	"prxtui/internal/store"
	"prxtui/internal/sysproxy"
)

type page int

const (
	pageProfiles page = iota
	pageSubs
	pageRouting
	pageDNS
	pageSettings
	pageStats
	pageLogs
	pageBackup
	pageCount
)

var pageNames = []string{"节点", "订阅", "路由", "DNS", "设置", "统计", "日志", "备份"}

// --- 消息类型 ---

type tickMsg time.Time

type coreResultMsg struct {
	core    string
	started bool
	err     error
}

type statsResultMsg struct {
	snap  stats.Snapshot
	conns []stats.ConnInfo
}

type latencyResultMsg struct {
	id string
	ms int
}

type speedResultMsg struct {
	id    string
	speed float64
	err   error
}

type subUpdateItem struct {
	id    string
	count int
	err   error
}

type subResultMsg struct {
	items []subUpdateItem
}

type opResultMsg struct {
	note string
	err  error
}

type downloadResultMsg struct {
	core    string
	version string
	err     error
}

// App 是 Bubble Tea 的顶层模型。
type App struct {
	st  *store.Store
	mgr *core.Daemon

	width  int
	height int
	page   page

	// 输入弹窗
	inputMode  bool
	inputTitle string
	input      textinput.Model
	onSubmit   func(string) tea.Cmd

	status    string
	statusErr bool

	showHelp bool

	// 节点页
	profileFilter string
	profileCursor int
	profileOffset int
	// 订阅页
	subCursor int
	subOffset int
	// 路由页
	routingCursor int
	ruleCursor    int
	ruleOffset    int
	// DNS / 设置页
	dnsCursor     int
	settingCursor int
	settingOffset int
	// 日志页
	logOffset int
	logFollow bool
	// 备份页
	backupCursor int

	// 运行时状态
	runningCore     string
	poller          *stats.Poller
	statSnap        stats.Snapshot
	conns           []stats.ConnInfo
	testingAll      bool
	testingReal     bool
	latencyCh       chan nettest.Result
	latencyTotal    int
	latencyDone     int
	latencyFailed   int
	latencyCursorID string
	downloading     string
	backups         []string

	subUpdating  bool
	lastSubCheck time.Time
}

// New 创建 TUI 应用。
func New(st *store.Store, mgr *core.Daemon) *App {
	ti := textinput.New()
	ti.CharLimit = 4096
	ti.Width = 60
	ti.Prompt = "> "
	app := &App{
		st:           st,
		mgr:          mgr,
		input:        ti,
		logFollow:    true,
		backups:      st.ListBackups(),
		lastSubCheck: time.Now(),
	}
	// 发现已在后台运行的核心并接管其统计轮询。
	if state, err := mgr.Status(); err == nil {
		app.runningCore = state.Core
		cfg := st.Config
		app.poller = stats.NewPoller(state.Core, cfg.MetricsPort, cfg.ClashAPIPort)
	}
	return app
}

// Run 启动 TUI 主循环。
func Run(st *store.Store, mgr *core.Daemon) error {
	app := New(st, mgr)
	p := tea.NewProgram(app, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func (a *App) Init() tea.Cmd {
	cmds := []tea.Cmd{tickCmd()}
	if a.st.Config.Core.AutoStart && a.st.ActiveProfile() != nil && !a.mgr.Running() {
		cmds = append(cmds, a.startCmd(false))
	}
	return tea.Batch(cmds...)
}

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (a *App) activeRouting() *model.RoutingItem {
	return model.ActiveRouting(a.st.Routings)
}

func (a *App) buildInput() core.BuildInput {
	var active *model.Profile
	if p := a.st.ActiveProfile(); p != nil {
		c := p.Clone()
		active = &c
	}
	var routing *model.RoutingItem
	if r := a.activeRouting(); r != nil {
		c := r.Clone()
		routing = &c
	}
	cfgCopy := *a.st.Config
	return core.BuildInput{
		Config:   &cfgCopy,
		Profiles: append([]model.Profile(nil), a.st.Profiles...),
		Active:   active,
		Routing:  routing,
		Home:     a.st.Home,
	}
}

func (a *App) startCmd(restart bool) tea.Cmd {
	in := a.buildInput()
	mgr := a.mgr
	cfgCopy := *a.st.Config
	cfg := &cfgCopy
	return func() tea.Msg {
		if restart {
			_ = mgr.Stop()
		}
		coreType, err := mgr.Start(in)
		if err != nil {
			return coreResultMsg{started: false, err: err}
		}
		_ = sysproxy.Apply(cfg, core.LocalProxyAddr(cfg))
		return coreResultMsg{core: coreType, started: true}
	}
}

func (a *App) stopCmd() tea.Cmd {
	mgr := a.mgr
	cfgCopy := *a.st.Config
	cfg := &cfgCopy
	return func() tea.Msg {
		err := mgr.Stop()
		if cfg.Proxy.Type != model.SysProxyUnchanged {
			c := *cfg
			c.Proxy.Type = model.SysProxyClear
			_ = sysproxy.Apply(&c, "")
		}
		if err != nil {
			return coreResultMsg{started: false, err: err}
		}
		return coreResultMsg{started: false}
	}
}

// restartIfRunning 在核心运行时重启以应用新配置。
func (a *App) restartIfRunning(note string) tea.Cmd {
	if a.mgr.Running() {
		if note != "" {
			a.setStatus(note + "，正在重启核心...")
		}
		return a.startCmd(true)
	}
	if note != "" {
		a.setStatus(note)
	}
	return nil
}

func (a *App) afterConfigChange(restart bool, note string) tea.Cmd {
	_ = a.st.SaveConfig()
	if restart && a.mgr.Running() {
		return a.restartIfRunning(note)
	}
	if note != "" {
		a.setStatus(note)
	}
	return nil
}

func (a *App) setStatus(s string) {
	a.status = s
	a.statusErr = false
}

func (a *App) setError(err error) {
	if err == nil {
		return
	}
	a.status = err.Error()
	a.statusErr = true
}

func writeFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

func (a *App) prompt(title, value string, onSubmit func(string) tea.Cmd) {
	a.inputMode = true
	a.inputTitle = title
	a.input.SetValue(value)
	a.input.CursorEnd()
	a.input.Focus()
	a.onSubmit = onSubmit
}

func (a *App) confirm(title string, onYes func() tea.Cmd) {
	a.prompt(title+" (y/N)", "", func(s string) tea.Cmd {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "y" || s == "yes" || s == "是" {
			return onYes()
		}
		a.setStatus("已取消")
		return nil
	})
}

func (a *App) closeInput() {
	a.inputMode = false
	a.input.Blur()
	a.input.SetValue("")
	a.onSubmit = nil
}

func (a *App) filteredProfiles() []model.Profile {
	subID := ""
	kw := a.profileFilter
	if strings.HasPrefix(kw, "sub:") {
		subID = strings.TrimPrefix(kw, "sub:")
		kw = ""
	}
	return model.FilterProfiles(a.st.Profiles, subID, kw)
}

func (a *App) currentProfile() *model.Profile {
	list := a.filteredProfiles()
	if len(list) == 0 {
		return nil
	}
	a.profileCursor = clamp(a.profileCursor, 0, len(list)-1)
	id := list[a.profileCursor].ID
	return a.st.ProfileByID(id)
}

// syncCursorToProfile 将光标定位到指定节点（排序或测速刷新后保持选中项不变）。
func (a *App) syncCursorToProfile(id string) {
	if id == "" {
		return
	}
	for i, p := range a.filteredProfiles() {
		if p.ID == id {
			a.profileCursor = i
			return
		}
	}
}

func copyToClipboard(text string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("pbcopy")
	case "windows":
		cmd = exec.Command("clip")
	default:
		if _, err := exec.LookPath("wl-copy"); err == nil {
			cmd = exec.Command("wl-copy")
		} else if _, err := exec.LookPath("xclip"); err == nil {
			cmd = exec.Command("xclip", "-selection", "clipboard")
		} else if _, err := exec.LookPath("xsel"); err == nil {
			cmd = exec.Command("xsel", "--clipboard", "--input")
		} else {
			return fmt.Errorf("未找到剪贴板工具")
		}
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		w := a.width - 8
		if w > 70 {
			w = 70
		}
		if w < 10 {
			w = 10
		}
		a.input.Width = w
		return a, nil

	case tickMsg:
		var cmds []tea.Cmd
		cmds = append(cmds, tickCmd())
		a.drainLatencyResults()
		running := a.mgr.Running()
		if !running {
			if a.runningCore != "" || a.poller != nil {
				a.runningCore = ""
				a.poller = nil
				a.setStatus("核心已停止")
			}
			if a.statSnap.OK || a.statSnap.UpTotal > 0 || len(a.conns) > 0 {
				a.statSnap = stats.Snapshot{}
				a.conns = nil
			}
		} else {
			// 可能在外部通过 CLI 启动了核心，自动同步运行状态。
			if a.runningCore == "" || a.poller == nil {
				if coreType := a.mgr.CoreType(); coreType != "" {
					a.runningCore = coreType
					cfg := a.st.Config
					a.poller = stats.NewPoller(coreType, cfg.MetricsPort, cfg.ClashAPIPort)
				}
			}
			if a.poller != nil {
				p := a.poller
				clashPort := a.st.Config.ClashAPIPort
				coreType := a.runningCore
				cmds = append(cmds, func() tea.Msg {
					ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					defer cancel()
					snap := p.Snapshot(ctx)
					conns, _ := stats.FetchConnections(coreType, clashPort)
					return statsResultMsg{snap: snap, conns: conns}
				})
			}
		}
		if !a.subUpdating && time.Since(a.lastSubCheck) >= time.Minute {
			a.lastSubCheck = time.Now()
			if due := a.dueSubs(); len(due) > 0 {
				a.subUpdating = true
				a.setStatus(fmt.Sprintf("正在自动更新 %d 个到期订阅...", len(due)))
				cmds = append(cmds, a.updateSubListCmd(due))
			}
		}
		return a, tea.Batch(cmds...)

	case statsResultMsg:
		a.statSnap = msg.snap
		a.conns = msg.conns
		return a, nil

	case coreResultMsg:
		if msg.err != nil {
			a.runningCore = ""
			a.poller = nil
			a.setError(msg.err)
			return a, nil
		}
		if msg.started {
			a.runningCore = msg.core
			cfg := a.st.Config
			a.poller = stats.NewPoller(msg.core, cfg.MetricsPort, cfg.ClashAPIPort)
			a.logFollow = true
			a.setStatus(fmt.Sprintf("核心 %s 已启动，本地代理 %s", msg.core, core.LocalProxyAddr(cfg)))
		} else {
			a.runningCore = ""
			a.poller = nil
			a.statSnap = stats.Snapshot{}
			a.conns = nil
			a.setStatus("核心已停止")
		}
		return a, nil

	case latencyResultMsg:
		curID := ""
		if cur := a.currentProfile(); cur != nil {
			curID = cur.ID
		}
		if p := a.st.ProfileByID(msg.id); p != nil {
			p.Delay = msg.ms
			p.UpdatedAt = model.Now()
			_ = a.st.SaveProfiles()
			a.syncCursorToProfile(curID)
			a.setStatus(fmt.Sprintf("%s 延迟 %dms", p.Remarks, msg.ms))
		}
		return a, nil

	case speedResultMsg:
		if msg.err != nil {
			a.setError(msg.err)
			return a, nil
		}
		if p := a.st.ProfileByID(msg.id); p != nil {
			p.Speed = msg.speed
			_ = a.st.SaveProfiles()
			a.setStatus(fmt.Sprintf("%s 测速 %.2f MB/s", p.Remarks, msg.speed))
		}
		return a, nil

	case subResultMsg:
		a.subUpdating = false
		okCount, failCount, total := 0, 0, 0
		for _, it := range msg.items {
			total += it.count
			if it.err != nil {
				failCount++
				if sub := a.st.SubByID(it.id); sub != nil {
					a.setError(fmt.Errorf("%s 更新失败: %v", sub.Remarks, it.err))
				}
				continue
			}
			okCount++
		}
		_ = a.st.SaveAll()
		if failCount == 0 {
			a.setStatus(fmt.Sprintf("订阅更新完成，共获取 %d 个节点", total))
		} else {
			a.status = fmt.Sprintf("订阅更新完成：成功 %d，失败 %d，共 %d 个节点", okCount, failCount, total)
			a.statusErr = true
		}
		return a, nil

	case opResultMsg:
		if msg.err != nil {
			a.setError(msg.err)
		} else if msg.note != "" {
			a.setStatus(msg.note)
		}
		a.refreshBackups()
		a.clampCursors()
		return a, nil

	case downloadResultMsg:
		a.downloading = ""
		if msg.err != nil {
			a.setError(fmt.Errorf("下载 %s 失败: %v", msg.core, msg.err))
			return a, nil
		}
		a.setStatus(fmt.Sprintf("%s %s 下载完成并已安装", msg.core, msg.version))
		return a, nil

	case tea.KeyMsg:
		return a.handleKey(msg)
	}
	return a, nil
}

func (a *App) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if a.inputMode {
		switch key {
		case "ctrl+c":
			return a, tea.Quit
		case "esc":
			a.closeInput()
			a.setStatus("已取消")
			return a, nil
		case "enter":
			val := strings.TrimSpace(a.input.Value())
			fn := a.onSubmit
			a.closeInput()
			if fn != nil {
				return a, fn(val)
			}
			return a, nil
		}
		var cmd tea.Cmd
		a.input, cmd = a.input.Update(msg)
		return a, cmd
	}
	if a.showHelp {
		a.showHelp = false
		return a, nil
	}
	switch key {
	case "ctrl+c", "q":
		// 退出 TUI 不停止核心、不清除系统代理，核心保持后台运行；
		// 需要停止核心时使用界面内停止键或 `prxtui stop`。
		return a, tea.Quit
	case "?":
		a.showHelp = true
		return a, nil
	case "tab":
		a.page = (a.page + 1) % pageCount
		return a, nil
	case "shift+tab":
		a.page = (a.page + pageCount - 1) % pageCount
		return a, nil
	case "1", "2", "3", "4", "5", "6", "7", "8":
		n := int(key[0] - '1')
		if n >= 0 && n < int(pageCount) {
			a.page = page(n)
		}
		return a, nil
	}
	switch a.page {
	case pageProfiles:
		return a, a.updateProfiles(msg)
	case pageSubs:
		return a, a.updateSubs(msg)
	case pageRouting:
		return a, a.updateRouting(msg)
	case pageDNS:
		return a, a.updateDNS(msg)
	case pageSettings:
		return a, a.updateSettings(msg)
	case pageStats:
		return a, a.updateStats(msg)
	case pageLogs:
		return a, a.updateLogs(msg)
	case pageBackup:
		return a, a.updateBackup(msg)
	}
	return a, nil
}

func (a *App) View() string {
	if a.width == 0 || a.height == 0 {
		return "加载中..."
	}
	var b strings.Builder
	// 顶部标签栏
	var tabs []string
	for i, name := range pageNames {
		label := fmt.Sprintf("%d %s", i+1, name)
		if page(i) == a.page {
			tabs = append(tabs, tabActiveStyle.Render(label))
		} else {
			tabs = append(tabs, tabStyle.Render(label))
		}
	}
	b.WriteString(strings.Join(tabs, ""))
	b.WriteString("\n")
	b.WriteString(mutedStyle.Render(strings.Repeat("─", a.width)))
	b.WriteString("\n")

	bodyHeight := a.height - 5
	if bodyHeight < 3 {
		bodyHeight = 3
	}

	var body string
	if a.showHelp {
		body = a.viewHelp(bodyHeight)
	} else {
		switch a.page {
		case pageProfiles:
			body = a.viewProfiles(bodyHeight)
		case pageSubs:
			body = a.viewSubs(bodyHeight)
		case pageRouting:
			body = a.viewRouting(bodyHeight)
		case pageDNS:
			body = a.viewDNS(bodyHeight)
		case pageSettings:
			body = a.viewSettings(bodyHeight)
		case pageStats:
			body = a.viewStats(bodyHeight)
		case pageLogs:
			body = a.viewLogs(bodyHeight)
		case pageBackup:
			body = a.viewBackup(bodyHeight)
		}
	}
	b.WriteString(body)
	b.WriteString("\n")

	// 底部状态栏
	if a.inputMode {
		b.WriteString(titleStyle.Render(a.inputTitle))
		b.WriteString("\n")
		b.WriteString(a.input.View())
		return b.String()
	}
	statusText := a.status
	if statusText == "" {
		statusText = "就绪"
	}
	style := okStyle
	if a.statusErr {
		style = errStyle
	}
	line := style.Render(truncate(statusText, a.width))
	b.WriteString(line)
	b.WriteString("\n")

	// 运行时信息行
	coreState := mutedStyle.Render("核心: 已停止")
	if a.mgr.Running() {
		coreState = okStyle.Render(fmt.Sprintf("核心: %s 运行中 (%s)", a.runningCore, core.LocalProxyAddr(a.st.Config)))
	}
	active := "无"
	if p := a.st.ActiveProfile(); p != nil {
		active = p.Remarks
	}
	info := fmt.Sprintf("%s  | 节点: %s | 节点数: %d", coreState, active, len(a.st.Profiles))
	if a.statSnap.OK || a.mgr.Running() {
		info += fmt.Sprintf(" | ↑ %s ↓ %s", stats.FormatRate(a.statSnap.Up), stats.FormatRate(a.statSnap.Down))
	}
	b.WriteString(truncate(info, a.width))
	return b.String()
}

func (a *App) viewHelp(height int) string {
	lines := []string{
		titleStyle.Render("全局按键"),
		"  Tab / Shift+Tab   切换页面      1-8   直接跳转页面",
		"  ?                 显示/关闭帮助  q     退出（核心保持后台运行）",
		"  Esc               取消输入/弹窗",
		"",
		titleStyle.Render("节点页"),
		"  ↑↓/j/k 移动光标              PgUp/PgDn 整页翻动",
		"  Ctrl+U/Ctrl+D 半页翻动        Ctrl+B/Ctrl+F 整页翻动",
		"  Home/H 回到顶部               End/G 跳到底部",
		"  Enter 激活并启动/重启核心      Space 设为活动节点",
		"  x     启动/停止核心            t     测试当前节点延迟",
		"  T     测试全部节点延迟(清空旧结果)  R  批量真连接测速",
		"  b     通过代理测速",
		"  a     添加分享链接/订阅地址    e     修改备注",
		"  d     删除节点                  u     复制分享链接",
		"  /     搜索过滤                  c     清除过滤",
		"  g     切换订阅分组              C     查看当前核心配置",
		"  s     按延迟排序(保存节点顺序)  D     删除重复配置",
		"  I     删除无效配置(含测速失败)",
		"",
		titleStyle.Render("订阅页"),
		"  a 添加订阅   e 修改地址   r 修改备注   f 修改过滤正则",
		"  u 更新当前   U 更新全部   Space 启用/禁用   d 删除订阅",
		"  Enter 查看该订阅下的节点",
		"",
		titleStyle.Render("路由页"),
		"  m 切换规则模式   a 添加规则   e 编辑规则   d 删除规则",
		"  Space 启用/禁用规则   f 修改最终出站   [ ] 切换活动路由集",
		"  规则格式: 出站|备注|域名|IP|端口|网络|协议",
		"",
		titleStyle.Render("设置 / DNS 页"),
		"  Enter 编辑或切换   ↑↓/j/k 移动光标",
		"",
		titleStyle.Render("统计 / 日志 / 备份页"),
		"  统计: 实时流量与连接信息",
		"  日志: ↑↓ 滚动, f 切换跟随, c 清空日志",
		"  备份: b 创建备份, Enter 恢复, d 删除备份",
		"",
		mutedStyle.Render("按任意键关闭帮助"),
	}
	return joinLines(lines, height)
}

// 确保 lipgloss 被使用（用于 View 中的样式组合扩展）。
