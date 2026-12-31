package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"prxtui/internal/core"
	"prxtui/internal/link"
	"prxtui/internal/model"
	"prxtui/internal/nettest"
	"prxtui/internal/subscription"
)

func (a *App) viewProfiles(height int) string {
	list := a.filteredProfiles()
	a.profileCursor = clamp(a.profileCursor, 0, len(list)-1)
	total := len(list)
	visible := height - 3
	if visible < 1 {
		visible = 1
	}
	offset := window(a.profileCursor, a.profileOffset, visible, total)
	a.profileOffset = offset

	// 列宽
	remarksW := 22
	addrW := 28
	transW := 10
	if a.width < 100 {
		remarksW = 16
		addrW = 20
		transW = 8
	}
	if a.width < 80 {
		remarksW = 12
		addrW = 16
		transW = 6
	}

	var lines []string
	title := fmt.Sprintf("节点列表 (%d)", total)
	if a.profileFilter != "" {
		label := a.profileFilter
		if strings.HasPrefix(label, "sub:") {
			if sub := a.st.SubByID(strings.TrimPrefix(label, "sub:")); sub != nil {
				label = "订阅:" + sub.Remarks
			}
		}
		title += "  过滤: " + label
	}
	lines = append(lines, titleStyle.Render(title)+"  "+mutedStyle.Render("↑↓ 移动 | PgUp/PgDn 翻页 | Ctrl+U/D 半页 | Home/H 顶部 | End/G 底部 | Enter 激活 | x 启停 | t/T 延迟 | R 真连接测速 | b 测速 | a 添加 | e 备注 | d 删除 | u 复制 | / 搜索 | g 分组 | s 排序 | D 去重 | I 删无效 | C 预览"))
	header := padRight("", 2) + " " + padRight("备注", remarksW) + " " + padRight("协议", 8) + " " + padRight("地址", addrW) + " " + padRight("传输", transW) + " " + padLeft("延迟", 7) + " " + padLeft("测速", 10)
	lines = append(lines, headStyle.Render(header))

	activeID := a.st.Config.IndexID
	for i := offset; i < offset+visible && i < total; i++ {
		p := list[i]
		mark := " "
		if p.ID == activeID {
			mark = "●"
		}
		row := padRight(mark, 2) + " " + padRight(p.Remarks, remarksW) + " " + padRight(p.DisplayType(), 8) + " " +
			padRight(p.Addr(), addrW) + " " + padRight(p.TransportDisplay(), transW) + " " +
			padLeft(p.DelayDisplay(), 7) + " " + padLeft(p.SpeedDisplay(), 10)
		if i == a.profileCursor {
			lines = append(lines, highlightRow(row, a.width))
		} else {
			lines = append(lines, row)
		}
	}
	if total == 0 {
		lines = append(lines, mutedStyle.Render("  暂无节点，按 a 添加分享链接或订阅地址"))
	}
	return joinLines(lines, height)
}

