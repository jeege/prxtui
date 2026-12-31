package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"prxtui/internal/model"
)

var ruleModes = []string{model.RuleModeRule, model.RuleModeGlobal, model.RuleModeDirect}

var ruleModeNames = map[string]string{
	model.RuleModeRule:   "规则",
	model.RuleModeGlobal: "全局",
	model.RuleModeDirect: "直连",
}

func (a *App) outboundName(tag string) string {
	switch tag {
	case "", model.TagProxy:
		return "proxy"
	case model.TagDirect:
		return "direct"
	case model.TagBlock:
		return "block"
	case model.TagDNSOut:
		return "dns-out"
	}
	if p := a.st.FindProfileByRemarkOrID(tag); p != nil {
		return "节点:" + p.Remarks
	}
	return tag
}

func ruleSummary(r model.Rule) string {
	var parts []string
	if len(r.Domain) > 0 {
		parts = append(parts, "域名="+strings.Join(r.Domain, ","))
	}
	if len(r.IP) > 0 {
		parts = append(parts, "IP="+strings.Join(r.IP, ","))
	}
	if r.Port != "" {
		parts = append(parts, "端口="+r.Port)
	}
	if r.Network != "" {
		parts = append(parts, "网络="+r.Network)
	}
	if len(r.Protocol) > 0 {
		parts = append(parts, "协议="+strings.Join(r.Protocol, ","))
	}
	if len(r.InboundTag) > 0 {
		parts = append(parts, "入站="+strings.Join(r.InboundTag, ","))
	}
	if len(r.Process) > 0 {
		parts = append(parts, "进程="+strings.Join(r.Process, ","))
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, " ")
}

func (a *App) viewRouting(height int) string {
	routing := a.activeRouting()
	var lines []string
	if routing == nil {
		return joinLines([]string{mutedStyle.Render("暂无路由规则集")}, height)
	}
	rules := routing.Rules
	a.ruleCursor = clamp(a.ruleCursor, 0, len(rules)-1)
	visible := height - 4
	if visible < 1 {
		visible = 1
	}
	offset := window(a.ruleCursor, a.ruleOffset, visible, len(rules))
	a.ruleOffset = offset

	head := fmt.Sprintf("路由集 [%d/%d]: %s (%d 条规则)  模式: %s  最终出站: %s",
		a.routingCursor+1, len(a.st.Routings), routing.Remarks, len(rules),
		ruleModeNames[a.st.Config.RuleMode], a.outboundName(routing.FinalOutbound()))
	lines = append(lines, titleStyle.Render(head))
	lines = append(lines, mutedStyle.Render("a 添加 | e 编辑 | d 删除 | Space 启停 | m 切换模式 | f 最终出站 | [ ] 切换路由集 | n 新建路由集 | D 删除路由集"))
	lines = append(lines, headStyle.Render(padRight("启用", 4)+" "+padRight("备注", 18)+" "+padRight("出站", 12)+" 规则条件"))

	for i := offset; i < offset+visible && i < len(rules); i++ {
		r := rules[i]
		mark := "否"
		if r.Enabled {
			mark = "是"
		}
		row := padRight(mark, 4) + " " + padRight(r.Remarks, 18) + " " + padRight(a.outboundName(r.OutboundTag), 12) + " " + ruleSummary(r)
		if i == a.ruleCursor {
			lines = append(lines, highlightRow(row, a.width))
		} else {
			lines = append(lines, row)
		}
	}
	if len(rules) == 0 {
		lines = append(lines, mutedStyle.Render("  暂无规则，按 a 添加"))
	}
	return joinLines(lines, height)
}

func ruleToLine(r model.Rule) string {
	return strings.Join([]string{
		r.OutboundTag,
		r.Remarks,
		strings.Join(r.Domain, ","),
		strings.Join(r.IP, ","),
		r.Port,
		r.Network,
		strings.Join(r.Protocol, ","),
	}, "|")
}

