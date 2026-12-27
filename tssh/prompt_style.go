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
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	promptAccent   = "1;38;2;166;209;137"
	promptMuted    = "38;2;170;178;206"
	promptActive   = "1;38;2;48;52;70;48;2;166;209;137"
	promptSurface  = "38;2;212;219;245;48;2;41;44;60"
	promptBar      = "38;2;170;178;206;48;2;35;38;52"
	promptRule     = "38;2;143;155;188"
	promptPanelGap = 3
)

func promptColor(code, value string) string {
	if value == "" {
		return ""
	}
	if isRunningOnOldWindows.Load() {
		switch code {
		case promptActive:
			code = "1;30;42"
		case promptAccent:
			code = "1;32"
		case promptMuted:
			code = "2"
		case promptRule:
			code = "37"
		}
	}
	return "\033[" + code + "m" + value + "\033[0m"
}

// Reapply the row's base colors after inline styles without changing the
// terminal's palette or its background outside the alternate screen.
func promptSurfaceLine(text string, width int, bar bool) string {
	code := promptSurface
	if bar {
		code = promptBar
	}
	line := fitPromptText(text, width)
	if isRunningOnOldWindows.Load() {
		return line
	}
	return promptColor(code, strings.ReplaceAll(line, "\033[0m", "\033[0;"+code+"m"))
}

