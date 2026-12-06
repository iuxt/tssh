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
	"net"
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type forwardEditorKind int

const (
	localForwardEditor forwardEditorKind = iota + 1
	remoteForwardEditor
	dynamicForwardEditor
)

const (
	forwardBindHost = iota
	forwardBindPort
	forwardTargetHost
	forwardTargetPort
)

var forwardEditorInputs = [...]struct{ label, placeholder string }{
	{"地址", "默认地址"},
	{"端口", "必填"},
	{"地址", "localhost"},
	{"端口", "必填"},
}

type forwardEditorRule struct {
	original        string
	initial, values [4]string
	raw             bool
	text            string
}

func newForwardEditorRule(kind forwardEditorKind, text string) forwardEditorRule {
	if text == "" {
		return forwardEditorRule{}
	}
	rule := forwardEditorRule{original: text, raw: true, text: text}
	// A token can expand to a different endpoint shape at connection time.
	if strings.ContainsRune(text, '%') {
		return rule
	}
	var bindAddr *string
	var bindPort int
	if kind == dynamicForwardEditor {
		bind, err := parseBindCfg(text)
		if err != nil || bind.port < 0 {
			return rule
		}
		bindAddr, bindPort = bind.addr, bind.port
	} else {
		forward, err := parseForwardEndpoints(text, text)
		if err != nil || forward.bindPort < 0 || forward.destPort <= 0 || forward.destHost == "" || forward.destHost == "*" {
			return rule
		}
		bindAddr, bindPort = forward.bindAddr, forward.bindPort
		rule.values[forwardTargetHost] = forward.destHost
		rule.values[forwardTargetPort] = strconv.Itoa(forward.destPort)
	}
	if bindAddr != nil {
		rule.values[forwardBindHost] = *bindAddr
		if *bindAddr == "" {
			rule.values[forwardBindHost] = "*"
		}
	}
	rule.values[forwardBindPort] = strconv.Itoa(bindPort)
	for _, field := range []int{forwardBindHost, forwardTargetHost} {
		if _, valid := forwardEditorHost(rule.values[field]); !valid {
			return rule
		}
	}
	rule.initial, rule.raw = rule.values, false
	return rule
}