func (a *App) updateProfiles(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up", "k":
		a.moveProfileCursorBy(-1)
	case "down", "j":
		a.moveProfileCursorBy(1)
	case "pgup", "ctrl+b":
		a.moveProfileCursorBy(-a.profilePageSize())
	case "pgdown", "ctrl+f":
		a.moveProfileCursorBy(a.profilePageSize())
	case "ctrl+u":
		a.moveProfileCursorBy(-maxInt(1, a.profilePageSize()/2))
	case "ctrl+d":
		a.moveProfileCursorBy(maxInt(1, a.profilePageSize()/2))
	case "home", "H", "ctrl+home":
		a.profileCursor = 0
	case "g":
		a.cycleProfileGroup()
		return nil
	case "end", "G", "ctrl+end":
		if n := len(a.filteredProfiles()); n > 0 {
			a.profileCursor = n - 1
		}
	case "enter":
		p := a.currentProfile()
		if p == nil {
			a.setStatus("暂无节点")
			return nil
		}
		a.st.Config.IndexID = p.ID
		_ = a.st.SaveConfig()
		a.setStatus("已激活节点: " + p.Remarks + "，正在启动核心...")
		return a.startCmd(a.mgr.Running())
	case " ":
		p := a.currentProfile()
		if p == nil {
			return nil
		}
		a.st.Config.IndexID = p.ID
		_ = a.st.SaveConfig()
		return a.afterConfigChange(true, "已切换活动节点: "+p.Remarks)
	case "x":
		if a.mgr.Running() {
			a.setStatus("正在停止核心...")
			return a.stopCmd()
		}
		if a.st.ActiveProfile() == nil {
			a.setError(fmt.Errorf("请先选择活动节点"))
			return nil
		}
		a.setStatus("正在启动核心...")
		return a.startCmd(false)
	case "t":
		p := a.currentProfile()
		if p == nil {
			return nil
		}
		if p.Delay != 0 {
			p.Delay = 0
			p.UpdatedAt = model.Now()
			_ = a.st.SaveProfiles()
		}
		return a.latencyCmd(*p)
	case "T":
		if a.testingAll {
			a.setStatus("正在测试全部节点，请稍候...")
			return nil
		}
		if len(a.st.Profiles) == 0 {
			a.setStatus("暂无节点需要测试")
			return nil
		}
		a.clearAllDelays()
		a.testingAll = true
		a.testingReal = false
		a.setStatus(fmt.Sprintf("正在测试 %d 个节点延迟...", len(a.st.Profiles)))
		return a.testAllLatencyCmd()
	case "R":
		if a.testingAll {
			a.setStatus("正在测试全部节点，请稍候...")
			return nil
		}
		if len(a.st.Profiles) == 0 {
			a.setStatus("暂无节点需要测试")
			return nil
		}
		a.clearAllDelays()
		a.testingAll = true
		a.testingReal = true
		a.setStatus(fmt.Sprintf("正在对 %d 个节点进行真连接测速...", len(a.st.Profiles)))
		return a.testRealLatencyCmd()
	case "b":
		p := a.currentProfile()
		if p == nil {
			return nil
		}
		if !a.mgr.Running() {
			a.setError(fmt.Errorf("请先启动核心后再测速"))
			return nil
		}
		if a.st.Config.IndexID != p.ID {
			a.setError(fmt.Errorf("测速通过当前活动节点进行，请先激活该节点"))
			return nil
		}
		if p.Speed != 0 {
			p.Speed = 0
			p.UpdatedAt = model.Now()
			_ = a.st.SaveProfiles()
		}
		id := p.ID
		cfgCopy := *a.st.Config
		cfg := &cfgCopy
		addr := core.LocalProxyAddr(cfg)
		a.setStatus("正在测速...")
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.SpeedTest.Timeout)*time.Second+5*time.Second)
			defer cancel()
			speed, err := nettest.SpeedTest(ctx, cfg, addr)
			return speedResultMsg{id: id, speed: speed, err: err}
		}
	case "a":
		a.prompt("添加分享链接或订阅地址（可粘贴多行）", "", func(s string) tea.Cmd {
			return a.addFromInput(s)
		})
	case "e":
		p := a.currentProfile()
		if p == nil {
			return nil
		}
		id := p.ID
		a.prompt("修改备注", p.Remarks, func(s string) tea.Cmd {
			if s == "" {
				a.setError(fmt.Errorf("备注不能为空"))
				return nil
			}
			if pr := a.st.ProfileByID(id); pr != nil {
				pr.Remarks = s
				pr.UpdatedAt = model.Now()
				_ = a.st.SaveProfiles()
				a.setStatus("已更新备注")
			}
			return nil
		})
	case "d":
		p := a.currentProfile()
		if p == nil {
			return nil
		}
		id, name := p.ID, p.Remarks
		a.confirm("确认删除节点 "+name+" ?", func() tea.Cmd {
			if a.st.RemoveProfile(id) {
				_ = a.st.SaveProfiles()
				_ = a.st.SaveConfig()
				a.clampCursors()
				return a.afterConfigChange(true, "已删除节点: "+name)
			}
			return nil
		})
	case "s":
		curID := ""
		if p := a.currentProfile(); p != nil {
			curID = p.ID
		}
		a.st.Profiles = model.SortProfilesByDelay(a.st.Profiles)
		_ = a.st.SaveProfiles()
		a.syncCursorToProfile(curID)
		a.setStatus("已按延迟排序并保存节点顺序：成功节点按延迟升序，未测其次，失败最后")
	case "D":
		n := a.st.DuplicateProfileCount()
		if n == 0 {
			a.setStatus("没有重复配置节点")
			return nil
		}
		a.confirm(fmt.Sprintf("确认删除 %d 个重复配置节点？", n), func() tea.Cmd {
			removed := a.st.RemoveDuplicateProfiles()
			_ = a.st.SaveProfiles()
			_ = a.st.SaveConfig()
			a.clampCursors()
			return a.afterConfigChange(true, fmt.Sprintf("已删除 %d 个重复配置节点", removed))
		})
	case "I":
		n := a.st.InvalidProfileCount()
		if n == 0 {
			a.setStatus("没有无效配置节点")
			return nil
		}
		a.confirm(fmt.Sprintf("确认删除 %d 个无效配置节点（含测速失败节点）？", n), func() tea.Cmd {
			removed := a.st.RemoveInvalidProfiles()
			_ = a.st.SaveProfiles()
			_ = a.st.SaveConfig()
			a.clampCursors()
			return a.afterConfigChange(true, fmt.Sprintf("已删除 %d 个无效配置节点（含测速失败）", removed))
		})
	case "u":
		p := a.currentProfile()
		if p == nil {
			return nil
		}
		uri, err := link.ToShareURI(*p)
		if err != nil {
			a.setError(err)
			return nil
		}
		if err := copyToClipboard(uri); err != nil {
			a.setStatus("分享链接: " + uri)
			return nil
		}
		a.setStatus("分享链接已复制到剪贴板")
	case "/":
		a.prompt("搜索关键字（留空清除）", a.profileFilter, func(s string) tea.Cmd {
			a.profileFilter = s
			a.profileCursor = 0
			return nil
		})
	case "c":
		a.profileFilter = ""
		a.profileCursor = 0
		a.setStatus("已清除过滤")
	case "C":
		return a.previewConfigCmd()
	}
	return nil
}

