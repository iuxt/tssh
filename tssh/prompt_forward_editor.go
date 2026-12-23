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

// Vertical navigation follows each endpoint. Tab visits both ports first.
const (
	forwardBindPort = iota
	forwardBindHost
	forwardTargetPort
	forwardTargetHost
)

var forwardEditorInputs = [...]struct{ label, placeholder string }{
	forwardBindPort:   {"监听端口", "必填，如 2222"},
	forwardBindHost:   {"监听地址", "使用连接默认值"},
	forwardTargetPort: {"目标端口", "必填，如 8888"},
	forwardTargetHost: {"目标地址", "localhost"},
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

func forwardEditorAddress(host, port string, listen bool) string {
	host, port = strings.TrimSpace(host), strings.TrimSpace(port)
	if port == "" {
		port = "待填"
	} else if listen && port == "0" {
		port = "自动分配"
	}
	if host == "" {
		if listen {
			return "端口 " + port
		}
		host = "localhost"
	}
	return net.JoinHostPort(strings.Trim(host, "[]"), port)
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
		f.err = ""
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
		case "tab", "enter", "shift+tab":
			order := []int{forwardBindPort, forwardTargetPort, forwardBindHost, forwardTargetHost}
			if f.fieldCount() < 4 {
				order = []int{forwardBindPort, forwardBindHost}[:f.fieldCount()]
			}
			step := 1
			if key == "shift+tab" {
				step = -1
			}
			f.selectRule(f.selected, order[(slices.Index(order, f.focus)+step+len(order))%len(order)])
		case "down":
			f.selectRule(f.selected, (f.focus+1)%f.fieldCount())
		case "up":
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

func (f *forwardRulesEditor) endpoint(title string, port, width int) []string {
	border := func(s string) string { return promptColor(promptMuted, s) }
	heading := " " + title + " "
	side := border("│")
	return []string{
		border("╭─") + promptColor(promptAccent, heading) + border(strings.Repeat("─", width-3-ansi.StringWidth(heading))+"╮"),
		side + f.fieldRow(port, width-3) + " " + side,
		side + f.fieldRow(port+1, width-3) + " " + side,
		border("╰" + strings.Repeat("─", width-2) + "╯"),
	}
}

const (
	forwardMinPanel = 32
	forwardArrow    = "  →  "
	forwardColumns  = 2*forwardMinPanel + 5 // five cells for the arrow
)

func (f *forwardRulesEditor) form(width int) []string {
	if f.rules[f.selected].raw {
		return []string{f.fieldRow(0, width)}
	}
	listener, target := f.sides()
	left, right := "入口 · "+listener+"监听", "目标 · "+target+"访问"
	if f.kind == dynamicForwardEditor {
		return f.endpoint("本机 SOCKS 代理", forwardBindPort, width)
	}
	if width < forwardColumns {
		return append(f.endpoint(left, forwardBindPort, width), f.endpoint(right, forwardTargetPort, width)...)
	}
	w := (width - 5) / 2
	listen, dest := f.endpoint(left, forwardBindPort, w), f.endpoint(right, forwardTargetPort, width-w-5)
	for i := range listen {
		gap := "     "
		if i == 1 {
			gap = promptColor(promptAccent, forwardArrow)
		}
		listen[i] += gap + dest[i]
	}
	return listen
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

// Show the edited values in place, keeping both ends visible even for long hosts.
func (f *forwardRulesEditor) summary(index, panel, prefix int) string {
	rule := &f.rules[index]
	if rule.raw {
		return "SSH 原文  " + rule.text
	}
	if rule.blank() {
		if f.kind == dynamicForwardEditor {
			return "新规则 · 请填写代理端口"
		}
		return "新规则 · 请填写监听端口和目标端口"
	}
	width := max(0, panel-prefix)
	listener, target := f.sides()
	from := forwardEditorAddress(rule.values[forwardBindHost], rule.values[forwardBindPort], true)
	to := forwardEditorAddress(rule.values[forwardTargetHost], rule.values[forwardTargetPort], false)
	if width >= 55 {
		from = listener + " " + from
		to = target + "访问 " + to
	}
	if f.kind == dynamicForwardEditor {
		to = "SSH 服务器访问 SOCKS 请求指定的目标"
	}
	space := max(0, width-ansi.StringWidth(forwardArrow))
	arrowAt := (panel-5)/2 - prefix
	// On stacked layouts there is no column divider to align with.
	if panel < forwardColumns {
		arrowAt = min(ansi.StringWidth(from), max(space/2, space-ansi.StringWidth(to)))
	}
	left := min(space, max(0, arrowAt))
	return fitPromptText(truncatePromptMiddle(from, left), left) + promptColor(promptAccent, forwardArrow) + truncatePromptMiddle(to, space-left)
}

func (f *forwardRulesEditor) ruleRows(width, count int) []string {
	count = min(count, len(f.rules))
	start := max(0, min(f.selected-count/2, len(f.rules)-count))
	var rows []string
	for i := start; i < start+count; i++ {
		label := fmt.Sprintf("  %d  ", i+1)
		if i == f.selected {
			label = promptColor(promptAccent, fmt.Sprintf("● %d  ", i+1))
		}
		prefix := ansi.StringWidth(label)
		rows = append(rows, label+f.summary(i, width, prefix))
	}
	return rows
}

func forwardShortcuts(raw bool, width int) []string {
	mode := "SSH 原文"
	if raw {
		mode = "返回表单"
	}
	actions := []string{promptShortcut("Ctrl+S", "应用到表单"), promptShortcut("Esc", "取消")}
	if !raw {
		actions = append(actions, promptShortcut("Tab", "下一项"), promptShortcut("↑↓", "上下移动"))
	}
	manage := []string{promptShortcut("Ctrl+N", "新增"), promptShortcut("Ctrl+D", "删除"),
		promptShortcut("PgUp/PgDn", "切换规则"), promptShortcut("Ctrl+R", mode)}
	var keys []string
	for _, group := range [][]string{actions, manage} {
		line := ""
		for _, key := range group {
			if line != "" && ansi.StringWidth(line+"   "+key) > width {
				keys = append(keys, line)
				line = ""
			}
			if line != "" {
				line += "   "
			}
			line += key
		}
		keys = append(keys, line)
	}
	return keys
}

func (p *sshPrompt) forwardEditorView() tea.View {
	e, f := p.editor, p.editor.forward
	width, height := max(1, p.width), max(1, p.height)
	panel := min(84, width)
	rule := &f.rules[f.selected]
	counter := fmt.Sprintf("规则 %d / %d", f.selected+1, len(f.rules))
	if rule.blank() {
		counter += " · 新建"
	}
	title := promptColor(promptAccent, hostEditorFields[e.focus].label) + "    " + counter
	status := f.hint()
	keys := forwardShortcuts(rule.raw, panel)

	var form []string
	if panel >= forwardMinPanel {
		form = f.form(panel)
	}
	var lines []string
	if len(form) == 0 || height < len(form)+4 {
		// Always keep the active input and validation message on screen.
		if height >= 3 {
			lines = append(lines, title)
		}
		lines = append(lines, f.fieldRow(f.focus, panel))
	} else {
		lines = append([]string{title}, form...)
	}
	if panel >= forwardMinPanel && height-len(lines)-len(keys) >= 2 {
		lines = append(lines, strings.Split(ansi.Hardwrap(status, panel, true), "\n")...)
	} else {
		lines = append(lines, status)
	}
	space := height - len(lines) - len(keys)
	if space >= 5 {
		lines = slices.Insert(lines, 1, "")
		space--
	}
	if space >= 4 {
		lines = append(lines, "", promptColor(promptAccent, "转发路径"))
		space -= 2
	}
	if space >= 1 {
		rows := f.ruleRows(panel, min(5, max(1, space-1)))
		lines = append(lines, rows...)
		if space > len(rows) {
			lines = append(lines, "")
		}
	}
	lines = append(lines, keys...)
	margin := (width - panel) / 2
	for i, line := range lines {
		if i == 0 && height >= 3 {
			lines[i] = promptHeader(line, "", width-margin)
		} else {
			lines[i] = fitPromptText(line, panel)
		}
	}
	return renderHostEditorView(lines, width, height, margin)
}
