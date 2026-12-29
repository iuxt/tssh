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
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (f *forwardRulesEditor) sides() (string, string) {
	if f.kind == remoteForwardEditor {
		return "SSH 服务器", "本机"
	}
	return "本机", "SSH 服务器"
}

func (f *forwardRulesEditor) fieldRow(index, width int) string {
	rule := &f.rules[f.selected]
	input, value := forwardEditorInputs[index], rule.values[index]
	if f.kind == dynamicForwardEditor && index == forwardBindPort {
		input.placeholder = "必填，如 1080"
	}
	if rule.raw {
		value = rule.text
		input.label, input.placeholder = "SSH 原文", "输入规则值，每行一条"
	}
	focused := f.focus == index
	marker := "  "
	if focused {
		marker = promptColor(promptAccent, "› ")
		input.label = promptColor(promptAccent, input.label)
	}
	label := marker + input.label + "  "
	if ansi.StringWidth(label) >= width {
		label = ""
	}
	text := renderEditorText(value, input.placeholder, f.caret, focused, width-ansi.StringWidth(label))
	if focused {
		text = promptColor(promptActive, text)
	}
	return label + text
}

func (f *forwardRulesEditor) hint() string {
	if f.err != "" {
		return promptColor("1;31", f.err)
	}
	if f.rules[f.selected].raw {
		return "只填 SSH 配置项的值，可粘贴多条规则，每行一条。"
	}
	_, target := f.sides()
	switch f.focus {
	case forwardBindPort:
		if f.kind == dynamicForwardEditor {
			return "将应用的 SOCKS 代理指向本机此端口，例如 1080。"
		}
		if f.rules[f.selected].blank() {
			if f.kind == remoteForwardEditor {
				return "例如，访问 SSH 服务器的 2222 端口，就能连接本机的 localhost:8888。"
			}
			return "例如，访问本机的 2222 端口，就能连接 SSH 服务器的 localhost:8888。"
		}
		return "填 0 自动分配监听端口。按 Tab 填目标端口。"
	case forwardBindHost:
		return "留空沿用连接设置。127.0.0.1 仅监听回环地址，* 请求监听所有地址。"
	case forwardTargetPort:
		if strings.TrimSpace(f.rules[f.selected].values[forwardTargetHost]) == "" {
			return "目标地址留空时，localhost 指" + target + "自身。"
		}
		return "填写目标服务实际监听的端口。"
	default:
		return "留空使用 localhost，指" + target + "自身。也可填写它能访问的主机名或 IP。"
	}
}

func (f *forwardRulesEditor) ruleLabel(index int) string {
	rule := &f.rules[index]
	port := strings.TrimSpace(rule.values[forwardBindPort])
	switch {
	case rule.raw:
		return "SSH 原文"
	case rule.blank():
		return "新建"
	case port == "":
		return "待填"
	case port == "0":
		return "自动分配"
	default:
		return port
	}
}

func (f *forwardRulesEditor) counter() string {
	return fmt.Sprintf("规则 %d / %d", f.selected+1, len(f.rules))
}

func editorSection(title string, width int) string {
	line := strings.Repeat("─", max(0, width-ansi.StringWidth(title)-2))
	return promptColor(promptAccent, title) + "  " + promptColor(promptRule, line)
}

// Keep both endpoints and their ports visible when a route needs two lines.
func (f *forwardRulesEditor) route(width int) []string {
	r := &f.rules[f.selected]
	listener, target := f.sides()
	from := listener + " " + forwardEditorAddress(r.values[forwardBindHost], r.values[forwardBindPort], true)
	to := target + " " + forwardEditorAddress(r.values[forwardTargetHost], r.values[forwardTargetPort], false)
	if f.kind == dynamicForwardEditor {
		to = "SSH 服务器访问应用指定的目标"
	}
	arrow := promptColor(promptAccent, "→ ")
	if ansi.StringWidth(from)+ansi.StringWidth(to)+5 <= width {
		return []string{"  " + from + " " + arrow + to}
	}
	return []string{"  " + truncatePromptMiddle(from, width-2), arrow + truncatePromptMiddle(to, width-2)}
}

