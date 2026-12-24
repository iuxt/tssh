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
	"bytes"
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/trzsz/ssh_config"
)

type hostEditorField struct {
	key, label, group, hint string
	multi, secret           bool
	choices                 []string
	forward                 forwardEditorKind
}

var hostEditorFields = []hostEditorField{
	{key: "Host", label: "主机别名", group: "基本连接", hint: "必填，支持中文；不能包含空格或通配符"},
	{key: "HostName", label: "主机地址", group: "基本连接", hint: "填写 IP 地址或域名，端口单独设置。"},
	{key: "User", label: "登录用户", group: "基本连接", hint: "例如 root、ubuntu；留空继承配置或使用本地用户"},
	{key: "Port", label: "SSH 端口", group: "基本连接", hint: "1–65535；默认 22"},
	{key: "GroupLabels", label: "分组标签", group: "基本连接", hint: "以空格分隔，例如 生产 华东"},
	{key: "IdentityFile", label: "私钥路径", group: "认证", hint: "例如 ~/.ssh/id_ed25519；Ctrl+N 添加多把私钥", multi: true},
	{key: "Password", label: "登录密码", group: "认证", hint: "输入替换已存密码；Ctrl+U 清除此 Host 的密码；保存为 encPassword", secret: true},
	{key: "PasswordCommand", label: "密码命令", group: "认证", hint: "连接时执行的外部密码命令；编辑时不会执行", secret: true},
	{key: "IdentitiesOnly", label: "仅指定密钥", group: "认证", hint: "yes / no；留空继承或使用默认值", choices: []string{"yes", "no"}},
	{key: "PreferredAuthentications", label: "认证顺序", group: "认证", hint: "例如 publickey,keyboard-interactive,password"},
	{key: "PasswordAuthentication", label: "密码认证", group: "认证", hint: "yes / no", choices: []string{"yes", "no"}},
	{key: "PubkeyAuthentication", label: "公钥认证", group: "认证", hint: "yes / no", choices: []string{"yes", "no"}},
	{key: "ProxyJump", label: "跳板机", group: "代理", hint: "例如 bastion 或 user@host:22；多跳用逗号分隔"},
	{key: "ProxyCommand", label: "代理命令", group: "代理", hint: "例如 ssh -W %h:%p bastion；与 ProxyJump 二选一"},
	{key: "ForwardAgent", label: "转发认证代理", group: "代理", hint: "yes / no", choices: []string{"yes", "no"}},
	{key: "LocalForward", label: "本地端口转发", group: "端口转发", hint: "在本机监听，由 SSH 服务器访问目标服务", multi: true, forward: localForwardEditor},
	{key: "RemoteForward", label: "远程端口转发", group: "端口转发", hint: "在 SSH 服务器监听，由本机访问目标服务", multi: true, forward: remoteForwardEditor},
	{key: "DynamicForward", label: "SOCKS 代理", group: "端口转发", hint: "在本机监听 SOCKS 请求，由 SSH 服务器访问请求的目标", multi: true, forward: dynamicForwardEditor},
	{key: "ExitOnForwardFailure", label: "转发失败退出", group: "端口转发", hint: "yes / no", choices: []string{"yes", "no"}},
	{key: "ConnectTimeout", label: "连接超时", group: "连接行为", hint: "非负整数，单位秒"},
	{key: "ServerAliveInterval", label: "SSH 保活间隔", group: "连接行为", hint: "非负整数，单位秒；0 关闭协议层保活"},
	{key: "ServerAliveCountMax", label: "SSH 保活重试次数", group: "连接行为", hint: "非负整数"},
	{key: "EnableTerminalKeepAlive", label: "自动发送保活字符", group: "连接行为", hint: "yes / no；默认 no；仅终端会话生效，传输和控制台期间暂停", choices: []string{"yes", "no"}},
	{key: "TerminalKeepAliveInterval", label: "字符保活间隔", group: "连接行为", hint: "正整数，单位秒；默认 60；键盘输入后重新计时"},
	{key: "TerminalKeepAliveChars", label: "保活发送字符", group: "连接行为", hint: `默认 \x20（空格）；可用 \x20\b（空格后退格）；相当于实际键盘输入`},
	{key: "StrictHostKeyChecking", label: "主机密钥检查", group: "连接行为", hint: "yes / ask / accept-new / no", choices: []string{"yes", "ask", "accept-new", "no"}},
	{key: "Compression", label: "OpenSSH 压缩", group: "连接行为", hint: "仅 OpenSSH 主连接支持，原生连接不支持压缩", choices: []string{"yes", "no"}},
	{key: "RequestTTY", label: "终端分配", group: "连接行为", hint: "auto / yes / no / force", choices: []string{"auto", "yes", "no", "force"}},
	{key: "RemoteCommand", label: "登录后命令", group: "连接行为", hint: "例如 tmux attach；按需配置 RequestTTY force"},
	{key: "EnableTrzsz", label: "trzsz 传输", group: "扩展功能", hint: "yes / no；默认 yes", choices: []string{"yes", "no"}},
	{key: "EnableZmodem", label: "Zmodem 传输", group: "扩展功能", hint: "yes / no；默认 yes", choices: []string{"yes", "no"}},
	{key: "EnableDragFile", label: "拖拽上传", group: "扩展功能", hint: "yes / no；默认 no；开启后将本地文件拖入终端即可上传", choices: []string{"yes", "no"}},
	{key: "DragFileUploadCommand", label: "拖拽上传命令", group: "扩展功能", hint: "trz / rz；默认 rz；trz 需开启 trzsz 传输，rz 需开启 Zmodem 传输", choices: []string{"trz", "rz"}},
	{key: "EnableOSC52", label: "远程剪贴板", group: "扩展功能", hint: "yes / no；默认 no", choices: []string{"yes", "no"}},
	{key: "EnableSessionLog", label: "保存终端日志", group: "扩展功能", hint: "yes / no；默认 no；保存到 ~/.tssh/log/别名-日期.log", choices: []string{"yes", "no"}},
	{key: "DefaultUploadPath", label: "默认上传目录", group: "扩展功能", hint: "例如 ~/Downloads；含空格路径使用双引号"},
	{key: "DefaultDownloadPath", label: "默认下载目录", group: "扩展功能", hint: "例如 ~/Downloads；含空格路径使用双引号"},
}