func parseRuleLine(line string, base model.Rule) (model.Rule, error) {
	parts := strings.Split(line, "|")
	if len(parts) < 2 {
		return base, fmt.Errorf("格式错误，应为: 出站|备注|域名|IP|端口|网络|协议")
	}
	for len(parts) < 7 {
		parts = append(parts, "")
	}
	clean := func(s string) string { return strings.TrimSpace(s) }
	splitCSV := func(s string) []string {
		s = clean(s)
		if s == "" {
			return nil
		}
		var out []string
		for _, item := range strings.Split(s, ",") {
			if v := strings.TrimSpace(item); v != "" {
				out = append(out, v)
			}
		}
		return out
	}
	r := base
	if r.ID == "" {
		r.ID = model.NewID()
	}
	r.OutboundTag = clean(parts[0])
	if r.OutboundTag == "" {
		r.OutboundTag = model.TagProxy
	}
	r.Remarks = clean(parts[1])
	r.Domain = splitCSV(parts[2])
	r.IP = splitCSV(parts[3])
	r.Port = clean(parts[4])
	r.Network = strings.ToLower(clean(parts[5]))
	r.Protocol = splitCSV(parts[6])
	if len(r.Domain) == 0 && len(r.IP) == 0 && r.Port == "" && r.Network == "" && len(r.Protocol) == 0 {
		return r, fmt.Errorf("至少需要填写域名、IP、端口、网络或协议之一")
	}
	return r, nil
}