func (a *App) cycleProfileGroup() {
	// 在全部与各订阅之间循环切换过滤。
	groups := []struct {
		id   string
		name string
	}{{id: "", name: "全部节点"}}
	for _, sub := range a.st.Subs {
		groups = append(groups, struct {
			id   string
			name string
		}{id: sub.ID, name: sub.Remarks})
	}
	cur := ""
	if strings.HasPrefix(a.profileFilter, "sub:") {
		cur = strings.TrimPrefix(a.profileFilter, "sub:")
	}
	next := 0
	for i, g := range groups {
		if g.id == cur {
			next = (i + 1) % len(groups)
			break
		}
	}
	if next == 0 {
		a.profileFilter = ""
	} else {
		a.profileFilter = "sub:" + groups[next].id
	}
	a.profileCursor = 0
}

func (a *App) clampCursors() {
	if n := len(a.st.Profiles); a.profileCursor >= n {
		a.profileCursor = n - 1
	}
	if a.profileCursor < 0 {
		a.profileCursor = 0
	}
	if n := len(a.st.Subs); a.subCursor >= n {
		a.subCursor = n - 1
	}
	if a.subCursor < 0 {
		a.subCursor = 0
	}
	if a.backupCursor >= len(a.backups) {
		a.backupCursor = len(a.backups) - 1
	}
	if a.backupCursor < 0 {
		a.backupCursor = 0
	}
}

func (a *App) profilePageSize() int {
	body := a.height - 5
	if body < 3 {
		body = 3
	}
	visible := body - 3
	if visible < 1 {
		visible = 1
	}
	return visible
}

func (a *App) moveProfileCursorBy(delta int) {
	n := len(a.filteredProfiles())
	if n == 0 {
		a.profileCursor = 0
		return
	}
	a.profileCursor = clamp(a.profileCursor+delta, 0, n-1)
}

func (a *App) clearAllDelays() {
	changed := false
	for i := range a.st.Profiles {
		if a.st.Profiles[i].Delay != 0 {
			a.st.Profiles[i].Delay = 0
			changed = true
		}
	}
	if changed {
		_ = a.st.SaveProfiles()
	}
}

