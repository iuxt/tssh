/*
MIT License

Copyright (c) 2023-2026 The Trzsz SSH Authors.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

package tssh

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (e *hostConfigEditor) displayValue(index, width int) string {
	field := hostEditorFields[index]
	value := e.values[index]
	if field.key == "Answers" {
		return fitPromptText(e.answerSummary()+" ↵", width)
	}
	if field.forward != 0 {
		summary := "添加规则 ↵"
		if count := len(forwardEditorLines(value)); count > 0 {
			summary = fmt.Sprintf("%d 条规则 ↵", count)
		}
		return fitPromptText(summary, width)
	}
	if field.secret {
		value = strings.Repeat("•", len([]rune(value)))
	}
	if value == "" {
		value = "（未设置）"
		if field.key == "HostName" {
			value = "（留空使用别名）"
		}
		if field.key == "Password" && !e.passwordChanged && e.block >= 0 {
			credentials := e.document.hosts[e.block].Options.Credentials
			if credentials.Password != nil || credentials.EncPassword != nil {
				value = "（已设置，输入替换）"
			}
		}
		return renderEditorText("", value, e.caret, index == e.focus, width)
	}
	return renderEditorText(value, "", e.caret, index == e.focus, width)
}

func renderEditorText(value, placeholder string, caret int, focused bool, width int) string {
	if width <= 0 {
		return ""
	}
	if value == "" {
		if focused {
			return "▏" + fitPromptText(placeholder, width-1)
		}
		return promptColor(promptMuted, fitPromptText(placeholder, width))
	}
	if !focused {
		return fitPromptText(strings.ReplaceAll(value, "\n", " ⏎ "), width)
	}
	chars := []rune(value)
	before := strings.ReplaceAll(string(chars[:caret]), "\n", " ⏎ ")
	after := strings.ReplaceAll(string(chars[caret:]), "\n", " ⏎ ")
	// Reserve a cell for the caret, including at the end of a long CJK path.
	if ansi.StringWidth(before) >= width {
		before = ansi.TruncateLeft(before, ansi.StringWidth(before)-max(0, (width-2)/2), "…")
	}
	before = ansi.Truncate(before, max(0, width-1), "")
	return fitPromptText(ansi.Truncate(before+"▏"+after, width, ""), width)
}

const (
	editorRowsTop    = 3
	editorFooterRows = 5 // bottom border, feedback, shortcuts
)

func editorSidebar(width int) int {
	if width < 72 {
		return 0
	}
	return min(30, width*23/100)
}

func (p *sshPrompt) editorFramed() bool {
	return p.width >= 24 && p.height > editorRowsTop+editorFooterRows
}

func (e *hostConfigEditor) changed(i int) bool {
	if hostEditorFields[i].key == "Answers" {
		return e.answersChanged()
	}
	return e.values[i] != e.initial[i] || e.emptyOverrides[i] || hostEditorFields[i].key == "Password" && e.passwordChanged
}

func editorRow(left, right string, side int) string {
	if side == 0 {
		return right
	}
	return fitPromptText(left, side) + promptColor(promptRule, " │ ") + right
}

// Keep the group and field windows in sync with the existing flat keyboard
// navigation. A small terminal only needs space for the current group.
func (e *hostConfigEditor) formRows(width, height, side int) []string {
	var groups []string
	active := hostEditorFields[e.focus].group
	first, last, groupIndex, labelWidth := 0, 0, 0, 0
	for i, field := range hostEditorFields {
		if i == 0 || field.group != hostEditorFields[i-1].group {
			if field.group == active {
				first, groupIndex = i, len(groups)
			}
			groups = append(groups, field.group)
		}
		if field.group == active {
			last = i
		}
		labelWidth = max(labelWidth, ansi.StringWidth(field.label))
	}

	formWidth := width
	if side > 0 {
		formWidth -= side + promptPanelGap
	}
	labelWidth = min(labelWidth, formWidth-8)
	valueWidth := formWidth - labelWidth - 5
	heading := "配置项"
	if side == 0 {
		heading = active
	}
	title := "   " + fitPromptText(heading, labelWidth) + "  当前值"
	lines := []string{editorRow(promptColor(promptMuted, "   分组"), promptColor(promptMuted, title), side)}
	start := max(first, min(e.focus-height/2, last-height+1))
	groupStart := max(0, min(groupIndex-height/2, len(groups)-height))
	for row := 0; row < height; row++ {
		left, right := "", ""
		if i := groupStart + row; side > 0 && i < len(groups) {
			if i == groupIndex {
				left = promptColor(promptAccent, " › "+groups[i])
			} else {
				left = promptColor(promptMuted, "   "+groups[i])
			}
		}
		if i := start + row; i <= last {
			marker := " "
			if e.changed(i) {
				marker = "*"
			}
			if i == e.focus {
				marker += "› "
			} else {
				marker += "  "
			}
			right = marker + fitPromptText(hostEditorFields[i].label, labelWidth) + "  " + e.displayValue(i, valueWidth)
			if i == e.focus {
				right = promptColor(promptActive, ansi.Strip(right))
			}
		}
		lines = append(lines, editorRow(left, right, side))
	}
	return lines
}

func (e *hostConfigEditor) editorHint() string {
	field := hostEditorFields[e.focus]
	hint := field.hint
	if len(field.choices) > 0 {
		hint = "空格切换 · " + hint
	}
	return field.key + "  " + hint
}

// Reserve the line above the shortcuts for the current SSH directive.
func (e *hostConfigEditor) editorFeedback(width int) []string {
	lines := make([]string, editorFooterRows-2)
	hints := strings.Split(ansi.Hardwrap(e.editorHint(), width, true), "\n")
	n := min(len(hints), 2)
	start := len(lines) - n
	for i, hint := range hints[:n] {
		lines[start+i] = promptColor(promptMuted, hint)
	}
	if e.err != "" {
		errors := strings.Split(ansi.Hardwrap(e.err, width, true), "\n")
		for i, msg := range errors[:min(start, len(errors))] {
			lines[i] = promptColor("1;31", msg)
		}
	} else if e.changed(e.focus) && !hostEditorFields[e.focus].secret && e.initial[e.focus] != "" {
		lines[start-1] = promptColor(promptMuted, "原值  "+strings.ReplaceAll(e.initial[e.focus], "\n", " ⏎ "))
	}
	return lines
}

func (e *hostConfigEditor) editorActions(width int) string {
	field := hostEditorFields[e.focus]
	keys := []string{promptShortcut("Ctrl+S", "保存"), promptShortcut("Esc", "取消")}
	switch {
	case field.forward != 0 || field.key == "Answers":
		keys = append(keys, promptShortcut("Enter", "管理规则"))
	case field.multi:
		keys = append(keys, promptShortcut("Ctrl+N", "换行"))
	case len(field.choices) > 0:
		keys = append(keys, promptShortcut("空格", "切换"))
	}
	keys = append(keys, promptShortcut("Tab/↑↓", "切换"), promptShortcut("PgUp/PgDn", "分组"), promptShortcut("F5", "转发"), promptShortcut("Ctrl+U", "清空"))
	return fitPromptActions(width, keys...)
}

func (p *sshPrompt) editorView() tea.View {
	e := p.editor
	width, height := max(1, p.width), max(1, p.height)
	field := hostEditorFields[e.focus]
	title := "新增主机"
	if e.block >= 0 {
		title = "编辑  " + e.alias
	}
	for i := range hostEditorFields {
		if e.changed(i) {
			title += "  " + promptColor(promptAccent, "[+]")
			break
		}
	}
	var lines []string
	switch {
	case !p.editorFramed() && e.answerEditor != nil:
		lines = e.answerEditor.compactRows(width, height, e.captureAction())
	case !p.editorFramed() && e.forward != nil:
		lines = e.forward.compactRows(field, width, height)
	case !p.editorFramed():
		hint := e.editorHint()
		label := "› " + field.label + "："
		if e.err != "" {
			hint = e.err
		}
		row := label + e.displayValue(e.focus, max(1, width-ansi.StringWidth(label)))
		if height >= 4 {
			lines = append(lines, promptHeader(promptColor(promptAccent, title), "", width))
		}
		lines = append(lines, row, promptColor(promptMuted, hint), "Ctrl+S保存 Esc取消 F5转发")
	default:
		title = promptColor(promptAccent, " tssh") + "  " + title
		side := editorSidebar(width)
		rows := height - editorRowsTop - editorFooterRows
		var form, footer []string
		if a := e.answerEditor; a != nil {
			title += "  /  认证"
			form = a.formRows(width-2, rows, side)
			footer = a.footer(width, e.captureAction())
		} else if f := e.forward; f != nil {
			title += "  /  " + field.group + "规则"
			form = f.formRows(field, width-2, rows, side)
			footer = f.footer(width)
		} else {
			form = e.formRows(width-2, rows, side)
			position := fmt.Sprintf("%d/%d", e.focus+1, len(hostEditorFields))
			footer = append(e.editorFeedback(width), promptLineWithStatus(e.editorActions(width), position, width))
		}
		lines = append(lines, promptHeader(title, p.displayPath(e.document.path), width))
		lines = append(lines, promptFrame(form, width, side)...)
		lines = append(lines, footer...)
	}
	lines = lines[:min(len(lines), height)]
	for i := range lines {
		lines[i] = promptSurfaceLine(lines[i], width, i == height-1)
	}
	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	view.MouseMode = promptMouseMode()
	return view
}