func (f *forwardRulesEditor) detailRows(width, height int) []string {
	rows := make([]string, height)
	r := &f.rules[f.selected]
	// Short terminals show a sliding window of fields, always including the caret.
	if height < 6 || r.raw {
		count := min(height, f.fieldCount())
		start := max(0, min(f.focus-count/2, f.fieldCount()-count))
		top := 0
		if height > count {
			top = 1
		}
		for i := range count {
			rows[top+i] = f.fieldRow(start+i, width)
		}
		return rows
	}

	listener, _ := f.sides()
	listen := []string{editorSection(listener+"监听", width), f.fieldRow(forwardBindPort, width), f.fieldRow(forwardBindHost, width)}
	var dest []string
	if f.kind == dynamicForwardEditor {
		proxy := forwardEditorAddress(r.values[forwardBindHost], r.values[forwardBindPort], true)
		dest = []string{editorSection("应用代理设置", width), "  SOCKS  " + truncatePromptMiddle(proxy, width-9),
			promptColor(promptMuted, "  目标由应用指定。")}
	} else {
		title := "由 SSH 服务器访问"
		if f.kind == remoteForwardEditor {
			title = "由本机访问"
		}
		dest = []string{editorSection(title, width), f.fieldRow(forwardTargetPort, width), f.fieldRow(forwardTargetHost, width)}
	}

	// Reserve two lines for the route so wrapping it never moves an input.
	const routeRows = 3 // heading and up to two endpoints
	free := height - len(listen) - len(dest)
	if free >= routeRows {
		free -= routeRows
		at := height - routeRows
		rows[at] = editorSection("转发路径", width)
		copy(rows[at+1:], f.route(width))
	}
	if free >= 5 {
		listen = slices.Insert(listen, 2, "")
		dest = slices.Insert(dest, 2, "")
	}
	top, gap := 0, 0
	if free >= 1 {
		gap = 1
	}
	if free >= 2 {
		top = 1
	}
	if free >= 6 {
		gap++
	}
	if free >= 9 {
		listen = slices.Insert(listen, 1, "")
		dest = slices.Insert(dest, 1, "")
	}
	copy(rows[top:], listen)
	copy(rows[top+len(listen)+gap:], dest)
	return rows
}

func (f *forwardRulesEditor) formRows(field hostEditorField, width, height, side int) []string {
	pad := "  "
	status := field.key
	left := ""
	if side > 0 {
		width -= side + promptPanelGap
		left = promptColor(promptMuted, "   规则 监听端口")
	} else {
		status = f.counter()
		if width < 32 {
			pad = ""
			status = fmt.Sprintf("%d/%d", f.selected+1, len(f.rules))
		}
	}
	width -= 2 * len(pad)
	title := promptLineWithStatus(promptColor(promptAccent, field.label), status, width)
	rows := []string{editorRow(left, pad+title, side)}
	start := max(0, min(f.selected-height/2, len(f.rules)-height))
	for i, row := range f.detailRows(width, height) {
		left = ""
		if index := start + i; side > 0 && index < len(f.rules) {
			label := fmt.Sprintf("%02d   %s", index+1, f.ruleLabel(index))
			left = "   " + label
			if index == f.selected {
				left = promptColor(promptAccent, " › "+label)
			}
		} else if side == 0 && i == 0 && height >= 12 {
			row = f.ruleStrip(width)
		}
		rows = append(rows, editorRow(left, pad+fitPromptText(row, width), side))
	}
	return rows
}

// Below the host editor's sidebar breakpoint, use a single row above the form.
func (f *forwardRulesEditor) ruleStrip(width int) string {
	count := min(len(f.rules), width/12)
	start := max(0, min(f.selected-count/2, len(f.rules)-count))
	var labels []string
	for i := start; i < start+count; i++ {
		label := truncatePromptMiddle(f.ruleLabel(i), 8)
		if i == f.selected {
			label = promptColor(promptAccent, "› "+label)
		}
		labels = append(labels, label)
	}
	return strings.Join(labels, "    ")
}

func (f *forwardRulesEditor) footer(width int) []string {
	raw := f.rules[f.selected].raw
	mode := "SSH 原文"
	if raw {
		mode = "返回表单"
	}
	apply := "应用到表单"
	if width < 40 {
		apply = "应用"
	}
	actions := []string{promptShortcut("Ctrl+S", apply), promptShortcut("Esc", "取消")}
	if !raw {
		actions = append(actions, promptShortcut("Tab", "下一项"))
	}
	manage := []string{promptShortcut("PgUp/PgDn", "切换规则"), promptShortcut("Ctrl+N", "新增"),
		promptShortcut("Ctrl+D", "删除"), promptShortcut("Ctrl+R", mode)}
	footer := make([]string, editorFooterRows-1)
	n := len(footer) - 1
	all := strings.Join(append(actions, manage...), "  ")
	if ansi.StringWidth(all) <= width {
		footer[n] = all
	} else {
		footer[n] = fitPromptActions(width, actions...)
		n--
		if ansi.StringWidth(strings.Join(manage, "  ")) > width {
			manage = []string{manage[3], manage[1], manage[2]}
		}
		footer[n] = fitPromptActions(width, manage...)
	}
	hint := strings.Split(ansi.Hardwrap(f.hint(), width, true), "\n")
	hint = hint[:min(len(hint), n)]
	for i, line := range hint {
		footer[n-len(hint)+i] = promptColor(promptMuted, line)
	}
	return footer
}

func (f *forwardRulesEditor) compactRows(field hostEditorField, width, height int) []string {
	var rows []string
	if height >= 3 {
		rows = append(rows, promptLineWithStatus(promptColor(promptAccent, field.label), f.counter(), width))
	}
	rows = append(rows, f.fieldRow(f.focus, width), f.hint())
	return append(rows, fitPromptActions(width, promptShortcut("Ctrl+S", "应用"), promptShortcut("Esc", "取消")))
}
