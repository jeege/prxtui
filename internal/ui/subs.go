package ui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"prxtui/internal/core"
	"prxtui/internal/model"
	"prxtui/internal/subscription"
)

func formatUnix(ts int64) string {
	if ts <= 0 {
		return "从未"
	}
	return time.Unix(ts, 0).Format("01-02 15:04")
}

func (a *App) viewSubs(height int) string {
	total := len(a.st.Subs)
	a.subCursor = clamp(a.subCursor, 0, total-1)
	visible := height - 3
	if visible < 1 {
		visible = 1
	}
	offset := window(a.subCursor, a.subOffset, visible, total)
	a.subOffset = offset

	urlW := 40
	if a.width < 110 {
		urlW = 28
	}
	var lines []string
	lines = append(lines, titleStyle.Render(fmt.Sprintf("订阅列表 (%d)", total))+"  "+mutedStyle.Render("a 添加 | u 更新 | U 全部更新 | e 地址 | r 备注 | f 过滤 | p 走代理 | Space 启用 | d 删除 | Enter 查看节点"))
	header := padRight("备注", 20) + " " + padLeft("节点", 5) + " " + padRight("启用", 4) + " " + padRight("代理", 4) + " " + padRight("间隔(分)", 8) + " " + padRight("上次更新", 12) + " " + padRight("地址", urlW)
	lines = append(lines, headStyle.Render(header))
	for i := offset; i < offset+visible && i < total; i++ {
		sub := a.st.Subs[i]
		enabled := "否"
		if sub.Enabled {
			enabled = "是"
		}
		proxy := "否"
		if sub.UsedProxy {
			proxy = "是"
		}
		row := padRight(sub.Remarks, 20) + " " + padLeft(fmt.Sprint(a.st.SubProfileCount(sub.ID)), 5) + " " +
			padRight(enabled, 4) + " " + padRight(proxy, 4) + " " + padRight(fmt.Sprint(sub.Interval), 8) + " " +
			padRight(formatUnix(sub.UpdateTime), 12) + " " + padRight(sub.URL, urlW)
		if i == a.subCursor {
			lines = append(lines, highlightRow(row, a.width))
		} else {
			lines = append(lines, row)
		}
	}
	if total == 0 {
		lines = append(lines, mutedStyle.Render("  暂无订阅，按 a 添加订阅地址"))
	}
	return joinLines(lines, height)
}

func (a *App) currentSub() *model.Subscription {
	if len(a.st.Subs) == 0 {
		a.subCursor = 0
		return nil
	}
	a.subCursor = clamp(a.subCursor, 0, len(a.st.Subs)-1)
	return &a.st.Subs[a.subCursor]
}