type hostConfigEditor struct {
	document        *hostConfigDocument
	block           int // -1 means a new host
	alias           string
	values, initial []string
	focus, caret    int
	passwordChanged bool
	err             string
	forward         *forwardRulesEditor
}

func (p *sshPrompt) openEditor(create bool) {
	p.notice = ""
	if p.config == nil || p.config.configPath == "" {
		p.notice = "没有可写的主配置路径"
		return
	}
	if !create && p.currentHost() == nil {
		p.notice = "请先选择要编辑的主机"
		return
	}
	documents, err := hostConfigDocuments(p.config.configPath)
	if err != nil {
		p.notice = "打开配置失败：" + err.Error()
		return
	}
	e := &hostConfigEditor{document: documents[0], block: -1, values: make([]string, len(hostEditorFields))}
	if !create {
		e.alias = p.currentHost().Alias
		e.document, e.block = documents[0].findHostBlock(e.alias)
		if e.block < 0 {
			p.notice = "没有找到该别名的 Host 配置块；请使用 n 新增独立配置"
			return
		}
		e.values[0] = e.alias
		block := e.document.blocks[e.block]
		for i, field := range hostEditorFields[1:] {
			if field.key == "Password" {
				continue
			}
			e.values[i+1] = strings.Join(block.values[strings.ToLower(field.key)], "\n")
		}
	}
	e.initial = append([]string(nil), e.values...)
	e.caret = len([]rune(e.values[0]))
	p.editor = e
}