func (a *App) latencyCmd(p model.Profile) tea.Cmd {
	cfgCopy := *a.st.Config
	cfg := &cfgCopy
	id := p.ID
	a.setStatus("正在测试 " + p.Remarks + " ...")
	timeout := time.Duration(cfg.SpeedTest.Timeout) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Second)
		defer cancel()
		ms, err := nettest.TestLatency(ctx, cfg, p)
		if err != nil {
			ms = model.DelayFailed
		}
		return latencyResultMsg{id: id, ms: ms}
	}
}

func (a *App) testAllLatencyCmd() tea.Cmd {
	profiles := append([]model.Profile(nil), a.st.Profiles...)
	cfgCopy := *a.st.Config
	cfg := &cfgCopy
	ch := make(chan nettest.Result, len(profiles))
	a.latencyCh = ch
	a.latencyTotal = len(profiles)
	a.latencyDone = 0
	a.latencyFailed = 0
	a.latencyCursorID = ""
	if p := a.currentProfile(); p != nil {
		a.latencyCursorID = p.ID
	}
	timeout := latencyBatchTimeout(cfg, len(profiles))
	return func() tea.Msg {
		go func() {
			defer close(ch)
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			nettest.RunBatch(ctx, cfg, profiles, func(r nettest.Result) {
				ch <- r
			})
		}()
		return nil
	}
}

func (a *App) testRealLatencyCmd() tea.Cmd {
	profiles := append([]model.Profile(nil), a.st.Profiles...)
	cfgCopy := *a.st.Config
	cfg := &cfgCopy
	home := a.st.Home
	ch := make(chan nettest.Result, len(profiles))
	a.latencyCh = ch
	a.latencyTotal = len(profiles)
	a.latencyDone = 0
	a.latencyFailed = 0
	a.latencyCursorID = ""
	if p := a.currentProfile(); p != nil {
		a.latencyCursorID = p.ID
	}
	timeout := realLatencyBatchTimeout(cfg, len(profiles))
	return func() tea.Msg {
		go func() {
			defer close(ch)
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			nettest.RunRealBatch(ctx, cfg, home, profiles, func(r nettest.Result) {
				ch <- r
			})
		}()
		return nil
	}
}

// realLatencyBatchTimeout 计算批量真连接测试的总超时：
// 按核心进程分块估算，每块预留节点超时与启动时间。
func realLatencyBatchTimeout(cfg *model.Config, count int) time.Duration {
	nodeTimeout := 10 * time.Second
	concurrency := 8
	if cfg != nil {
		if cfg.SpeedTest.Timeout > 0 {
			nodeTimeout = time.Duration(cfg.SpeedTest.Timeout) * time.Second
		}
		if cfg.SpeedTest.Concurrency > 0 {
			concurrency = cfg.SpeedTest.Concurrency
		}
	}
	if concurrency > 16 {
		concurrency = 16
	}
	if concurrency < 1 {
		concurrency = 1
	}
	if count <= 0 {
		return nodeTimeout + 10*time.Second
	}
	chunks := (count + concurrency - 1) / concurrency
	return time.Duration(chunks)*(nodeTimeout+9*time.Second) + 15*time.Second
}

// latencyBatchTimeout 计算批量延迟测试的总超时：
// 按并发批次估算，每个节点最多一次单节点超时，并预留调度余量。
func latencyBatchTimeout(cfg *model.Config, count int) time.Duration {
	nodeTimeout := 10 * time.Second
	concurrency := 8
	if cfg != nil {
		if cfg.SpeedTest.Timeout > 0 {
			nodeTimeout = time.Duration(cfg.SpeedTest.Timeout) * time.Second
		}
		if cfg.SpeedTest.Concurrency > 0 {
			concurrency = cfg.SpeedTest.Concurrency
		}
	}
	if count <= 0 {
		return nodeTimeout + 10*time.Second
	}
	batches := (count + concurrency - 1) / concurrency
	return time.Duration(batches)*(nodeTimeout+time.Second) + 15*time.Second
}

