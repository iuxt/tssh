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
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	promptAccent   = "1;36"
	promptMuted    = "2"
	promptActive   = "1;30;46"
	promptPanelGap = 3
)

func promptColor(code, value string) string {
	if value == "" {
		return ""
	}
	return "\033[" + code + "m" + value + "\033[0m"
}

func promptPanelTitle(value, position string, width int, focused bool) string {
	label := "○ " + value
	if focused {
		label = promptColor(promptAccent, "● "+value)
	}
	return promptLineWithStatus(label, position, width)
}

func promptShortcut(key, label string) string {
	return promptColor("1", key) + promptColor(promptMuted, " "+label)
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

func promptHostColumns(name, address, groups string, width int) string {
	if width < 30 {
		return fitPromptText(truncatePromptMiddle(name, width), width)
	}
	groupWidth := 0
	if width >= 48 {
		groupWidth = width / 5
		width -= groupWidth + 2
	}
	addressWidth := max(16, (width-2)*2/5)
	nameWidth := width - addressWidth - 2
	groupColumn := ""
	if groupWidth > 0 {
		groupColumn = "  " + fitPromptText(groups, groupWidth)
	}
	return fitPromptText(truncatePromptMiddle(name, nameWidth), nameWidth) + "  " +
		fitPromptText(truncatePromptMiddle(address, addressWidth), addressWidth) + groupColumn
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
		label := entry.key
		if entry.source != "" {
			label += "（" + entry.source + "）"
		}
		labelWidth = max(labelWidth, min(ansi.StringWidth(label), width/2))
	}
	for _, entry := range entries {
		label := entry.key
		if entry.source != "" {
			label += "（" + entry.source + "）"
		}
		// Keep short values in aligned columns; long and multiline values still
		// wrap in full beneath their labels so scrolling can reach every byte.
		if width >= 40 && ansi.StringWidth(label) <= labelWidth && !strings.Contains(entry.value, "\n") &&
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

func (p *sshPrompt) panelWidths() (int, int) {
	width := max(1, p.width)
	if width < 76 {
		return width, 0
	}
	left := (width - promptPanelGap) * 55 / 100
	return left, width - left - promptPanelGap
}

func (p *sshPrompt) detailLines() []string {
	host := p.currentHost()
	if p.detailCache == nil {
		p.detailCache = make(map[*sshHost][]promptConfigEntry)
	}
	entries, ok := p.detailCache[host]
	if !ok {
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
		width = max(1, p.width)
	}
	return promptDetails(entries, width)
}

func promptHelp(width int) []string {
	entries := []string{
		"确认连接  ↑↓ 选择主机，Enter 连接（搜索时先锁定关键词，再按一次连接）",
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
		"切换面板  v / V 切换左右面板；亮色 ● 标题表示当前操作区域，另一侧显示 ○；窄屏时切换列表 / 详情页",
		"全部配置  a / A 切换已配置项 / 全部配置；默认只显示已配置项",
		"滚动详情  切到详情后，↑↓ 滚动、←→ / PageUp / PageDown 翻页、Home / End 首尾，Esc 返回",
		"配置来源  配置 / 扩展配置表示已填写的值；全部配置还包含程序默认值和未设置的字段",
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

func (p *sshPrompt) promptHeading(width int) string {
	title := promptColor(promptActive, " tssh ") + promptColor("1", "  主机连接")
	if width >= 56 {
		title += promptColor(promptMuted, "  v"+kTsshVersion)
	}
	count := fmt.Sprintf("%d 台主机", len(p.hosts))
	if len(p.visible) != len(p.hosts) {
		count = fmt.Sprintf("%d / %d 台主机", len(p.visible), len(p.hosts))
	}
	return promptLineWithStatus(title, count, width)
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
		return key + "搜索别名、地址或分组标签"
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

func (p *sshPrompt) promptStatus(width int) string {
	if p.notice != "" {
		return p.notice
	}
	if p.search && p.keywords != "" {
		return promptColor(promptMuted, "已锁定  "+p.keywords)
	}
	return promptColor(promptMuted, strings.Repeat("─", width))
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
	columns := promptHostColumns(host.Alias, host.Host, host.GroupLabels, width-3)
	if index != p.cursor {
		return "   " + columns
	}
	if p.detailFocus {
		return promptColor("1", fitPromptText(promptSelectedIcon, 2)+" "+columns)
	}
	return promptColor(promptActive, fitPromptText(promptCursorIcon, 2)+" "+columns)
}

func (p *sshPrompt) promptTarget(width int) string {
	host := p.currentHost()
	if host == nil {
		return ""
	}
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
	target := net.JoinHostPort(address, port)
	if host.User != "" {
		target = host.User + "@" + target
	}
	label := "目标  "
	if width < 16 {
		label = ""
	}
	return promptColor(promptMuted, label) + promptColor("1", truncatePromptMiddle(target, width-ansi.StringWidth(label)))
}

func (p *sshPrompt) promptBody(width, rows int) []string {
	if p.showShortcuts {
		help := promptHelp(width)
		start := min(p.helpOffset, max(0, len(help)-rows))
		end := min(start+rows, len(help))
		lines := []string{
			promptPanelTitle("快捷键说明", fmt.Sprintf("%d–%d / %d", start+1, end, len(help)), width, true),
			"",
		}
		lines = append(lines, help[start:end]...)
		return append(lines, make([]string, rows-end+start)...)
	}

	left, right := p.panelWidths()
	showList := right > 0 || !p.detailFocus
	if !showList {
		right = width
	}
	join := func(list, details string) string {
		if !showList {
			return details
		}
		if right == 0 {
			return list
		}
		return fitPromptText(list, left) + promptColor(promptMuted, " │ ") + fitPromptText(details, right)
	}

	var listTitle, listHeading, detailTitle, detailTarget string
	listStart := p.cursor / rows * rows
	if showList {
		page := ""
		if len(p.visible) > rows {
			page = fmt.Sprintf("%d / %d 页", p.cursor/rows+1, (len(p.visible)+rows-1)/rows)
		}
		listTitle = promptPanelTitle("主机列表", page, left, !p.detailFocus)
		listHeading = promptColor(promptMuted, "   "+promptHostColumns("主机名称", "地址", "分组标签", left-3))
	}
	var details []string
	detailStart := 0
	if right > 0 {
		details = p.detailLines()
		detailStart = min(p.detailOffset, max(0, len(details)-rows))
		title, position := "连接详情", ""
		if p.currentHost() != nil {
			title += " · 已配置"
			if p.showAllConfig {
				title = "连接详情 · 全部"
			}
			if len(details) > rows {
				position = fmt.Sprintf("%d–%d / %d", detailStart+1, min(detailStart+rows, len(details)), len(details))
			}
		}
		detailTitle = promptPanelTitle(title, position, right, p.detailFocus)
		detailTarget = p.promptTarget(right)
	}
	lines := []string{join(listTitle, detailTitle), join(listHeading, detailTarget)}
	for row := 0; row < rows; row++ {
		var list, detail string
		if showList {
			list = p.promptHostRow(listStart+row, left)
		}
		if detailStart+row < len(details) {
			detail = details[detailStart+row]
		}
		lines = append(lines, join(list, detail))
	}
	return lines
}

func fitPromptActions(width int, actions ...string) string {
	var line string
	for _, action := range actions {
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

func (p *sshPrompt) promptActions(width int) (string, string) {
	help := promptShortcut("?", "帮助")
	exit := promptShortcut("q", "退出")
	selectHost := promptShortcut("↑↓", "选择")
	scroll := promptShortcut("↑↓", "滚动")
	page := promptShortcut("←→", "翻页")
	clear := promptShortcut("Ctrl+E", "清空")
	back := promptShortcut("Esc", "列表")
	if p.showShortcuts {
		return fitPromptActions(width, promptShortcut("Esc", "返回"), scroll, page), ""
	}
	if p.search {
		cancel := promptShortcut("Esc", "取消")
		navigation := selectHost
		if p.detailFocus {
			cancel, navigation = back, scroll
		}
		primary := []string{cancel, clear}
		if p.currentHost() != nil {
			lock := promptShortcut("Enter", "锁定筛选")
			if width < 40 {
				lock = promptShortcut("↵", "锁定")
			}
			primary = append([]string{lock}, primary...)
		}
		return fitPromptActions(width, primary...), fitPromptActions(width, navigation, help)
	}

	add := promptShortcut("n", "新增")
	if len(p.hosts) == 0 {
		return fitPromptActions(width, promptShortcut("n", "新增主机"), help, exit), ""
	}
	if p.currentHost() == nil {
		return fitPromptActions(width, clear, add, help), fitPromptActions(width, promptShortcut("/", "搜索"), exit)
	}
	connect := promptColor(promptActive, " Enter ") + " 连接"
	if width < 36 {
		connect = promptShortcut("↵", "连接")
	}
	edit := promptShortcut("e", "编辑")
	primary := fitPromptActions(width, connect, add, edit, help)
	all := promptShortcut("a", "全部")
	if p.showAllConfig {
		all = promptShortcut("a", "已配置")
	}
	if p.detailFocus {
		return primary, fitPromptActions(width, back, all, scroll, page)
	}
	detail := promptShortcut("v", "详情")
	reorder := promptShortcut("PgUp/Dn", "调序")
	del := promptShortcut("F6", "删除")
	return primary, fitPromptActions(width, detail, selectHost, page, exit, reorder, del)
}

func (p *sshPrompt) View() tea.View {
	if p.quit || p.selected != nil {
		return tea.NewView("")
	}
	if p.editor != nil {
		return p.editorView()
	}
	width, height := max(1, p.width), max(1, p.height)
	title, search, status := p.promptHeading(width), p.searchLine(width), p.promptStatus(width)
	primary, secondary := p.promptActions(width)
	body := p.promptBody(width, p.pageSize())
	lines := make([]string, 0, height)
	if height >= promptChromeRows+1 {
		lines = append(lines, title, search, status)
		lines = append(lines, body...)
		lines = append(lines, primary, secondary)
	} else {
		// Keep the active task and its main action visible in short terminals.
		switch {
		case p.showShortcuts:
			lines = append(lines, body[0], primary, body[2])
		case p.search:
			lines = append(lines, search, primary, body[2], secondary, status, title)
		case p.detailFocus:
			lines = append(lines, body[0], body[1], secondary, body[2], primary, status, search)
		default:
			lines = append(lines, body[2], primary, search, secondary, status, title, body[0])
		}
	}
	lines = lines[:min(len(lines), height)]
	for i := range lines {
		lines[i] = fitPromptText(lines[i], width)
	}
	content := strings.Join(lines, "\n")
	if p.deleteDialog != nil {
		content = p.deleteDialogView(content)
	}
	view := tea.NewView(content)
	view.AltScreen = true
	view.MouseMode = promptMouseMode()
	return view
}