func (e *hostConfigEditor) value(key string) (string, string) {
	for i, field := range hostEditorFields {
		if field.key == key {
			return e.values[i], e.initial[i]
		}
	}
	return "", ""
}

func (e *hostConfigEditor) insert(text string) {
	field := hostEditorFields[e.focus]
	if !insertEditorText(&e.values[e.focus], &e.caret, text, field.multi) {
		return
	}
	if field.key == "Password" {
		e.passwordChanged = true
	}
	e.err = ""
}

func cleanEditorText(text string, multi bool) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' && multi {
			return r
		}
		if unicode.IsControl(r) {
			if unicode.IsSpace(r) {
				return ' '
			}
			return -1
		}
		return r
	}, strings.ReplaceAll(text, "\r\n", "\n"))
}

func insertEditorText(value *string, caret *int, text string, multi bool) bool {
	text = cleanEditorText(text, multi)
	if text == "" {
		return false
	}
	chars := []rune(*value)
	*value = string(chars[:*caret]) + text + string(chars[*caret:])
	*caret += len([]rune(text))
	return true
}

func editEditorText(value *string, caret *int, key string) bool {
	switch key {
	case "left":
		*caret = max(0, *caret-1)
	case "right":
		*caret = min(len([]rune(*value)), *caret+1)
	case "home":
		*caret = 0
	case "end":
		*caret = len([]rune(*value))
	case "ctrl+u":
		*value, *caret = "", 0
		return true
	case "backspace", "delete":
		chars := []rune(*value)
		index := *caret
		if key == "backspace" {
			index--
		}
		if index >= 0 && index < len(chars) {
			*value = string(chars[:index]) + string(chars[index+1:])
			*caret = index
			return true
		}
	}
	return false
}

func (p *sshPrompt) cycleEditorChoice() bool {
	e := p.editor
	field := hostEditorFields[e.focus]
	if len(field.choices) == 0 {
		return false
	}
	value := strings.TrimSpace(e.values[e.focus])
	if value == "" {
		// Use the same effective value shown in connection details, including
		// inherited settings, extension precedence and runtime defaults.
		alias := strings.TrimSpace(e.values[0])
		for _, entry := range getPromptConfigEntries(&sshHost{Alias: alias}, p.config) {
			if strings.EqualFold(entry.key, field.key) {
				value = entry.value
				break
			}
		}
	}
	index := slices.IndexFunc(field.choices, func(choice string) bool { return strings.EqualFold(choice, value) })
	value = field.choices[(index+1)%len(field.choices)]
	e.values[e.focus], e.caret = value, len([]rune(value))
	return true
}

func (e *hostConfigEditor) focusField(index int) {
	e.focus, e.caret = index, len([]rune(e.values[index]))
}

func (e *hostConfigEditor) jumpGroup(delta int) {
	current := hostEditorFields[e.focus].group
	for i := e.focus + delta; i >= 0 && i < len(hostEditorFields); i += delta {
		group := hostEditorFields[i].group
		if group != current {
			e.focusField(slices.IndexFunc(hostEditorFields, func(field hostEditorField) bool { return field.group == group }))
			return
		}
	}
}

