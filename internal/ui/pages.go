package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"prxtui/internal/core"
	"prxtui/internal/model"
	"prxtui/internal/stats"
	"prxtui/internal/sysproxy"
)

func (a *App) viewStats(height int) string {
	cfg := a.st.Config
	var lines []string
	lines = append(lines, titleStyle.Render("流量统计与连接")+"  "+mutedStyle.Render("x 启动/停止核心 | 每秒自动刷新"))
	runState := mutedStyle.Render("核心未运行")
	if a.mgr.Running() {
		runState = okStyle.Render(fmt.Sprintf("核心 %s 运行中，本地代理 %s", a.runningCore, core.LocalProxyAddr(cfg)))
	}
	lines = append(lines, "状态: "+runState)
	active := "未选择"
	if p := a.st.ActiveProfile(); p != nil {
		active = fmt.Sprintf("%s (%s %s) %s", p.Remarks, p.DisplayType(), p.Addr(), p.TransportDisplay())
	}
	lines = append(lines, "活动节点: "+active)
	lines = append(lines, "系统代理: "+sysproxy.Current()+"    模式: "+sysProxyLabel(cfg.Proxy.Type))
	lines = append(lines, fmt.Sprintf("实时速率: ↑ %s   ↓ %s", stats.FormatRate(a.statSnap.Up), stats.FormatRate(a.statSnap.Down)))
	lines = append(lines, fmt.Sprintf("累计流量: ↑ %s   ↓ %s   当前连接: %d",
		stats.FormatBytes(a.statSnap.UpTotal), stats.FormatBytes(a.statSnap.DownTotal), a.statSnap.Conns))
	if a.statSnap.Memory > 0 {
		lines = append(lines, fmt.Sprintf("内存占用: %s", stats.FormatBytes(a.statSnap.Memory)))
	}
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", maxInt(a.width, 20))))
	if a.runningCore == model.CoreSingBox || len(a.conns) > 0 {
		lines = append(lines, headStyle.Render(padRight("主机", 36)+" "+padRight("网络", 6)+" "+padRight("出站", 12)+" "+padRight("规则", 18)+" "+padLeft("上传", 9)+" "+padLeft("下载", 9)))
		remain := height - len(lines)
		if remain > 0 {
			for i, c := range a.conns {
				if i >= remain {
					lines = append(lines, mutedStyle.Render(fmt.Sprintf("... 共 %d 条连接", len(a.conns))))
					break
				}
				row := padRight(c.Host, 36) + " " + padRight(c.Network, 6) + " " + padRight(c.Outbound, 12) + " " +
					padRight(c.Rule, 18) + " " + padLeft(stats.FormatBytes(c.Upload), 9) + " " + padLeft(stats.FormatBytes(c.Download), 9)
				lines = append(lines, row)
			}
		}
	} else if a.mgr.Running() {
		lines = append(lines, mutedStyle.Render("当前核心不提供连接详情（sing-box 可查看连接列表）"))
	}
	return joinLines(lines, height)
}

func (a *App) updateStats(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "x":
		if a.mgr.Running() {
			return a.stopCmd()
		}
		if a.st.ActiveProfile() == nil {
			a.setError(fmt.Errorf("请先选择活动节点"))
			return nil
		}
		return a.startCmd(false)
	}
	return nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (a *App) viewLogs(height int) string {
	logs := a.mgr.Logs()
	visible := height - 2
	if visible < 1 {
		visible = 1
	}
	var lines []string
	followText := "跟随: 开启"
	if !a.logFollow {
		followText = "跟随: 关闭"
	}
	lines = append(lines, titleStyle.Render(fmt.Sprintf("核心日志 (%d 行)", len(logs)))+"  "+mutedStyle.Render(followText+" | ↑↓ 滚动 | f 切换跟随 | c 清空日志 | x 启动/停止核心"))
	start := 0
	if a.logFollow {
		start = len(logs) - visible
	} else {
		start = len(logs) - visible - a.logOffset
	}
	if start < 0 {
		start = 0
	}
	if start > len(logs)-visible {
		start = len(logs) - visible
	}
	if start < 0 {
		start = 0
	}
	end := start + visible
	if end > len(logs) {
		end = len(logs)
	}
	for i := start; i < end; i++ {
		lines = append(lines, truncate(logs[i], a.width))
	}
	if len(logs) == 0 {
		lines = append(lines, mutedStyle.Render("暂无日志"))
	}
	return joinLines(lines, height)
}

