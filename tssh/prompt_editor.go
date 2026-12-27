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
	"maps"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"gopkg.in/yaml.v3"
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
	{key: "Profile", label: "配置模板", group: "基本连接", hint: "填写 profiles 中的模板名；留空使用全局设置"},
	{key: "IdentityFile", label: "私钥路径", group: "认证", hint: "例如 ~/.ssh/id_ed25519；Ctrl+N 添加多把私钥", multi: true},
	{key: "Password", label: "登录密码", group: "认证", hint: "保存为 enc_password；Ctrl+U 清除本机覆盖，恢复继承", secret: true},
	{key: "PasswordCommand", label: "密码命令", group: "认证", hint: "连接时执行的外部密码命令；编辑时不会执行", secret: true},
	{key: "Answers", label: "登录应答", group: "认证", hint: "Enter 管理规则，进入后按 F7 试登录并选择提示。Ctrl+U 恢复继承", secret: true},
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
	{key: "DefaultUploadPath", label: "默认上传目录", group: "扩展功能", hint: "例如 ~/Downloads；含空格路径直接填写"},
	{key: "DefaultDownloadPath", label: "默认下载目录", group: "扩展功能", hint: "例如 ~/Downloads；含空格路径直接填写"},
}

type hostConfigEditor struct {
	document                *hostConfigDocument
	block                   int // -1 means a new host
	alias                   string
	values, initial         []string
	emptyOverrides          map[int]bool // explicitly empty YAML fields, true once cleared with Ctrl+U
	focus, caret            int
	passwordChanged         bool
	err                     string
	forward                 *forwardRulesEditor
	forwardSources          map[string][]int // original YAML rule numbers, grouped by type
	profileAnswers          map[string][]yamlAnswer
	answers, initialAnswers []hostAnswer
	answerEditor            *answerRulesEditor
	captured                *loginQuestions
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
	doc, err := p.config.document()
	if err != nil {
		p.notice = "打开配置失败：" + err.Error()
		return
	}
	e := &hostConfigEditor{
		document: doc, block: -1, values: make([]string, len(hostEditorFields)),
		emptyOverrides: make(map[int]bool), forwardSources: make(map[string][]int),
	}
	e.profileAnswers = p.config.config.profileAnswers
	if !create {
		e.alias = p.currentHost().Alias
		e.block = doc.index(e.alias)
		if e.block < 0 {
			p.notice = "主机不存在"
			return
		}
		raw := doc.hosts[e.block]
		values := configValues{}
		if err := values.apply(raw, "配置"); err != nil {
			p.notice = err.Error()
			return
		}
		e.values[0] = e.alias
		for i, rule := range raw.Options.Forwards {
			e.forwardSources[rule.Type] = append(e.forwardSources[rule.Type], i+1)
		}
		for i, field := range hostEditorFields[1:] {
			option, present := values[strings.ToLower(field.key)]
			switch field.key {
			case "Password":
				continue
			case "Answers":
				e.answers = hostAnswers(raw.Options.Credentials.Answers)
				e.initialAnswers = e.answers
			case "Profile":
				e.values[i+1] = raw.Profile
			case "GroupLabels":
				e.values[i+1] = strings.Join(raw.GroupLabels, " ")
			default:
				e.values[i+1] = strings.Join(option.values, "\n")
			}
			if field.forward != 0 && raw.Options.Forwards != nil && len(raw.Options.Forwards) == 0 {
				present = true
			}
			if present && strings.TrimSpace(e.values[i+1]) == "" {
				e.emptyOverrides[i+1] = false
			}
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
	if field.key == "Answers" {
		return
	}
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
		// Use the pending profile, including for a newly created or renamed host.
		profile, _ := e.value("Profile")
		inherited := p.config.config.profiles[strings.TrimSpace(profile)]
		value = inherited.first(field.key)
		if value == "" {
			value = configDefaults[strings.ToLower(field.key)]
		}
		if value == "" {
			value = promptRuntimeDefaults(e.values[0])[field.key]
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
	if e.answerEditor != nil {
		return p.updateAnswerEditor(msg)
	}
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
			if key == "enter" && field.key == "Answers" {
				e.openAnswerEditor(false)
				break
			}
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
			if field.key == "Answers" {
				e.openAnswerEditor(true)
			} else if field.forward != 0 {
				e.openForwardEditor()
				e.forward.addRule()
			} else if field.multi {
				e.insert("\n")
			}
		case "left", "right", "home", "end", "ctrl+u", "backspace", "delete":
			if field.key == "Answers" {
				if key == "ctrl+u" {
					e.answers = nil
				}
				break
			}
			if field.forward != 0 && key != "ctrl+u" {
				break
			}
			if editEditorText(&e.values[e.focus], &e.caret, key) {
				if field.key == "Password" {
					e.passwordChanged = true
				}
				if key == "ctrl+u" {
					if _, ok := e.emptyOverrides[e.focus]; ok {
						e.emptyOverrides[e.focus] = true
					}
					if field.forward != 0 {
						delete(e.forwardSources, field.forwardType())
					}
				}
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
		if value == strings.TrimSpace(e.initial[index]) && !e.emptyOverrides[index] {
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
	if e.block >= 0 && len(changed) == 0 && !e.answersChanged() && alias == e.alias {
		return e.document.original, nil
	}
	if alias != e.alias && e.document.index(alias) >= 0 {
		return nil, fmt.Errorf("别名已存在，请使用其他名称")
	}
	return e.document.change(func(hosts *yaml.Node) error {
		var host *yaml.Node
		if e.block < 0 {
			host = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			hosts.Content = append(hosts.Content, host)
		} else {
			host = hosts.Content[e.block]
		}
		if err := setYAML(host, "name", alias); err != nil {
			return err
		}
		if e.answersChanged() {
			if err := e.writeAnswers(host); err != nil {
				return err
			}
		}
		editForwards := false
		for _, key := range slices.Sorted(maps.Keys(changed)) {
			if strings.HasSuffix(key, "forward") {
				editForwards = true
				continue
			}
			if err := setEditorOption(host, key, changed[key]); err != nil {
				return err
			}
		}
		if editForwards {
			return e.writeForwards(host)
		}
		return nil
	})
}

func (p *sshPrompt) saveEditor() {
	e := p.editor
	content, err := e.content()
	if err != nil {
		e.err = err.Error()
		return
	}
	alias := strings.TrimSpace(e.values[0])
	if slices.ContainsFunc(e.answers, func(h hostAnswer) bool { return h.source != nil }) {
		// The form can change the effective target (including via a profile)
		// after import. Check the proposed configuration before writing it.
		index, err := parseConfig(content)
		if err != nil {
			e.err = "保存失败：" + err.Error()
			return
		}
		proposed := &tsshConfig{configPath: e.document.configPath, config: index}
		for _, h := range e.answers {
			if src := h.source; src != nil && (alias != src.target.Alias || !src.target.matches(proposed)) {
				e.err = "登录目标已变更，请恢复目标或删除导入的提示。"
				return
			}
		}
	}
	refreshed, err := e.document.save(content, p.config.home)
	if err != nil {
		e.err = "保存失败：" + err.Error()
		return
	}
	userConfig, p.config = refreshed, refreshed
	p.hosts = getAllHosts()
	if p.questions != nil && e.alias == p.questions.Alias && (alias != e.alias || !p.questions.matches(refreshed)) {
		p.questions = nil
	}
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