func (p *sshPrompt) updateEditor(msg tea.Msg) (tea.Model, tea.Cmd) {
	e := p.editor
	if e.forward != nil {
		return p.updateForwardEditor(msg)
	}
	field := hostEditorFields[e.focus]
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = max(1, msg.Width), max(1, msg.Height)
	case tea.PasteMsg:
		if field.forward != 0 {
			e.openForwardEditor()
			e.forward.pasteRules(msg.Content)
		} else {
			e.insert(msg.Content)
		}
	case tea.MouseWheelMsg:
		p.wheelEditor(msg)
	case tea.KeyPressMsg:
		e.err = ""
		key := msg.String()
		switch key {
		case "ctrl+c", "ctrl+q":
			p.quit = true
			return p, tea.Quit
		case "esc":
			p.editor = nil
			p.notice = "已取消，配置未保存"
		case "ctrl+s":
			p.saveEditor()
		case "f5":
			e.focusField(slices.IndexFunc(hostEditorFields, func(field hostEditorField) bool {
				return field.forward == localForwardEditor
			}))
		case "pgup":
			e.jumpGroup(-1)
		case "pgdown":
			e.jumpGroup(1)
		case "tab", "down", "enter", "shift+tab", "up":
			if key == "enter" && field.forward != 0 {
				e.openForwardEditor()
				break
			}
			delta := 1
			if key == "shift+tab" || key == "up" {
				delta = -1
			}
			e.focusField((e.focus + delta + len(hostEditorFields)) % len(hostEditorFields))
		case "ctrl+n":
			if field.forward != 0 {
				e.openForwardEditor()
				e.forward.addRule()
			} else if field.multi {
				e.insert("\n")
			}
		case "left", "right", "home", "end", "ctrl+u", "backspace", "delete":
			if field.forward == 0 && editEditorText(&e.values[e.focus], &e.caret, key) && field.key == "Password" {
				e.passwordChanged = true
			}
		default:
			if field.forward != 0 {
				break
			}
			if msg.Text == " " && p.cycleEditorChoice() {
				break
			}
			if msg.Text != "" {
				e.insert(msg.Text)
			}
		}
	}
	return p, nil
}

func (e *hostConfigEditor) content() ([]byte, error) {
	alias := strings.TrimSpace(e.values[0])
	if err := validateHostAlias(alias); err != nil {
		e.focus = 0
		e.caret = len([]rune(e.values[0]))
		return nil, err
	}
	changed := map[string][]string{}
	for i, field := range hostEditorFields[1:] {
		index := i + 1
		if field.key == "Password" {
			if !e.passwordChanged {
				continue
			}
			changed["password"], changed["encpassword"] = nil, nil
			if e.values[index] != "" {
				encoded, err := encodeSecret([]byte(e.values[index]))
				if err != nil {
					return nil, err
				}
				changed["encpassword"] = []string{encoded}
			}
			continue
		}
		value := strings.TrimSpace(e.values[index])
		if value == strings.TrimSpace(e.initial[index]) {
			continue
		}
		if err := validateHostField(field.key, value); err != nil {
			e.focus, e.caret = index, len([]rune(e.values[index]))
			return nil, err
		}
		if !field.multi && strings.Contains(value, "\n") {
			return nil, fmt.Errorf("%s 只能填写一行", field.key)
		}
		lower := strings.ToLower(field.key)
		changed[lower] = nil
		for _, line := range strings.Split(value, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				changed[lower] = append(changed[lower], line)
			}
		}
	}
	// Only reject proxy conflicts introduced by the form; existing configurations
	// can intentionally contain both directives and are preserved on unrelated edits.
	jump, initialJump := e.value("ProxyJump")
	command, initialCommand := e.value("ProxyCommand")
	if (jump != initialJump || command != initialCommand) &&
		strings.TrimSpace(jump) != "" && strings.TrimSpace(command) != "" {
		return nil, fmt.Errorf("ProxyJump 与 ProxyCommand 请只填写一项")
	}
	if e.block >= 0 && len(changed) == 0 && alias == e.alias {
		return e.document.original, nil
	}
	var block []string
	if e.block >= 0 {
		source := e.document.blocks[e.block]
		block = append([]string(nil), e.document.lines[source.start:source.end]...)
	} else {
		block = []string{"Host " + alias}
	}
	header := block[0]
	if alias != e.alias || e.block < 0 || len(e.document.blocks[e.block].aliases) > 1 {
		header = "Host " + alias
		if _, comment, ok := strings.Cut(block[0], "#"); ok {
			header += " #" + comment
		}
	}
	updated := []string{header}
	for _, field := range hostEditorFields[1:] {
		lower := strings.ToLower(field.key)
		if field.key == "Password" {
			for _, value := range changed["encpassword"] {
				updated = append(updated, "    encPassword "+value)
			}
		} else {
			for _, value := range changed[lower] {
				updated = append(updated, "    "+field.key+" "+value)
			}
		}
	}
	for index, line := range block[1:] {
		key, _ := configLineParts(line)
		if _, ok := changed[key]; !ok {
			updated = append(updated, line)
		} else if e.block >= 0 {
			if comment := e.document.comments[e.document.blocks[e.block].start+index+1]; comment != "" {
				updated = append(updated, "    #"+comment)
			}
		}
	}
	var lines []string
	if e.block < 0 {
		lines = append(updated, "", "Host *")
		lines = append(lines, e.document.lines...)
	} else {
		source := e.document.blocks[e.block]
		lines = append(lines, e.document.lines[:source.start]...)
		lines = append(lines, updated...)
		if len(source.aliases) > 1 {
			// Give the selected alias its own copy; other aliases retain the original.
			remaining := []string{}
			for _, old := range source.aliases {
				if old != e.alias {
					remaining = append(remaining, old)
				}
			}
			// A remaining wildcard can still match the edited (or renamed)
			// alias, duplicating multi-value options and restoring cleared fields.
			if (hostConfigBlock{aliases: remaining}).matches(alias) {
				remaining = append(remaining, "!"+alias)
			}
			if len(remaining) > 0 {
				lines = append(lines, "Host "+strings.Join(remaining, " "))
				lines = append(lines, e.document.lines[source.start+1:source.end]...)
			}
		}
		lines = append(lines, e.document.lines[source.end:]...)
	}
	content := []byte(strings.Join(lines, e.document.newline))
	if len(content) > 0 && !bytes.HasSuffix(content, []byte(e.document.newline)) {
		content = append(content, e.document.newline...)
	}
	if _, err := ssh_config.Decode(bytes.NewReader(content)); err != nil {
		return nil, fmt.Errorf("配置格式不正确：%w", err)
	}
	return content, nil
}