func (a *App) updateLogs(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up", "k":
		a.logFollow = false
		a.logOffset++
	case "down", "j":
		if a.logOffset > 0 {
			a.logOffset--
		}
		if a.logOffset <= 0 {
			a.logFollow = true
		}
	case "pgup":
		a.logFollow = false
		a.logOffset += 10
	case "pgdown":
		a.logOffset -= 10
		if a.logOffset <= 0 {
			a.logOffset = 0
			a.logFollow = true
		}
	case "f":
		a.logFollow = !a.logFollow
		if a.logFollow {
			a.logOffset = 0
		}
	case "c":
		a.mgr.ClearLogs()
		a.setStatus("已清空日志")
	case "x":
		if a.mgr.Running() {
			return a.stopCmd()
		}
		if a.st.ActiveProfile() == nil {
			a.setError(fmt.Errorf("请先选择活动节点"))
			return nil
		}
		return a.startCmd(false)
	}
	return nil
}

func (a *App) refreshBackups() {
	a.backups = a.st.ListBackups()
	a.backupCursor = clamp(a.backupCursor, 0, len(a.backups)-1)
}

func (a *App) viewBackup(height int) string {
	a.backupCursor = clamp(a.backupCursor, 0, len(a.backups)-1)
	visible := height - 3
	if visible < 1 {
		visible = 1
	}
	offset := window(a.backupCursor, 0, visible, len(a.backups))
	var lines []string
	lines = append(lines, titleStyle.Render(fmt.Sprintf("备份与恢复 (%d)", len(a.backups)))+"  "+mutedStyle.Render("b 创建备份 | Enter 恢复 | d 删除 | r 刷新"))
	lines = append(lines, mutedStyle.Render("备份目录: "+a.st.BackupDir()))
	for i := offset; i < offset+visible && i < len(a.backups); i++ {
		path := a.backups[i]
		info, err := os.Stat(path)
		size := int64(0)
		mod := time.Time{}
		if err == nil {
			size = info.Size()
			mod = info.ModTime()
		}
		row := padRight(filepath.Base(path), 44) + " " + padLeft(stats.FormatBytes(size), 10) + " " + padRight(mod.Format("2006-01-02 15:04:05"), 20) + " " + path
		if i == a.backupCursor {
			lines = append(lines, highlightRow(row, a.width))
		} else {
			lines = append(lines, row)
		}
	}
	if len(a.backups) == 0 {
		lines = append(lines, mutedStyle.Render("暂无备份，按 b 创建备份（打包 config/profiles/subscriptions/routings）"))
	}
	return joinLines(lines, height)
}

func (a *App) updateBackup(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up", "k":
		a.backupCursor--
		if a.backupCursor < 0 {
			a.backupCursor = 0
		}
	case "down", "j":
		a.backupCursor++
		if a.backupCursor >= len(a.backups) {
			a.backupCursor = len(a.backups) - 1
		}
		if a.backupCursor < 0 {
			a.backupCursor = 0
		}
	case "r":
		a.refreshBackups()
		a.setStatus("已刷新备份列表")
	case "b":
		st := a.st
		a.setStatus("正在创建备份...")
		return func() tea.Msg {
			res, err := st.Backup()
			if err != nil {
				return opResultMsg{err: err}
			}
			return opResultMsg{note: res.Message}
		}
	case "enter":
		if len(a.backups) == 0 {
			return nil
		}
		a.backupCursor = clamp(a.backupCursor, 0, len(a.backups)-1)
		path := a.backups[a.backupCursor]
		a.confirm("确认从 "+filepath.Base(path)+" 恢复配置？", func() tea.Cmd {
			st := a.st
			a.setStatus("正在恢复备份...")
			return func() tea.Msg {
				res, err := st.Restore(path)
				if err != nil {
					return opResultMsg{err: err}
				}
				return opResultMsg{note: res.Message}
			}
		})
	case "d":
		if len(a.backups) == 0 {
			return nil
		}
		a.backupCursor = clamp(a.backupCursor, 0, len(a.backups)-1)
		path := a.backups[a.backupCursor]
		a.confirm("确认删除备份 "+filepath.Base(path)+" ?", func() tea.Cmd {
			if err := os.Remove(path); err != nil {
				a.setError(err)
				return nil
			}
			a.refreshBackups()
			a.setStatus("已删除备份")
			return nil
		})
	}
	return nil
}