func (a *App) updateSubs(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up", "k":
		a.subCursor--
		if a.subCursor < 0 {
			a.subCursor = 0
		}
	case "down", "j":
		a.subCursor++
		if a.subCursor >= len(a.st.Subs) {
			a.subCursor = len(a.st.Subs) - 1
		}
		if a.subCursor < 0 {
			a.subCursor = 0
		}
	case "a":
		a.prompt("添加订阅地址 (URL)", "", func(s string) tea.Cmd {
			s = strings.TrimSpace(s)
			if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
				a.setError(fmt.Errorf("订阅地址必须以 http:// 或 https:// 开头"))
				return nil
			}
			remarks := s
			if idx := strings.Index(remarks, "://"); idx >= 0 {
				remarks = strings.SplitN(remarks[idx+3:], "/", 2)[0]
			}
			sub := model.Subscription{
				ID:        model.NewID(),
				Remarks:   remarks,
				URL:       s,
				Enabled:   true,
				Interval:  a.st.Config.AutoUpdateSub,
				Sort:      len(a.st.Subs) + 1,
				UserAgent: subscription.DefaultUserAgent,
			}
			a.st.Subs = append(a.st.Subs, sub)
			_ = a.st.SaveSubs()
			a.setStatus("已添加订阅，正在更新...")
			return a.updateSubCmd(sub.ID)
		})
	case "e":
		sub := a.currentSub()
		if sub == nil {
			return nil
		}
		id := sub.ID
		a.prompt("修改订阅地址", sub.URL, func(s string) tea.Cmd {
			target := a.st.SubByID(id)
			if target == nil || s == "" {
				return nil
			}
			target.URL = s
			_ = a.st.SaveSubs()
			a.setStatus("已修改订阅地址")
			return nil
		})
	case "r":
		sub := a.currentSub()
		if sub == nil {
			return nil
		}
		id := sub.ID
		a.prompt("修改订阅备注", sub.Remarks, func(s string) tea.Cmd {
			target := a.st.SubByID(id)
			if target == nil {
				return nil
			}
			target.Remarks = s
			_ = a.st.SaveSubs()
			a.setStatus("已修改订阅备注")
			return nil
		})
	case "f":
		sub := a.currentSub()
		if sub == nil {
			return nil
		}
		id := sub.ID
		a.prompt("过滤正则（留空不过滤）", sub.Filter, func(s string) tea.Cmd {
			target := a.st.SubByID(id)
			if target == nil {
				return nil
			}
			target.Filter = s
			_ = a.st.SaveSubs()
			a.setStatus("已修改过滤规则，更新订阅后生效")
			return nil
		})
	case "i":
		sub := a.currentSub()
		if sub == nil {
			return nil
		}
		id := sub.ID
		a.prompt("更新间隔（分钟，0 为不自动更新）", fmt.Sprint(sub.Interval), func(s string) tea.Cmd {
			var n int
			if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d", &n); err != nil {
				n = 0
			}
			if n < 0 {
				n = 0
			}
			target := a.st.SubByID(id)
			if target == nil {
				return nil
			}
			target.Interval = n
			_ = a.st.SaveSubs()
			a.setStatus("已更新订阅间隔")
			return nil
		})
	case "p":
		sub := a.currentSub()
		if sub == nil {
			return nil
		}
		sub.UsedProxy = !sub.UsedProxy
		_ = a.st.SaveSubs()
		a.setStatus("更新订阅走代理: " + boolText(sub.UsedProxy))
	case " ":
		sub := a.currentSub()
		if sub == nil {
			return nil
		}
		sub.Enabled = !sub.Enabled
		_ = a.st.SaveSubs()
		a.setStatus("订阅已" + enabledText(sub.Enabled))
	case "u":
		sub := a.currentSub()
		if sub == nil {
			return nil
		}
		a.setStatus("正在更新订阅 " + sub.Remarks + " ...")
		return a.updateSubCmd(sub.ID)
	case "U":
		return a.updateAllSubsCmd()
	case "d":
		sub := a.currentSub()
		if sub == nil {
			return nil
		}
		id, name := sub.ID, sub.Remarks
		a.confirm("确认删除订阅 "+name+" 及其节点？", func() tea.Cmd {
			for i := range a.st.Subs {
				if a.st.Subs[i].ID == id {
					a.st.Subs = append(a.st.Subs[:i], a.st.Subs[i+1:]...)
					break
				}
			}
			removed := a.st.RemoveProfilesBySub(id)
			_ = a.st.SaveAll()
			a.clampCursors()
			return a.afterConfigChange(true, fmt.Sprintf("已删除订阅及其 %d 个节点", removed))
		})
	case "enter":
		sub := a.currentSub()
		if sub == nil {
			return nil
		}
		a.profileFilter = "sub:" + sub.ID
		a.profileCursor = 0
		a.profileOffset = 0
		a.page = pageProfiles
	}
	return nil
}

func boolText(v bool) string {
	if v {
		return "是"
	}
	return "否"
}

func enabledText(v bool) string {
	if v {
		return "启用"
	}
	return "禁用"
}

func (a *App) dueSubs() []model.Subscription {
	now := model.Now()
	var due []model.Subscription
	for _, sub := range a.st.Subs {
		if !sub.Enabled || sub.Interval <= 0 || sub.UpdateTime <= 0 {
			continue
		}
		if now >= sub.UpdateTime+int64(sub.Interval)*60 {
			due = append(due, sub)
		}
	}
	return due
}

func (a *App) updateAllSubsCmd() tea.Cmd {
	var list []model.Subscription
	for _, sub := range a.st.Subs {
		if sub.Enabled {
			list = append(list, sub)
		}
	}
	if len(list) == 0 {
		a.setError(fmt.Errorf("没有启用的订阅"))
		return nil
	}
	a.subUpdating = true
	a.setStatus(fmt.Sprintf("正在更新 %d 个订阅...", len(list)))
	return a.updateSubListCmd(list)
}

func (a *App) updateSubListCmd(list []model.Subscription) tea.Cmd {
	targets := append([]model.Subscription(nil), list...)
	st := a.st
	cfgCopy := *a.st.Config
	cfg := &cfgCopy
	running := a.mgr.Running()
	proxyAddr := ""
	if running {
		proxyAddr = core.LocalProxyAddr(cfg)
	}
	return func() tea.Msg {
		var items []subUpdateItem
		for _, sub := range targets {
			ua := sub.UserAgent
			if strings.TrimSpace(ua) == "" {
				ua = subscription.DefaultUserAgent
			}
			opt := subscription.FetchOptions{
				UserAgent: ua,
				Timeout:   time.Duration(cfg.SpeedTest.Timeout) * time.Second,
			}
			if running && sub.UsedProxy {
				opt.ProxyAddr = proxyAddr
			}
			profiles, err := subscription.Update(sub, opt)
			if err != nil {
				items = append(items, subUpdateItem{id: sub.ID, err: err})
				continue
			}
			st.Profiles = subscription.MergeInto(st.Profiles, sub.ID, profiles)
			if s := st.SubByID(sub.ID); s != nil {
				s.UpdateTime = model.Now()
			}
			items = append(items, subUpdateItem{id: sub.ID, count: len(profiles)})
		}
		return subResultMsg{items: items}
	}
}
