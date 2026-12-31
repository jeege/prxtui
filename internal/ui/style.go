package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

var (
	tabActiveStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("16")).
			Background(lipgloss.Color("39")).
			Padding(0, 1)
	tabStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("250")).
			Padding(0, 1)
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	mutedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	okStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	errStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	warnStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	selStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("229")).Background(lipgloss.Color("60"))
	headStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("111"))
	boxStyle   = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("60")).
			Padding(1, 2)
	keyStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("39"))
)

// truncate 按终端显示宽度截断字符串。
func truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= width {
		return s
	}
	if width <= 1 {
		return "…"
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if w+rw > width-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteString("…")
	return b.String()
}

// padRight 按显示宽度在右侧补空格。
func padRight(s string, width int) string {
	s = truncate(s, width)
	w := runewidth.StringWidth(s)
	if w < width {
		s += strings.Repeat(" ", width-w)
	}
	return s
}

// padLeft 按显示宽度在左侧补空格。
func padLeft(s string, width int) string {
	s = truncate(s, width)
	w := runewidth.StringWidth(s)
	if w < width {
		s = strings.Repeat(" ", width-w) + s
	}
	return s
}

// window 返回列表可视区域的起始下标，确保 cursor 可见。
func window(cursor, offset, height, total int) int {
	if height <= 0 || total <= height {
		return 0
	}
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+height {
		offset = cursor - height + 1
	}
	if offset < 0 {
		offset = 0
	}
	if offset > total-height {
		offset = total - height
	}
	return offset
}

// clamp 限制下标范围。
func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// highlightRow 将整行包裹为选中样式。
func highlightRow(line string, width int) string {
	return selStyle.Render(padRight(line, width))
}

// joinLines 将多行拼接，保证至少 height 行，避免界面抖动。
func joinLines(lines []string, height int) string {
	for len(lines) < height {
		lines = append(lines, "")
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}