func forwardEditorLines(value string) []string {
	var lines []string
	for line := range strings.SplitSeq(value, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func forwardEditorPort(value string, allowZero bool) bool {
	port, err := strconv.ParseUint(value, 10, 16)
	return err == nil && isPortValid(value) && (allowZero || port != 0)
}

func forwardEditorHost(value string) (string, bool) {
	host := value
	if strings.ContainsAny(value, ":[]") {
		host = strings.TrimSuffix(strings.TrimPrefix(value, "["), "]")
		return host, net.ParseIP(host) != nil && ipv6AndPortRegexp.MatchString(net.JoinHostPort(host, "0")) &&
			(value == host || value == "["+host+"]")
	}
	return host, !strings.ContainsAny(host, "#=\"'\\/%") &&
		strings.IndexFunc(host, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

func (r *forwardEditorRule) configValue(kind forwardEditorKind) (string, int, string) {
	if r.raw {
		return strings.TrimSpace(r.text), 0, ""
	}
	if r.values == r.initial {
		return r.original, 0, ""
	}
	bindHost, valid := forwardEditorHost(strings.TrimSpace(r.values[forwardBindHost]))
	if !valid {
		return "", forwardBindHost, "监听地址请填写主机名或 IP 地址"
	}
	bindPort := strings.TrimSpace(r.values[forwardBindPort])
	if !forwardEditorPort(bindPort, true) {
		return "", forwardBindPort, "监听端口必须为 0–65535，0 表示自动分配"
	}
	listen := bindPort
	if bindHost != "" {
		listen = net.JoinHostPort(bindHost, bindPort)
	}
	if kind == dynamicForwardEditor {
		return listen, 0, ""
	}
	targetHost, valid := forwardEditorHost(strings.TrimSpace(r.values[forwardTargetHost]))
	if !valid || targetHost == "*" {
		return "", forwardTargetHost, "目标地址请填写主机名或 IP 地址"
	}
	if targetHost == "" {
		targetHost = "localhost"
	}
	targetPort := strings.TrimSpace(r.values[forwardTargetPort])
	if !forwardEditorPort(targetPort, false) {
		return "", forwardTargetPort, "目标端口必须为 1–65535"
	}
	return listen + " " + net.JoinHostPort(targetHost, targetPort), 0, ""
}

func forwardEditorAddress(host, port, defaultHost string) string {
	host, port = strings.TrimSpace(host), strings.TrimSpace(port)
	if host == "" {
		host = defaultHost
	}
	if port == "" {
		port = "…"
	} else if port == "0" && defaultHost == "默认" {
		port = "自动"
	}
	return net.JoinHostPort(strings.Trim(host, "[]"), port)
}

func (r *forwardEditorRule) preview(kind forwardEditorKind) string {
	if r.raw {
		return "SSH 原文  " + r.text
	}
	listen := forwardEditorAddress(r.values[forwardBindHost], r.values[forwardBindPort], "默认")
	if kind == dynamicForwardEditor {
		return listen + "  →  SOCKS 请求指定的目标"
	}
	return listen + "  →  " + forwardEditorAddress(r.values[forwardTargetHost], r.values[forwardTargetPort], "localhost")
}

type forwardRulesEditor struct {
	kind                   forwardEditorKind
	rules                  []forwardEditorRule
	selected, focus, caret int
	err                    string
}

func (e *hostConfigEditor) openForwardEditor() {
	f := &forwardRulesEditor{kind: hostEditorFields[e.focus].forward}
	for _, line := range forwardEditorLines(e.values[e.focus]) {
		f.rules = append(f.rules, newForwardEditorRule(f.kind, line))
	}
	if len(f.rules) == 0 {
		f.addRule()
	} else {
		f.selectRule(0, 0)
	}
	e.forward = f
}

func (f *forwardRulesEditor) fieldCount() int {
	if f.rules[f.selected].raw {
		return 1
	}
	if f.kind == dynamicForwardEditor {
		return 2
	}
	return 4
}

func (f *forwardRulesEditor) input() *string {
	rule := &f.rules[f.selected]
	if rule.raw {
		return &rule.text
	}
	return &rule.values[f.focus]
}

func (r *forwardEditorRule) blank() bool {
	if r.raw {
		return strings.TrimSpace(r.text) == ""
	}
	return r.original == "" && r.values == [4]string{}
}

func (f *forwardRulesEditor) selectRule(index, field int) {
	f.selected, f.focus = index, field
	if f.rules[index].raw {
		f.focus = 0
	}
	f.caret = len([]rune(*f.input()))
}

func (f *forwardRulesEditor) addRule() {
	if len(f.rules) == 0 || !f.rules[len(f.rules)-1].blank() {
		f.rules = append(f.rules, forwardEditorRule{})
	}
	f.rules[len(f.rules)-1] = forwardEditorRule{}
	f.selectRule(len(f.rules)-1, forwardBindPort)
}

func (f *forwardRulesEditor) deleteRule() {
	f.rules = slices.Delete(f.rules, f.selected, f.selected+1)
	if len(f.rules) == 0 {
		f.addRule()
		return
	}
	f.selectRule(min(f.selected, len(f.rules)-1), 0)
}

func (f *forwardRulesEditor) pasteRules(text string) {
	var pasted []forwardEditorRule
	for _, line := range forwardEditorLines(cleanEditorText(text, true)) {
		pasted = append(pasted, newForwardEditorRule(f.kind, line))
	}
	if len(pasted) == 0 {
		return
	}
	index := f.selected + 1
	if f.rules[f.selected].blank() {
		index--
		f.rules = slices.Delete(f.rules, index, index+1)
	}
	f.rules = slices.Insert(f.rules, index, pasted...)
	f.selectRule(index, 0)
}

func (f *forwardRulesEditor) toggleRaw() {
	rule := &f.rules[f.selected]
	if rule.raw {
		structured := newForwardEditorRule(f.kind, strings.TrimSpace(rule.text))
		if structured.raw {
			f.err = "此规则使用 SSH 原文编辑"
			return
		}
		*rule = structured
		f.selectRule(f.selected, 0)
		return
	}
	value, field, message := rule.configValue(f.kind)
	if message != "" {
		f.err = message
		f.selectRule(f.selected, field)
		return
	}
	*rule = forwardEditorRule{raw: true, text: value}
	f.selectRule(f.selected, 0)
}

func (e *hostConfigEditor) applyForwardRules() {
	f := e.forward
	var lines []string
	for i, rule := range f.rules {
		value, field, message := rule.configValue(f.kind)
		if message != "" {
			f.err = message
			f.selectRule(i, field)
			return
		}
		if value != "" {
			lines = append(lines, value)
		}
	}
	e.values[e.focus] = strings.Join(lines, "\n")
	e.caret = len([]rune(e.values[e.focus]))
	e.forward = nil
}

func (p *sshPrompt) updateForwardEditor(msg tea.Msg) (tea.Model, tea.Cmd) {
	e, f := p.editor, p.editor.forward
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = max(1, msg.Width), max(1, msg.Height)
	case tea.MouseWheelMsg:
		if msg.Mod != 0 || !p.mouseInView(msg.X, msg.Y) || promptMouseMode() == tea.MouseModeNone {
			break
		}
		switch msg.Button {
		case tea.MouseWheelUp:
			f.selectRule(max(0, f.selected-1), 0)
		case tea.MouseWheelDown:
			f.selectRule(min(len(f.rules)-1, f.selected+1), 0)
		}
	case tea.PasteMsg:
		f.err = ""
		if f.rules[f.selected].raw && strings.ContainsRune(msg.Content, '\n') {
			f.pasteRules(msg.Content)
		} else {
			insertEditorText(f.input(), &f.caret, msg.Content, false)
		}
	case tea.KeyPressMsg:
		f.err = ""
		key := msg.String()
		switch key {
		case "ctrl+c", "ctrl+q":
			p.quit = true
			return p, tea.Quit
		case "esc":
			e.forward = nil
		case "ctrl+s":
			e.applyForwardRules()
		case "ctrl+n":
			f.addRule()
		case "ctrl+d":
			f.deleteRule()
		case "ctrl+r":
			f.toggleRaw()
		case "pgup":
			f.selectRule(max(0, f.selected-1), 0)
		case "pgdown":
			f.selectRule(min(len(f.rules)-1, f.selected+1), 0)
		case "tab", "enter", "down":
			f.selectRule(f.selected, (f.focus+1)%f.fieldCount())
		case "shift+tab", "up":
			f.selectRule(f.selected, (f.focus+f.fieldCount()-1)%f.fieldCount())
		case "left", "right", "home", "end", "backspace", "delete", "ctrl+u":
			editEditorText(f.input(), &f.caret, key)
		default:
			if msg.Text != "" {
				insertEditorText(f.input(), &f.caret, msg.Text, false)
			}
		}
	}
	return p, nil
}

func (f *forwardRulesEditor) sides() (string, string) {
	if f.kind == remoteForwardEditor {
		return "SSH 服务器", "本机侧"
	}
	return "本机", "SSH 服务器侧"
}

func (f *forwardRulesEditor) fieldRow(index, width int) string {
	focused := f.focus == index
	marker := "  "
	if focused {
		marker = "› "
	}
	input := forwardEditorInputs[index]
	value := f.rules[f.selected].values[index]
	if f.rules[f.selected].raw {
		value = f.rules[f.selected].text
		input.label, input.placeholder = "SSH 原文", "输入一条 SSH 转发规则"
	}
	line := marker + input.label + "  "
	if width <= ansi.StringWidth(line) {
		line = ansi.Truncate(marker, max(0, width-1), "")
	}
	line += renderEditorText(value, input.placeholder, f.caret, focused, width-ansi.StringWidth(line))
	if focused {
		return promptColor(promptActive, ansi.Strip(line))
	}
	return line
}

func (f *forwardRulesEditor) form(width int) []string {
	if f.rules[f.selected].raw {
		return []string{f.fieldRow(0, width)}
	}
	listener, target := f.sides()
	listenWidth, targetWidth := width, width
	if width >= 66 && f.kind != dynamicForwardEditor {
		listenWidth = (width - 7) / 2
		targetWidth = width - listenWidth - 7
	}
	listen := []string{
		promptColor(promptAccent, listener+" · 监听端"),
		f.fieldRow(forwardBindHost, listenWidth),
		f.fieldRow(forwardBindPort, listenWidth),
	}
	if f.kind == dynamicForwardEditor {
		return listen
	}
	dest := []string{
		promptColor(promptAccent, target+" · 目标端"),
		f.fieldRow(forwardTargetHost, targetWidth),
		f.fieldRow(forwardTargetPort, targetWidth),
	}
	if listenWidth == width {
		return append(listen, dest...)
	}
	listen[0] = fitPromptText(listen[0], listenWidth) + "   →   " + dest[0]
	for i := 1; i < len(listen); i++ {
		listen[i] = fitPromptText(listen[i], listenWidth) + "       " + dest[i]
	}
	return listen
}

func (p *sshPrompt) forwardEditorView() tea.View {
	e, f := p.editor, p.editor.forward
	width, height := max(1, p.width), max(1, p.height)
	panel := min(92, width)
	margin := (width - panel) / 2
	field := hostEditorFields[e.focus]
	rule := &f.rules[f.selected]
	counter := fmt.Sprintf("%d / %d", f.selected+1, len(f.rules))
	if len(f.rules) == 1 && rule.blank() {
		counter = "新规则"
	}
	title := promptColor(promptAccent, field.label)
	if panel >= 26 {
		title = fitPromptText(title, panel-ansi.StringWidth(counter)-2) + "  " + promptColor(promptMuted, counter)
	}
	form := f.form(panel)
	status := promptColor(promptMuted, "监听地址留空时采用连接默认设置")
	if rule.raw {
		status = promptColor(promptMuted, "可粘贴多条 SSH 转发规则，每行一条")
	}
	if f.err != "" {
		status = promptColor("1;31", f.err)
	}
	actions := promptShortcut("Ctrl+S", "应用") + "  " + promptShortcut("Esc", "放弃")
	edit := "Ctrl+R 规则原文"
	if rule.raw {
		edit = "Ctrl+R 返回表单"
	} else {
		actions += "  " + promptShortcut("Tab", "切换输入")
	}
	keys := []string{actions, "Ctrl+N 添加  Ctrl+D 删除", "PgUp/PgDn 换规则  " + edit}
	preview := promptColor(promptMuted, "预览  ") + rule.preview(f.kind)
	var lines []string
	switch {
	case height <= 4:
		lines = append([]string{f.fieldRow(f.focus, panel), status}, keys...)
	case height < len(form)+6:
		side := "监听"
		if f.focus >= forwardTargetHost {
			side = "目标"
		}
		prefix := ""
		if !rule.raw && panel >= 12 {
			prefix = promptColor(promptAccent, side) + "  "
		}
		activeRow := prefix + f.fieldRow(f.focus, panel-ansi.StringWidth(prefix))
		lines = append([]string{title, activeRow, preview, status}, keys...)
	default:
		lines = []string{title}
		if available := height - len(form) - 10; available >= 1 {
			lines = append(lines, promptColor(promptMuted, field.hint), "",
				promptColor(promptAccent, "转发规则"))
			count := min(5, min(len(f.rules), available))
			start := max(0, min(f.selected-count/2, len(f.rules)-count))
			for i := start; i < start+count; i++ {
				marker := "  "
				if i == f.selected {
					marker = "› "
				}
				summary := f.rules[i].preview(f.kind)
				if f.rules[i].blank() {
					summary = "新规则"
				}
				lines = append(lines, fmt.Sprintf("%s%d  %s", marker, i+1, summary))
			}
			lines = append(lines, "")
		}
		lines = append(lines, form...)
		lines = append(lines, preview, status)
		lines = append(lines, keys...)
	}
	for i, line := range lines {
		lines[i] = fitPromptText(line, panel)
	}
	return renderHostEditorView(lines, width, height, margin)
}
