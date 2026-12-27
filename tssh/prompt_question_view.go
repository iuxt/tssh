package tssh

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m questionMatch) label() string {
	switch {
	case m.rule < 0:
		return "规则冲突"
	case m.otherTarget:
		return "原目标规则"
	case m.rule > 0:
		return "已配置"
	case m.positional:
		return "按题号"
	default:
		return "未配置"
	}
}

func (m questionMatch) preview(index int) (string, string) {
	switch {
	case m.rule < 0:
		return "多条规则使用相同原文", "请先处理重复规则"
	case m.otherTarget:
		return "从其他登录目标导入", "定位旧规则，删除后可重新导入"
	case m.rule > 0:
		return "按提示原文 · " + m.method, fmt.Sprintf("定位到第 %d 条规则，保留原值", m.rule)
	case m.positional:
		return fmt.Sprintf("按题号 · 第 %d 题", index), fmt.Sprintf("确认后追加规则，将优先于第 %d 题", index)
	default:
		return "无匹配规则", "追加一条规则，只填入提示原文"
	}
}

func (p *sshPrompt) questionPreview() (int, []string, int) {
	width, height := max(1, p.width), max(1, p.height)
	q, d := p.picker.questions, p.picker
	// Header, frame, column labels, preview title, status, hint and actions.
	list := min(len(q.Items), max(1, (height-8)/2))
	size := max(1, height-8-list)
	if len(q.Items) == 0 {
		return 0, nil, size
	}
	s := visibleQuestion(q.Items[d.selected].Text)
	if width < 24 || height < 10 {
		list, size = 0, max(1, height-3)
	} else {
		width -= 4
	}
	return list, strings.Split(ansi.Hardwrap(s, width, true), "\n"), size
}

func (p *sshPrompt) questionFeedback() (string, string, string) {
	q, d := p.picker.questions, p.picker
	confirm := fitPromptActions(p.width, promptShortcut("Esc", "取消"), promptShortcut("Y", "确认"))
	if d.clearing {
		return "清除临时登录提示？", "已保存的规则不会改变。", confirm
	}
	if d.confirming {
		return fmt.Sprintf("将优先于第 %d 题，继续？", q.Items[d.selected].Index), "已有规则会保留。", confirm
	}
	back, clear := promptShortcut("Esc", "返回"), promptShortcut("Ctrl+U", "清除")
	retry := ""
	if d.fromEditor {
		retry = promptShortcut("Ctrl+R", "重新试登录")
	}
	if len(q.Items) == 0 {
		return fmt.Sprintf("已跳过 %d 个提示", q.Skipped), "请在登录应答中按题号配置。", fitPromptActions(p.width, back, retry, clear)
	}
	item, m := q.Items[d.selected], d.matches[d.selected]
	_, desc := m.preview(item.Index)
	status := fmt.Sprintf("第 %d 题", item.Index)
	if item.Count > 1 {
		status += fmt.Sprintf("  ×%d", item.Count)
	}
	status += " · " + desc
	hint := "␠ 表示空格。提示每次变化时请用题号。仅暂存问题，不记录回答。"
	if q.Skipped > 0 {
		hint = fmt.Sprintf("跳过 %d 个过长、无效或超限的提示。请按题号配置。", q.Skipped)
	}
	if d.err != "" {
		hint = promptColor("1;31", d.err)
	}
	var enter string
	if m.rule > 0 {
		enter = promptShortcut("Enter", "定位")
	} else if m.rule == 0 {
		enter = promptShortcut("Enter", "导入")
	}
	return status, hint, fitPromptActions(p.width, enter, back, promptShortcut("↑↓", "选择"), retry, clear, promptShortcut("PgUp/PgDn", "原文翻页"))
}

func (p *sshPrompt) questionPickerView() tea.View {
	q, d := p.picker.questions, p.picker
	width, height := max(1, p.width), max(1, p.height)
	list, preview, size := p.questionPreview()
	status, hint, keys := p.questionFeedback()
	offset := min(d.offset, max(0, len(preview)-size))
	end := min(len(preview), offset+size)
	var lines []string
	if width < 24 || height < 10 {
		lines = []string{status}
		if !d.clearing && !d.confirming {
			lines = append(lines, preview[offset:end]...)
		}
		lines = append(lines, keys, hint)
	} else {
		w := width - 4
		heading := " 上次登录提示"
		if d.fromEditor {
			heading = " 试登录提示"
		}
		title := promptColor(promptAccent, heading) + "  " + q.Alias
		lines = append(lines, promptLineWithStatus(title, connectionText(q.User+"@"+q.Addr), width))
		var body []string
		if list > 0 {
			body = append(body, promptColor(promptMuted, promptLineWithStatus("  题号  提示原文", "匹配状态", w)))
			start := max(0, min(d.selected-list/2, len(q.Items)-list))
			for i := start; i < start+list; i++ {
				entry := q.Items[i]
				label := d.matches[i].label()
				text := fmt.Sprintf("%02d    ", entry.Index) + visibleQuestion(entry.Text)
				text = fitPromptText(text, w-4-ansi.StringWidth(label)) + "  " + label
				if i == d.selected {
					text = promptColor(promptActive, "› "+text)
				} else {
					text = "  " + text
				}
				body = append(body, text)
			}
			if size >= 6 && w >= 52 && len(preview) == 1 && ansi.StringWidth(preview[0]) <= w-18 {
				current, action := d.matches[d.selected].preview(q.Items[d.selected].Index)
				if !d.clearing && !d.confirming {
					item := q.Items[d.selected]
					status = fmt.Sprintf("第 %d 题 · 出现 %d 次", item.Index, item.Count)
				}
				body = append(body, "", editorSection("匹配预览", w), "",
					promptColor(promptMuted, "  提示原文    ")+"「"+preview[0]+"」",
					promptColor(promptMuted, "  当前规则    ")+current,
					promptColor(promptMuted, "  按回车后    ")+action)
			} else {
				title := "提示原文"
				if len(preview) > size {
					title += fmt.Sprintf("  %d–%d/%d  PgUp/PgDn", offset+1, end, len(preview))
				}
				body = append(body, editorSection(title, w))
				body = append(body, preview[offset:end]...)
			}
		} else {
			body = append(body, "没有可导入的提示原文。")
		}
		for len(body) < height-6 {
			body = append(body, "")
		}
		for i, line := range body {
			body[i] = " " + fitPromptText(line, w)
		}
		lines = append(lines, promptFrame(body, width, 0)...)
		lines = append(lines, promptColor(promptAccent, status), promptColor(promptMuted, hint), keys)
	}
	lines = lines[:min(height, len(lines))]
	for i, line := range lines {
		lines[i] = promptSurfaceLine(line, width, i == len(lines)-1)
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.MouseMode = promptMouseMode()
	return v
}