// drainLatencyResults 从批量测试通道读取已完成的结果，实时更新延迟与进度。
func (a *App) drainLatencyResults() {
	if a.latencyCh == nil {
		return
	}
	updated := false
	real := a.testingReal
	for {
		select {
		case r, ok := <-a.latencyCh:
			if !ok {
				a.latencyCh = nil
				a.testingAll = false
				a.testingReal = false
				if updated {
					_ = a.st.SaveProfiles()
				}
				a.syncCursorToProfile(a.latencyCursorID)
				if real {
					a.setStatus(fmt.Sprintf("真连接测速完成：共 %d 个，失败 %d 个", a.latencyTotal, a.latencyFailed))
				} else {
					a.setStatus(fmt.Sprintf("延迟测试完成：共 %d 个，失败 %d 个", a.latencyTotal, a.latencyFailed))
				}
				return
			}
			a.latencyDone++
			if p := a.st.ProfileByID(r.ProfileID); p != nil {
				if r.Err != nil || r.LatencyMs <= 0 {
					p.Delay = model.DelayFailed
					a.latencyFailed++
				} else {
					p.Delay = r.LatencyMs
				}
				p.UpdatedAt = model.Now()
				updated = true
			}
		default:
			if updated {
				_ = a.st.SaveProfiles()
				a.syncCursorToProfile(a.latencyCursorID)
			}
			prefix := "正在测试全部节点延迟"
			if real {
				prefix = "正在进行真连接测速"
			}
			a.setStatus(fmt.Sprintf("%s... (%d/%d，失败 %d)", prefix, a.latencyDone, a.latencyTotal, a.latencyFailed))
			return
		}
	}
}

func (a *App) addFromInput(s string) tea.Cmd {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		sub := model.Subscription{
			ID:        model.NewID(),
			URL:       s,
			Remarks:   s,
			Enabled:   true,
			Interval:  a.st.Config.AutoUpdateSub,
			Sort:      len(a.st.Subs) + 1,
			UserAgent: subscription.DefaultUserAgent,
		}
		a.st.Subs = append(a.st.Subs, sub)
		_ = a.st.SaveSubs()
		a.setStatus("已添加订阅，正在更新...")
		return a.updateSubCmd(sub.ID)
	}
	profiles, errs := link.ParseBatch(s)
	if len(profiles) == 0 {
		msg := "未解析到有效节点"
		if len(errs) > 0 {
			msg += ": " + errs[0].Error()
		}
		a.setError(fmt.Errorf("%s", msg))
		return nil
	}
	for i := range profiles {
		a.st.AddProfile(profiles[i])
	}
	_ = a.st.SaveProfiles()
	_ = a.st.SaveConfig()
	note := fmt.Sprintf("已添加 %d 个节点", len(profiles))
	if len(errs) > 0 {
		note += fmt.Sprintf("，%d 条解析失败", len(errs))
	}
	a.setStatus(note)
	return nil
}

func (a *App) updateSubCmd(subID string) tea.Cmd {
	sub := a.st.SubByID(subID)
	if sub == nil {
		return nil
	}
	copySub := *sub
	st := a.st
	cfg := a.st.Config
	proxyAddr := ""
	if a.mgr.Running() && copySub.UsedProxy {
		proxyAddr = core.LocalProxyAddr(cfg)
	}
	return func() tea.Msg {
		ua := copySub.UserAgent
		if strings.TrimSpace(ua) == "" {
			ua = subscription.DefaultUserAgent
		}
		opt := subscription.FetchOptions{
			UserAgent: ua,
			ProxyAddr: proxyAddr,
			Timeout:   time.Duration(cfg.SpeedTest.Timeout) * time.Second,
		}
		profiles, err := subscription.Update(copySub, opt)
		if err != nil {
			return subResultMsg{items: []subUpdateItem{{id: subID, err: err}}}
		}
		st.Profiles = subscription.MergeInto(st.Profiles, subID, profiles)
		if s := st.SubByID(subID); s != nil {
			s.UpdateTime = model.Now()
		}
		return subResultMsg{items: []subUpdateItem{{id: subID, count: len(profiles)}}}
	}
}

func (a *App) previewConfigCmd() tea.Cmd {
	in := a.buildInput()
	if in.Active == nil {
		a.setError(fmt.Errorf("未选择激活节点"))
		return nil
	}
	st := a.st
	return func() tea.Msg {
		coreType, data, err := core.Build(in)
		if err != nil {
			return opResultMsg{err: err}
		}
		path := st.ConfigPath("preview-" + coreType + ".json")
		if err := writeFile(path, data); err != nil {
			return opResultMsg{err: err}
		}
		return opResultMsg{note: fmt.Sprintf("已生成 %s 配置预览: %s", coreType, path)}
	}
}