func (p *sshPrompt) saveEditor() {
	e := p.editor
	content, err := e.content()
	if err != nil {
		e.err = err.Error()
		return
	}
	alias := strings.TrimSpace(e.values[0])
	documents, err := hostConfigDocuments(p.config.configPath)
	if err != nil {
		e.err = err.Error()
		return
	}
	if alias != e.alias {
		for _, d := range documents {
			for _, block := range d.blocks {
				if slices.Contains(block.aliases, alias) {
					e.err = "别名已存在，请使用其他名称"
					return
				}
			}
		}
	}
	if err := e.document.write(content); err != nil {
		e.err = "保存失败：" + err.Error()
		return
	}
	refreshed := &tsshConfig{home: p.config.home, configPath: p.config.configPath, exConfigPath: p.config.exConfigPath}
	// Connection helpers read the global configuration, so reload it along with
	// the prompt's host list and detail cache after a successful write.
	userConfig = refreshed
	p.config = refreshed
	p.hosts = getAllHosts()
	p.detailCache = nil
	p.clearSearch()
	for i, host := range p.visible {
		if host.Alias == alias {
			p.cursor = i
			break
		}
	}
	p.editor = nil
	p.detailFocus = false
	p.notice = "已保存：" + alias
}

func (e *hostConfigEditor) displayValue(index, width int) string {
	field := hostEditorFields[index]
	value := e.values[index]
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
			block := e.document.blocks[e.block]
			if len(block.values["password"]) > 0 || len(block.values["encpassword"]) > 0 {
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
	return e.values[i] != e.initial[i] || hostEditorFields[i].key == "Password" && e.passwordChanged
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
	case field.forward != 0:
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
		if f := e.forward; f != nil {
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
