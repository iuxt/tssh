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
	"gopkg.in/yaml.v3"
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
	source          int // 1-based index in the original forwards sequence, zero for new rules
	original        string
	initial, values [4]string
	raw             bool
	text            string
}

func (field hostEditorField) forwardType() string {
	return strings.ToLower(strings.TrimSuffix(field.key, "Forward"))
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
	field := hostEditorFields[e.focus]
	f := &forwardRulesEditor{kind: field.forward}
	sources := e.forwardSources[field.forwardType()]
	for i, line := range forwardEditorLines(e.values[e.focus]) {
		rule := newForwardEditorRule(f.kind, line)
		if i < len(sources) {
			rule.source = sources[i]
		}
		f.rules = append(f.rules, rule)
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

func (f *forwardRulesEditor) deleteDialog(label string) *confirmationDialog {
	r := &f.rules[f.selected]
	listen := forwardEditorAddress(r.values[forwardBindHost], r.values[forwardBindPort], true)
	if r.raw {
		listen = r.text
	}
	return &confirmationDialog{
		title: "删除端口转发规则？", action: "删除",
		details: []string{fmt.Sprintf("第 %d 条 · %s · %s", f.selected+1, label, listen)},
		message: "应用规则并保存主机后，删除才会写入配置文件。",
		onConfirm: func() error {
			f.deleteRule()
			return nil
		},
	}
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
		structured.source = rule.source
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
	*rule = forwardEditorRule{source: rule.source, raw: true, text: value}
	f.selectRule(f.selected, 0)
}

func (e *hostConfigEditor) applyForwardRules() {
	f := e.forward
	var lines []string
	var sources []int
	for i, rule := range f.rules {
		value, field, message := rule.configValue(f.kind)
		if message != "" {
			f.err = message
			f.selectRule(i, field)
			return
		}
		if value != "" {
			lines = append(lines, value)
			sources = append(sources, rule.source)
		}
	}
	e.forwardSources[hostEditorFields[e.focus].forwardType()] = sources
	e.values[e.focus] = strings.Join(lines, "\n")
	e.caret = len([]rune(e.values[e.focus]))
	e.forward = nil
}

// The editor separates rules by type, but YAML can interleave all three types.
// Restore surviving nodes at their original positions, keeping comments attached
// through edits and deletions. Insert new rules before the next surviving peer.
func (e *hostConfigEditor) writeForwards(host *yaml.Node) error {
	seq := yamlChild(host, "forwards")
	if seq == nil {
		if err := setYAML(host, "forwards", []yamlForward{}); err != nil {
			return err
		}
		seq = yamlChild(host, "forwards")
	}
	old := seq.Content
	slots := make([][]*yaml.Node, len(old)+1)
	for i, field := range hostEditorFields {
		if field.forward == 0 {
			continue
		}
		kind := field.forwardType()
		sources := e.forwardSources[kind]
		var pending []*yaml.Node
		for j, line := range forwardEditorLines(e.values[i]) {
			parts := strings.Fields(line)
			if len(parts) < 1 || len(parts) > 2 {
				return fmt.Errorf("转发规则格式错误")
			}
			rule := yamlForward{Type: kind, Listen: parts[0]}
			if len(parts) == 2 {
				rule.Target = parts[1]
			}
			if j >= len(sources) || sources[j] == 0 {
				var node yaml.Node
				if err := node.Encode(rule); err != nil {
					return err
				}
				pending = append(pending, &node)
				continue
			}
			index := sources[j] - 1
			node := old[index]
			prev := e.document.hosts[e.block].Options.Forwards[index]
			if prev.Listen != rule.Listen {
				if err := setYAML(node, "listen", rule.Listen); err != nil {
					return err
				}
			}
			if prev.Target != rule.Target {
				if err := setYAML(node, "target", rule.Target); err != nil {
					return err
				}
			}
			slots[index] = append(pending, node)
			pending = nil
		}
		slots[len(old)] = append(slots[len(old)], pending...)
	}
	seq.Content = nil
	for _, nodes := range slots {
		seq.Content = append(seq.Content, nodes...)
	}
	if len(seq.Content) == 0 {
		return setYAML(host, "forwards", nil)
	}
	return nil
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
			p.confirmDialog = f.deleteDialog(hostEditorFields[e.focus].label)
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