func (p *sshPrompt) displayPath(path string) string {
	if p.config != nil && p.config.home != "" {
		if rel, ok := strings.CutPrefix(path, p.config.home+string(filepath.Separator)); ok {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return path
}

func promptShortcut(key, label string) string {
	return promptColor(promptAccent, key) + promptColor(promptMuted, " "+label)
}

func fitPromptText(value string, width int) string {
	if width <= 0 {
		return ""
	}
	value = ansi.Truncate(value, width, "…")
	return value + strings.Repeat(" ", max(0, width-ansi.StringWidth(value)))
}

func promptLineWithStatus(label, status string, width int) string {
	gap := width - ansi.StringWidth(label) - ansi.StringWidth(status)
	if status == "" || gap < 2 {
		return label
	}
	return label + strings.Repeat(" ", gap) + promptColor(promptMuted, status)
}

func truncatePromptMiddle(value string, width int) string {
	if ansi.StringWidth(value) <= width {
		return value
	}
	if width < 4 {
		return ansi.Truncate(value, max(0, width), "…")
	}
	firstWidth := width / 2
	first := ansi.Truncate(value, firstWidth, "")
	return first + "…" + promptTextTail(value, width-ansi.StringWidth(first)-1)
}

func promptTextTail(value string, width int) string {
	if width <= 0 {
		return ""
	}
	tail := ansi.TruncateLeft(value, ansi.StringWidth(value)-width, "")
	if ansi.StringWidth(tail) > width {
		// A wide grapheme can straddle the cut. Leave room for the search caret.
		cluster, _ := ansi.FirstGraphemeCluster(tail, ansi.GraphemeWidth)
		tail = tail[len(cluster):]
	}
	return tail
}

func promptHostColumns(name, address string, width int) string {
	if width < 30 {
		return fitPromptText(truncatePromptMiddle(name, width), width)
	}
	addressWidth := max(16, (width-2)*2/5)
	nameWidth := width - addressWidth - 2
	return fitPromptText(truncatePromptMiddle(name, nameWidth), nameWidth) + "  " +
		fitPromptText(truncatePromptMiddle(address, addressWidth), addressWidth)
}

func (entry promptConfigEntry) label() string {
	label := entry.key
	if strings.EqualFold(label, "Compression") {
		label += "（仅 OpenSSH 主连接）"
	}
	if entry.source != "" {
		label += "（" + entry.source + "）"
	}
	return label
}

func promptDetails(entries []promptConfigEntry, width int) []string {
	if width <= 0 {
		return nil
	}
	if len(entries) == 0 {
		return []string{promptColor(promptMuted, "选择主机后查看连接信息")}
	}
	var lines []string
	labelWidth := 0
	for _, entry := range entries {
		label := entry.label()
		labelWidth = max(labelWidth, min(ansi.StringWidth(label), width/2))
	}
	for _, entry := range entries {
		label := entry.label()
		// Keep short values in aligned columns; long and multiline values still
		// wrap in full beneath their labels so scrolling can reach every byte.
		if ansi.StringWidth(label) <= labelWidth && !strings.Contains(entry.value, "\n") &&
			ansi.StringWidth(entry.value) <= width-labelWidth-2 {
			lines = append(lines, promptColor(promptMuted, fitPromptText(label, labelWidth))+"  "+entry.value)
			continue
		}
		// Every value is wrapped, never truncated; scrolling can reach its end.
		for _, line := range strings.Split(ansi.Hardwrap(label, width, true), "\n") {
			lines = append(lines, promptColor(promptMuted, line))
		}
		for _, line := range strings.Split(ansi.Hardwrap(entry.value, max(1, width-2), true), "\n") {
			lines = append(lines, "  "+line)
		}
	}
	return lines
}

// The header and shortcut bar sit outside the frame. Split is the content
// width to the left of " │ ", or zero for a single pane.
func promptFrame(body []string, width, split int) []string {
	inner := width - 2
	edge := func(left, joint, right string) string {
		if split == 0 {
			return promptColor(promptRule, left+strings.Repeat("─", inner)+right)
		}
		line := strings.Repeat("─", split+1) + joint + strings.Repeat("─", inner-split-2)
		return promptColor(promptRule, left+line+right)
	}
	side := promptColor(promptRule, "│")
	return promptFrameRows(body, inner, edge("┌", "┬", "┐"), edge("└", "┴", "┘"), side, side)
}

func (p *sshPrompt) promptPanelFrame(body []string, width int) []string {
	left, right := p.panelWidths()
	if right == 0 || p.showShortcuts {
		return promptFrame(body, width, 0)
	}

	// The shared divider is always a heavy edge of the focused panel.
	// Each horizontal run includes one space beside the divider.
	thin, bold := promptColor(promptRule, "│"), promptColor(promptAccent, "┃")
	if p.detailFocus {
		list, detail := strings.Repeat("─", left+1), strings.Repeat("━", right+1)
		top := promptColor(promptRule, "┌"+list) + promptColor(promptAccent, "┲"+detail+"┓")
		base := promptColor(promptRule, "└"+list) + promptColor(promptAccent, "┺"+detail+"┛")
		return promptFrameRows(body, width-2, top, base, thin, bold)
	}
	list, detail := strings.Repeat("━", left+1), strings.Repeat("─", right+1)
	top := promptColor(promptAccent, "┏"+list+"┱") + promptColor(promptRule, detail+"┐")
	base := promptColor(promptAccent, "┗"+list+"┹") + promptColor(promptRule, detail+"┘")
	return promptFrameRows(body, width-2, top, base, bold, thin)
}

func promptFrameRows(body []string, inner int, top, base, left, right string) []string {
	lines := make([]string, 0, len(body)+2)
	lines = append(lines, top)
	for _, row := range body {
		lines = append(lines, left+fitPromptText(row, inner)+right)
	}
	return append(lines, base)
}

func (p *sshPrompt) framed() bool {
	return p.width >= 4 && p.height >= promptChromeRows+1
}

func (p *sshPrompt) bodyWidth() int {
	if p.framed() {
		return p.width - 2
	}
	return max(1, p.width)
}

func (p *sshPrompt) panelWidths() (int, int) {
	width := p.bodyWidth()
	if p.width < 76 {
		return width, 0
	}
	left := (width - promptPanelGap) * 52 / 100
	return left, width - left - promptPanelGap
}

// Retain nearby host details while bounding memory when browsing large inventories.
const maxCachedHostDetails = 64

func (p *sshPrompt) detailLines() []string {
	host := p.currentHost()
	if p.detailCache == nil {
		p.detailCache = make(map[*sshHost][]promptConfigEntry)
	}
	entries, ok := p.detailCache[host]
	if !ok {
		if len(p.detailCache) >= maxCachedHostDetails {
			clear(p.detailCache)
		}
		entries = getPromptConfigEntries(host, p.config)
		p.detailCache[host] = entries
	}
	if !p.showAllConfig {
		configured := make([]promptConfigEntry, 0, len(entries))
		for _, entry := range entries {
			if entry.source != "默认" {
				configured = append(configured, entry)
			}
		}
		entries = configured
	}
	_, width := p.panelWidths()
	if width == 0 && p.detailFocus {
		width = p.bodyWidth()
	}
	return promptDetails(entries, width)
}

func promptHelp(width int) []string {
	entries := []string{
		"确认连接  ↑↓ 选择主机，Enter 连接（搜索时先锁定关键词，再按一次连接）",
		"取消连接  等待连接时按 Esc 返回列表",
		"登录应答  主机列表按 F7 查看上次登录提示。在认证 → 登录应答中按 F7 试登录，选择提示后按 Enter 配置",
		"搜索主机  / 开始搜索；匹配别名、地址和分组标签，空格分隔多个关键词",
		"锁定筛选  Enter 锁定关键词；再按 / 可继续添加条件",
		"取消输入  Esc 或 / 取消当前输入，保留已锁定的筛选条件",
		"清空筛选  Ctrl+E",
		"滚轮操作  滚轮浏览指针所在面板和帮助，编辑表单中切换字段，转发规则页中切换规则",
		"管理配置  n / N 新增主机；e / E 编辑选中主机（浏览时）；Ctrl+S 保存，Esc 取消",
		"删除主机  Delete / F6（浏览时）；弹窗默认取消，选择删除后 Enter 或按 y 确认，Esc / n 取消",
		"调整顺序  列表浏览时 PageUp 上移、PageDown 下移选中主机一位，自动保存；筛选后仅交换相邻匹配主机",
		"填写表单  Tab / Shift+Tab 或 ↑↓ 切换字段；PgUp / PgDn 切换分组；←→ / Home / End 移动光标；Ctrl+U 清空字段",
		"切换选项  yes / no 字段按空格切换；主机密钥检查与终端分配按空格循环可选值；Ctrl+U 恢复继承",
		"端口转发  表单中按 F5 跳到转发分组，Enter 管理规则；规则页内 Ctrl+N 添加，Ctrl+D 删除",
		"私钥配置  Ctrl+N 添加一行，也可粘贴多行；留空使用继承值或默认值",
		"切换面板  v / V 切换主机列表与配置详情；窄屏时切换列表 / 详情页",
		"全部配置  a / A 或 F3 切换已配置项和全部配置（含默认值）；搜索时用 F3",
		"滚动详情  切到详情后，↑↓ 滚动、←→ / PageUp / PageDown 翻页、Home / End 首尾，Esc 返回",
		"配置来源  配置 / 模板 / 全局表示已填写的值；全部配置还包含程序默认值和未设置的字段",
		"退出界面  Ctrl+C / Ctrl+Q；浏览时也可按 q / Q",
		"上一主机  ↑ / Shift+Tab / Ctrl+K；浏览时也可按 k / K",
		"下一主机  ↓ / Tab / Ctrl+J；浏览时也可按 j / J",
		"向上翻页  ← / Ctrl+H / Ctrl+U / Ctrl+B；浏览时也可按 h / u / b（含大写）；搜索、详情和帮助中也可按 PageUp",
		"向下翻页  → / Ctrl+L / Ctrl+D / Ctrl+F；浏览时也可按 l / d / f（含大写）；搜索、详情和帮助中也可按 PageDown",
		"首尾主机  Home / End；浏览时也可按 g / G",
		"关闭帮助  ? / Esc；帮助较长时用 ↑ / ↓ 或翻页键滚动",
	}
	return strings.Split(ansi.Hardwrap(strings.Join(entries, "\n\n"), max(1, width), true), "\n")
}

var promptVersion = "v" + kTsshVersion

func promptHeader(label, path string, width int) string {
	status := promptVersion + " "
	// Leave two columns between the label, optional path and version.
	if space := width - ansi.StringWidth(label) - len(status) - 4; space >= 14 && path != "" {
		status = truncatePromptMiddle(path, space) + "  " + status
	}
	return promptLineWithStatus(label, status, width)
}

func (p *sshPrompt) promptHeading(width int) string {
	available := width - len(promptVersion) - 3
	if available < 10 {
		return p.searchLine(width)
	}
	title := ""
	if available >= 21 {
		title = promptColor(promptAccent, " tssh") + "  "
	}
	search := p.searchLine(available - ansi.StringWidth(title))
	if p.showShortcuts {
		search = "帮助"
	}
	path := ""
	if p.config != nil {
		path = p.displayPath(p.config.configPath)
	}
	return promptHeader(title+search, path, width)
}

func (p *sshPrompt) searchLine(width int) string {
	if p.search {
		label := ""
		if width >= 12 {
			label = promptColor(promptAccent, "搜索  ")
		}
		caret := promptColor(promptAccent, "▏")
		queryWidth := width - ansi.StringWidth(label) - ansi.StringWidth(caret)
		query := p.query
		if ansi.StringWidth(query) > queryWidth {
			prefix := ""
			if queryWidth >= 3 {
				prefix = "…"
			}
			query = prefix + promptTextTail(query, queryWidth-ansi.StringWidth(prefix))
		}
		return label + query + caret
	}
	key := promptColor(promptAccent, "/") + "  "
	if p.keywords == "" {
		hint := "搜索别名、地址或标签"
		if ansi.StringWidth(key+hint) > width {
			hint = "搜索"
		}
		return key + promptColor(promptMuted, hint)
	}
	label := key + "筛选  "
	clear := "Ctrl+E 清空"
	filterWidth := width - ansi.StringWidth(label)
	if filterWidth >= ansi.StringWidth(clear)+8 {
		filterWidth -= ansi.StringWidth(clear) + 2
	}
	filter := label + promptColor("1", ansi.Truncate(p.keywords, max(0, filterWidth), "…"))
	return promptLineWithStatus(filter, clear, width)
}

func (p *sshPrompt) promptStatus() string {
	if p.search && p.keywords != "" {
		return promptColor(promptMuted, "已锁定  "+p.keywords)
	}
	if p.showShortcuts {
		return ""
	}
	if !p.search && p.hasQuestions() {
		return p.questionStatus()
	}
	return p.notice
}

func promptStatusLine(actions, status string, width int) string {
	if status == "" {
		return actions
	}
	status = ansi.Truncate(status, width, "…")
	return fitPromptText(actions, width-ansi.StringWidth(status)) + status
}

func (p *sshPrompt) promptHostRow(index, width int) string {
	if len(p.visible) == 0 {
		switch index {
		case 0:
			if len(p.hosts) == 0 {
				return "暂无可用主机"
			}
			return "未找到匹配的主机"
		case 1:
			if len(p.hosts) == 0 {
				return promptShortcut("n", "添加第一台主机")
			}
			return promptShortcut("Ctrl+E", "清空筛选")
		}
		return ""
	}
	if index >= len(p.visible) {
		return ""
	}
	host := p.visible[index]
	columns := promptHostColumns(host.Alias, host.Host, width-3)
	if index != p.cursor {
		return "   " + columns
	}
	if p.detailFocus {
		return promptColor("1", fitPromptText(promptSelectedIcon, 2)+" "+columns)
	}
	return promptColor(promptActive, fitPromptText(promptCursorIcon, 2)+" "+columns)
}

func promptAddress(host *sshHost) string {
	address, port := host.Host, host.Port
	if address == "" {
		address = host.Alias
	}
	if port == "" {
		port = "22"
	}
	if strings.HasPrefix(address, "[") && strings.HasSuffix(address, "]") {
		address = address[1 : len(address)-1]
	}
	return net.JoinHostPort(address, port)
}

func (p *sshPrompt) promptTarget(width int) string {
	host := p.currentHost()
	if host == nil {
		return ""
	}
	target := promptAddress(host)
	if host.User != "" {
		target = host.User + "@" + target
	}
	return promptColor("1", truncatePromptMiddle(target, width))
}

func (p *sshPrompt) promptBody(width, rows int) []string {
	if p.showShortcuts {
		help := promptHelp(width)
		start := min(p.helpOffset, max(0, len(help)-rows))
		end := min(start+rows, len(help))
		title := promptLineWithStatus(promptColor(promptAccent, "快捷键说明"), fmt.Sprintf("%d–%d / %d", start+1, end, len(help)), width)
		lines := append([]string{title, ""}, help[start:end]...)
		return append(lines, make([]string, rows-end+start)...)
	}

	left, right := p.panelWidths()
	showList := right > 0 || !p.detailFocus
	if !showList {
		right = width
	}
	divider := promptColor(promptRule, " │ ")
	if p.framed() && showList && right > 0 {
		divider = promptColor(promptAccent, " ┃ ")
	}
	join := func(list, details string) string {
		if !showList {
			return details
		}
		if right == 0 {
			return list
		}
		return fitPromptText(list, left) + divider + fitPromptText(details, right)
	}

	var listTitle, detailTitle, detailTarget string
	listStart := p.cursor / rows * rows
	if showList {
		heading := strings.TrimRight("   "+promptHostColumns("主机名称", "地址", left-3), " ")
		page := ""
		if len(p.visible) > rows {
			page = fmt.Sprintf("%d / %d 页", p.cursor/rows+1, (len(p.visible)+rows-1)/rows)
		}
		listTitle = promptLineWithStatus(promptColor(promptMuted, heading), page, left)
	}
	var details []string
	if right > 0 {
		title, position, style := "连接详情", "", promptMuted
		if p.detailFocus {
			style = promptAccent
		}
		if p.currentHost() != nil {
			if p.showAllConfig {
				title += " · 全部"
			} else {
				title += " · 已配置"
			}
		}
		detailTarget = p.promptTarget(right)
		details = p.detailLines()
		if len(details) > rows {
			start := min(p.detailOffset, len(details)-rows)
			position = fmt.Sprintf("%d–%d / %d", start+1, start+rows, len(details))
			details = details[start:]
		}
		detailTitle = promptLineWithStatus(promptColor(style, title), position, right)
	}
	lines := []string{join(listTitle, detailTitle), join("", detailTarget)}
	for row := 0; row < rows; row++ {
		var list, detail string
		if showList {
			list = p.promptHostRow(listStart+row, left)
		}
		if row < len(details) {
			detail = details[row]
		}
		lines = append(lines, join(list, detail))
	}
	return lines
}

func fitPromptActions(width int, actions ...string) string {
	var line string
	for _, action := range actions {
		if action == "" {
			continue
		}
		space := ""
		if line != "" {
			space = "  "
		}
		if ansi.StringWidth(line)+len(space)+ansi.StringWidth(action) <= width {
			line += space + action
		}
	}
	return line
}

func (p *sshPrompt) promptActions(width, secondaryWidth int) (string, string) {
	help := promptShortcut("?", "帮助")
	exit := promptShortcut("q", "退出")
	selectHost := promptShortcut("↑↓", "选择")
	scroll := promptShortcut("↑↓", "滚动")
	page := promptShortcut("←→", "翻页")
	clear := promptShortcut("Ctrl+E", "清空")
	if p.showShortcuts {
		return fitPromptActions(width, promptShortcut("Esc", "返回"), scroll, page), ""
	}
	toggleKey, toggleLabel := "a", "全部配置"
	if p.search {
		toggleKey = "F3"
	}
	if p.showAllConfig {
		toggleLabel = "仅已配置"
	}
	toggle := ""
	if _, right := p.panelWidths(); (right > 0 || p.detailFocus) && p.currentHost() != nil {
		toggle = promptShortcut(toggleKey, toggleLabel)
	}
	if p.search {
		cancel := promptShortcut("Esc", "取消")
		navigation := selectHost
		if p.detailFocus {
			cancel, navigation = promptShortcut("Esc", "列表"), scroll
		}
		primary := []string{cancel, clear}
		if p.currentHost() != nil {
			lock := promptShortcut("Enter", "锁定筛选")
			if width < 40 {
				lock = promptShortcut("↵", "锁定")
			}
			primary = append([]string{lock}, primary...)
		}
		return fitPromptActions(width, primary...), fitPromptActions(secondaryWidth, navigation, help, toggle)
	}

	add := promptShortcut("n", "新增")
	if len(p.hosts) == 0 {
		return fitPromptActions(width, promptShortcut("n", "新增主机"), help, exit), ""
	}
	if p.currentHost() == nil {
		return fitPromptActions(width, clear, add, help), fitPromptActions(secondaryWidth, promptShortcut("/", "搜索"), exit)
	}
	connect := promptShortcut("Enter", " 连接")
	if width < 36 {
		connect = promptShortcut("↵", "连接")
	}
	edit := promptShortcut("e", "编辑")
	primary := fitPromptActions(width, connect, edit, add, help)
	if p.detailFocus {
		back := promptShortcut("v/Esc", "列表")
		return primary, fitPromptActions(secondaryWidth, back, toggle, scroll, page)
	}
	detail := promptShortcut("v", "详情")
	reorder := promptShortcut("PgUp/Dn", "调序")
	del := promptShortcut("F6", "删除")
	if width >= 56 {
		primary = fitPromptActions(width, connect, edit, add, detail, toggle, promptShortcut("/", "搜索"), help, exit)
		if p.notice == "" {
			return primary, ""
		}
		return primary, fitPromptActions(secondaryWidth, reorder, del, selectHost, page)
	}
	return primary, fitPromptActions(secondaryWidth, detail, selectHost, page, exit, reorder, del)
}

func (p *sshPrompt) View() tea.View {
	if p.quit || (p.selected != nil && p.connection == nil) {
		return tea.NewView("")
	}
	if p.pickingQuestions() {
		return p.questionPickerView()
	}
	if p.editor != nil {
		view := p.editorView()
		if p.connection != nil {
			view.Content = p.connectionView(view.Content, max(1, p.width), max(1, p.height))
		}
		return view
	}
	width, height := max(1, p.width), max(1, p.height)
	title, status := p.promptHeading(width), p.promptStatus()
	secondaryWidth := width
	if p.framed() && status != "" {
		secondaryWidth -= ansi.StringWidth(status) + 2
	}
	primary, secondary := p.promptActions(width, secondaryWidth)
	body := p.promptBody(p.bodyWidth(), p.pageSize())
	lines := make([]string, 0, height)
	if p.framed() {
		lines = append(lines, title)
		lines = append(lines, p.promptPanelFrame(body, width)...)
		if !p.showShortcuts {
			position := fmt.Sprintf("%d/%d", min(p.cursor+1, len(p.visible)), len(p.visible))
			if len(p.visible) != len(p.hosts) {
				position += fmt.Sprintf("  共 %d 台", len(p.hosts))
			}
			if ansi.StringWidth(primary)+ansi.StringWidth(position)+2 <= width {
				primary = promptLineWithStatus(primary, position, width)
			} else {
				secondary = promptLineWithStatus(secondary, position, secondaryWidth)
			}
		}
		lines = append(lines, promptStatusLine(secondary, status, width), primary)
	} else {
		search := p.searchLine(width)
		// Keep the active task and its main action visible in short terminals.
		switch {
		case p.showShortcuts:
			lines = append(lines, body[0], primary, body[2])
		case p.search:
			lines = append(lines, search, primary, body[2], secondary, title)
		case p.detailFocus:
			lines = append(lines, body[0], body[1], secondary, body[2], primary, search)
		default:
			lines = append(lines, body[2], primary, search, secondary, title, body[0])
		}
		if status != "" && height >= 3 {
			lines = lines[:min(len(lines), height-1)]
			lines = append(lines, promptStatusLine("", status, width))
		}
	}
	lines = lines[:min(len(lines), height)]
	for i := range lines {
		lines[i] = promptSurfaceLine(lines[i], width, height >= promptChromeRows+1 && i == height-1)
	}
	content := strings.Join(lines, "\n")
	if p.connection != nil {
		content = p.connectionView(content, width, height)
	} else if p.deleteDialog != nil {
		content = p.deleteDialogView(content)
	}
	view := tea.NewView(content)
	view.AltScreen = true
	view.MouseMode = promptMouseMode()
	return view
}

func promptOverlay(background string, panel []string, width, height, panelWidth int) string {
	lines := strings.Split(background, "\n")
	for len(lines) < height {
		lines = append(lines, strings.Repeat(" ", width))
	}
	top, left := (height-len(panel))/2, (width-panelWidth)/2
	for i, row := range panel {
		line := fitPromptText(lines[top+i], width)
		before := fitPromptText(ansi.Cut(line, 0, left), left)
		right := width - left - panelWidth
		after := ansi.Cut(line, width-right, width)
		// A wide glyph straddling the right edge belongs to neither side.
		if ansi.StringWidth(after) > right {
			after = ansi.Cut(line, width-right+1, width)
		}
		lines[top+i] = before + row + strings.Repeat(" ", max(0, right-ansi.StringWidth(after))) + after
	}
	return strings.Join(lines[:height], "\n")
}