func (a *App) updateRouting(msg tea.KeyMsg) tea.Cmd {
	routing := a.activeRouting()
	if routing == nil {
		return nil
	}
	switch msg.String() {
	case "up", "k":
		a.ruleCursor--
		if a.ruleCursor < 0 {
			a.ruleCursor = 0
		}
	case "down", "j":
		a.ruleCursor++
		if a.ruleCursor >= len(routing.Rules) {
			a.ruleCursor = len(routing.Rules) - 1
		}
		if a.ruleCursor < 0 {
			a.ruleCursor = 0
		}
	case " ":
		if len(routing.Rules) == 0 {
			return nil
		}
		a.ruleCursor = clamp(a.ruleCursor, 0, len(routing.Rules)-1)
		routing.Rules[a.ruleCursor].Enabled = !routing.Rules[a.ruleCursor].Enabled
		_ = a.st.SaveRoutings()
		return a.afterConfigChange(true, "已切换规则状态: "+routing.Rules[a.ruleCursor].Remarks)
	case "a":
		routingID := routing.ID
		a.prompt("添加规则 (出站|备注|域名|IP|端口|网络|协议)", "", func(s string) tea.Cmd {
			r, err := parseRuleLine(s, model.Rule{Enabled: true})
			if err != nil {
				a.setError(err)
				return nil
			}
			for i := range a.st.Routings {
				if a.st.Routings[i].ID == routingID {
					a.st.Routings[i].Rules = append(a.st.Routings[i].Rules, r)
					break
				}
			}
			_ = a.st.SaveRoutings()
			return a.afterConfigChange(true, "已添加规则")
		})
	case "e":
		if len(routing.Rules) == 0 {
			return nil
		}
		a.ruleCursor = clamp(a.ruleCursor, 0, len(routing.Rules)-1)
		routingID := routing.ID
		rule := routing.Rules[a.ruleCursor]
		ruleIdx := a.ruleCursor
		a.prompt("编辑规则 (出站|备注|域名|IP|端口|网络|协议)", ruleToLine(rule), func(s string) tea.Cmd {
			updated, err := parseRuleLine(s, rule)
			if err != nil {
				a.setError(err)
				return nil
			}
			for i := range a.st.Routings {
				if a.st.Routings[i].ID == routingID && ruleIdx < len(a.st.Routings[i].Rules) {
					a.st.Routings[i].Rules[ruleIdx] = updated
					break
				}
			}
			_ = a.st.SaveRoutings()
			return a.afterConfigChange(true, "已修改规则")
		})
	case "d":
		if len(routing.Rules) == 0 {
			return nil
		}
		a.ruleCursor = clamp(a.ruleCursor, 0, len(routing.Rules)-1)
		routingID := routing.ID
		ruleIdx := a.ruleCursor
		name := routing.Rules[a.ruleCursor].Remarks
		if name == "" {
			name = fmt.Sprintf("#%d", ruleIdx+1)
		}
		a.confirm("确认删除规则 "+name+" ?", func() tea.Cmd {
			for i := range a.st.Routings {
				if a.st.Routings[i].ID == routingID && ruleIdx < len(a.st.Routings[i].Rules) {
					rules := a.st.Routings[i].Rules
					a.st.Routings[i].Rules = append(rules[:ruleIdx], rules[ruleIdx+1:]...)
					break
				}
			}
			_ = a.st.SaveRoutings()
			return a.afterConfigChange(true, "已删除规则")
		})
	case "m":
		cur := a.st.Config.RuleMode
		next := ruleModes[0]
		for i, m := range ruleModes {
			if m == cur {
				next = ruleModes[(i+1)%len(ruleModes)]
				break
			}
		}
		a.st.Config.RuleMode = next
		return a.afterConfigChange(true, "规则模式已切换为: "+ruleModeNames[next])
	case "f":
		routingID := routing.ID
		a.prompt("最终出站 (proxy/direct/block/节点备注)", routing.FinalOutbound(), func(s string) tea.Cmd {
			for i := range a.st.Routings {
				if a.st.Routings[i].ID == routingID {
					a.st.Routings[i].FinalOutboundTag = strings.TrimSpace(s)
					break
				}
			}
			_ = a.st.SaveRoutings()
			return a.afterConfigChange(true, "已修改最终出站")
		})
	case "[":
		a.cycleRouting(-1)
		_ = a.st.SaveRoutings()
		return a.afterConfigChange(true, "已切换路由集: "+a.activeRouting().Remarks)
	case "]":
		a.cycleRouting(1)
		_ = a.st.SaveRoutings()
		return a.afterConfigChange(true, "已切换路由集: "+a.activeRouting().Remarks)
	case "n":
		a.prompt("新建路由集名称", "", func(s string) tea.Cmd {
			s = strings.TrimSpace(s)
			if s == "" {
				a.setError(fmt.Errorf("名称不能为空"))
				return nil
			}
			item := model.RoutingItem{
				ID:               model.NewID(),
				Remarks:          s,
				Enabled:          true,
				Sort:             len(a.st.Routings) + 1,
				FinalOutboundTag: model.TagProxy,
				Rules: []model.Rule{
					{ID: model.NewID(), Remarks: "绕过局域网IP", OutboundTag: model.TagDirect, IP: []string{"geoip:private"}, Enabled: true},
					{ID: model.NewID(), Remarks: "绕过局域网域名", OutboundTag: model.TagDirect, Domain: []string{"geosite:private"}, Enabled: true},
				},
			}
			for i := range a.st.Routings {
				a.st.Routings[i].IsActive = false
			}
			a.st.Routings = append(a.st.Routings, item)
			a.routingCursor = len(a.st.Routings) - 1
			_ = a.st.SaveRoutings()
			return nil
		})
	case "D":
		if len(a.st.Routings) <= 1 {
			a.setError(fmt.Errorf("至少保留一个路由集"))
			return nil
		}
		a.routingCursor = clamp(a.routingCursor, 0, len(a.st.Routings)-1)
		id, name := a.st.Routings[a.routingCursor].ID, a.st.Routings[a.routingCursor].Remarks
		a.confirm("确认删除路由集 "+name+" ?", func() tea.Cmd {
			for i := range a.st.Routings {
				if a.st.Routings[i].ID == id {
					wasActive := a.st.Routings[i].IsActive
					a.st.Routings = append(a.st.Routings[:i], a.st.Routings[i+1:]...)
					if wasActive && len(a.st.Routings) > 0 {
						a.st.Routings[0].IsActive = true
					}
					break
				}
			}
			a.routingCursor = clamp(a.routingCursor, 0, len(a.st.Routings)-1)
			a.ruleCursor = 0
			_ = a.st.SaveRoutings()
			return a.afterConfigChange(true, "已删除路由集")
		})
	}
	return nil
}

func (a *App) cycleRouting(delta int) {
	if len(a.st.Routings) == 0 {
		return
	}
	idx := 0
	for i := range a.st.Routings {
		if a.st.Routings[i].IsActive {
			idx = i
			break
		}
	}
	idx = (idx + delta + len(a.st.Routings)) % len(a.st.Routings)
	for i := range a.st.Routings {
		a.st.Routings[i].IsActive = i == idx
	}
	a.routingCursor = idx
	a.ruleCursor = 0
	a.ruleOffset = 0
}
