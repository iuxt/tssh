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
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func promptTestHosts() []*sshHost {
	return []*sshHost{
		{Alias: "开发环境", Host: "dev.example.com", User: "root", Port: "22", GroupLabels: "开发 华东"},
		{Alias: "数据库", Host: "db.example.com", User: "admin", Port: "2222", GroupLabels: "生产 华东"},
		{Alias: "production-europe-primary", Host: "192.168.100.22", GroupLabels: "生产 欧洲"},
	}
}

func pressPrompt(p *sshPrompt, key string) tea.Cmd {
	msg := tea.KeyPressMsg{}
	switch key {
	case "f2":
		msg.Code = tea.KeyF2
	case "f3":
		msg.Code = tea.KeyF3
	case "f5":
		msg.Code = tea.KeyF5
	case "f7":
		msg.Code = tea.KeyF7
	case "f6":
		msg.Code = tea.KeyF6
	case "delete":
		msg.Code = tea.KeyDelete
	case "space":
		msg.Code = tea.KeySpace
		msg.Text = " "
	case "pgdown":
		msg.Code = tea.KeyPgDown
	case "pgup":
		msg.Code = tea.KeyPgUp
	case "enter":
		msg.Code = tea.KeyEnter
	case "tab":
		msg.Code = tea.KeyTab
	case "esc":
		msg.Code = tea.KeyEscape
	case "backspace":
		msg.Code = tea.KeyBackspace
	case "up":
		msg.Code = tea.KeyUp
	case "down":
		msg.Code = tea.KeyDown
	case "right":
		msg.Code = tea.KeyRight
	case "left":
		msg.Code = tea.KeyLeft
	case "end":
		msg.Code = tea.KeyEnd
	case "home":
		msg.Code = tea.KeyHome
	default:
		if strings.HasPrefix(key, "ctrl+") {
			msg.Code = []rune(key)[5]
			msg.Mod = tea.ModCtrl
		} else {
			msg.Text = key
			msg.Code = []rune(key)[0]
		}
	}
	_, cmd := p.Update(msg)
	return cmd
}

func TestPromptDetailCacheBounded(t *testing.T) {
	hosts := make([]*sshHost, maxCachedHostDetails+2)
	for i := range hosts {
		hosts[i] = &sshHost{Alias: fmt.Sprintf("host-%d", i)}
	}
	p := newSSHPrompt(hosts, "")
	for i, host := range hosts {
		p.cursor = i
		require.Contains(t, strings.Join(p.detailLines(), "\n"), host.Alias)
		require.LessOrEqual(t, len(p.detailCache), maxCachedHostDetails)
	}
	p.cursor = 0
	require.Contains(t, strings.Join(p.detailLines(), "\n"), hosts[0].Alias)
}

func TestPromptOnlyConfirmsWithEnter(t *testing.T) {
	p := newSSHPrompt(promptTestHosts(), "")
	for _, key := range []string{"p", "P", "t", "T", "w", "W", "ctrl+p", "ctrl+t", "ctrl+w"} {
		assert.Nil(t, pressPrompt(p, key))
		assert.Nil(t, p.selected)
	}
	pressPrompt(p, "/")
	assert.Nil(t, pressPrompt(p, "enter"))
	assert.Nil(t, p.selected)
	assert.False(t, p.search)
	assert.NotNil(t, pressPrompt(p, "enter"))
	assert.Equal(t, "开发环境", p.selected.Alias)
}

func TestPromptChineseSearchAndLockedKeywords(t *testing.T) {
	p := newSSHPrompt(promptTestHosts(), "生产")
	require.Len(t, p.visible, 2)
	pressPrompt(p, "/")
	pressPrompt(p, "华东")
	require.Len(t, p.visible, 1)
	assert.Equal(t, "数据库", p.currentHost().Alias)
	pressPrompt(p, "enter")
	assert.Equal(t, "生产 华东", p.keywords)
	pressPrompt(p, "/")
	pressPrompt(p, "不存在")
	assert.Empty(t, p.visible)
	assert.Nil(t, pressPrompt(p, "enter"))
	assert.True(t, p.search)
	pressPrompt(p, "esc")
	require.Len(t, p.visible, 1)
	assert.Equal(t, "生产 华东", p.keywords)
	pressPrompt(p, "ctrl+e")
	assert.Len(t, p.visible, 3)
	assert.Empty(t, p.keywords)
}

func TestPromptSearchEditingAndPaste(t *testing.T) {
	p := newSSHPrompt(promptTestHosts(), "")
	pressPrompt(p, "/")
	pressPrompt(p, "数据酷")
	pressPrompt(p, "backspace")
	assert.Equal(t, "数据", p.query)
	pressPrompt(p, "库")
	require.Len(t, p.visible, 1)
	pressPrompt(p, "ctrl+e")
	pressPrompt(p, "/")
	p.Update(tea.PasteMsg{Content: "生产\n华东\x00"})
	assert.Equal(t, "生产 华东", p.query)
	require.Len(t, p.visible, 1)
	assert.Nil(t, p.selected)
	pressPrompt(p, "q")
	assert.False(t, p.quit, "q must be entered as a search keyword")
	assert.NotNil(t, pressPrompt(p, "ctrl+q"))
	assert.True(t, p.quit)
}

func TestPromptSearchKeepsSelectedHost(t *testing.T) {
	p := newSSHPrompt(promptTestHosts(), "")
	pressPrompt(p, "end")
	selected := p.currentHost()
	pressPrompt(p, "/")
	assert.Same(t, selected, p.currentHost())
	pressPrompt(p, "生产")
	assert.Same(t, selected, p.currentHost())
	pressPrompt(p, "enter")
	assert.Same(t, selected, p.currentHost())
	pressPrompt(p, "ctrl+e")
	assert.Same(t, selected, p.currentHost())
}

func TestPromptListShowsConfiguredDetailsWithoutChangingFocus(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: api, host: 10.0.1.2, user: deploy, port: 2222, tags: [生产, API], proxy_jump: \"gate,edge\", server_alive_interval: 30, identity_files: [~/.ssh/key], remote_command: uptime}\n  - {name: gate, host: 10.0.0.1}\n")
	for _, width := range []int{80, 110} {
		p.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		view := p.View().Content
		assert.Contains(t, view, "48;2;166;209;137m")
		plain := ansi.Strip(view)
		for _, text := range []string{"连接详情 · 已配置", "deploy@10.0.1.2:2222", "生产 API", "~/.ssh/key", "ProxyJump（配置）", "gate,edge", "ServerAliveInterval（配置）", "RemoteCommand（配置）", "uptime", "1/2", "a 全部配置"} {
			assert.Contains(t, plain, text)
		}
		assert.NotContains(t, plain, "（默认）")
		pressPrompt(p, "a")
		assert.False(t, p.detailFocus)
		all := ansi.Strip(p.View().Content)
		for _, text := range []string{"连接详情 · 全部", "ProxyCommand（默认）", "未设置", "a 仅已配置"} {
			assert.Contains(t, all, text)
		}
		pressPrompt(p, "v")
		pressPrompt(p, "end")
		assert.Positive(t, p.detailOffset)
		pressPrompt(p, "esc")
		pressPrompt(p, "a")
		assert.Zero(t, p.detailOffset)
		assert.Equal(t, plain, ansi.Strip(p.View().Content))
	}
	pressPrompt(p, "down")
	plain := ansi.Strip(p.View().Content)
	assert.Contains(t, plain, "2/2")
	assert.NotContains(t, plain, "gate,edge")
	pressPrompt(p, "/")
	assert.Contains(t, ansi.Strip(p.View().Content), "F3 全部配置")
	pressPrompt(p, "f3")
	assert.Contains(t, ansi.Strip(p.View().Content), "Port（默认）")
	assert.Contains(t, ansi.Strip(p.View().Content), "F3 仅已配置")
}

func TestPromptHomeActionsFollowState(t *testing.T) {
	p := newSSHPrompt(promptTestHosts(), "")
	p.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	view := func() string { return ansi.Strip(p.View().Content) }
	assert.Contains(t, view(), "Enter  连接")
	assert.Contains(t, view(), "v 详情")
	pressPrompt(p, "down")
	pressPrompt(p, "v")
	assert.Contains(t, view(), "admin@db.example.com:2222")
	assert.Contains(t, view(), "v/Esc 列表")
	pressPrompt(p, "/")
	pressPrompt(p, "f2")
	assert.Contains(t, view(), "Esc 列表")
	assert.NotContains(t, view(), "v/Esc 列表")
	pressPrompt(p, "esc")
	assert.Contains(t, view(), "Enter 锁定筛选")
	assert.NotContains(t, view(), "Enter  连接")
	pressPrompt(p, strings.Repeat("生产环境", 20)+"测试")
	assert.Contains(t, view(), "测试▏")
	assert.NotContains(t, view(), "锁定筛选")
	assert.Contains(t, view(), "Ctrl+E 清空")
	p.Update(tea.WindowSizeMsg{Width: 18, Height: 4})
	assert.Contains(t, view(), "测试▏")
	pressPrompt(p, "ctrl+e")
	assert.Contains(t, view(), "开发环境")
	assert.Contains(t, view(), "↵ 连接")
}

func TestPromptStatusRightAligned(t *testing.T) {
	p := newSSHPrompt(promptTestHosts(), "")
	for _, notice := range []string{"已保存：开发环境", "已取消，配置未保存", "已删除：数据库", "已保存主机顺序：开发环境", "打开配置失败：只读"} {
		p.notice = notice
		lines := strings.Split(ansi.Strip(p.View().Content), "\n")
		status := lines[len(lines)-2]
		assert.True(t, strings.HasPrefix(status, "PgUp/Dn 调序"), status)
		assert.True(t, strings.HasSuffix(status, notice), status)
		assert.True(t, strings.HasSuffix(lines[len(lines)-1], "1/3"))
	}

	p.Update(tea.WindowSizeMsg{Width: 16, Height: 10})
	lines := strings.Split(ansi.Strip(p.View().Content), "\n")
	assert.Equal(t, " 打开配置失败：…", lines[len(lines)-2])

	p.Update(tea.WindowSizeMsg{Width: 40, Height: 4})
	lines = strings.Split(ansi.Strip(p.View().Content), "\n")
	assert.True(t, strings.HasSuffix(lines[3], p.notice))

	p = newSSHPrompt(promptTestHosts(), "生产")
	pressPrompt(p, "/")
	lines = strings.Split(ansi.Strip(p.View().Content), "\n")
	assert.True(t, strings.HasSuffix(lines[len(lines)-2], "已锁定  生产"))
}

func TestPromptNavigationAndResize(t *testing.T) {
	hosts := make([]*sshHost, 40)
	for i := range hosts {
		hosts[i] = &sshHost{Alias: fmt.Sprintf("主机%02d", i), GroupLabels: "生产 华东"}
	}
	p := newSSHPrompt(hosts, "")
	p.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	assert.Equal(t, 17, p.pageSize())
	pressPrompt(p, "right")
	assert.Equal(t, 17, p.cursor)
	pressPrompt(p, "G")
	assert.Equal(t, 39, p.cursor)
	pressPrompt(p, "down")
	assert.Equal(t, 39, p.cursor)
	p.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	assert.Equal(t, 39, p.cursor)
	assert.Contains(t, ansi.Strip(p.View().Content), "主机39")
	pressPrompt(p, "home")
	pressPrompt(p, "up")
	assert.Equal(t, 0, p.cursor)
}

func TestPromptLabeledHostsStayFlat(t *testing.T) {
	p := newSSHPrompt(promptTestHosts(), "")
	p.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	plain := ansi.Strip(p.View().Content)
	assert.NotContains(t, p.promptBody(60, p.pageSize())[1], "分组标签")
	for _, host := range promptTestHosts() {
		assert.Equal(t, 1, strings.Count(plain, host.Alias))
		assert.NotContains(t, plain, host.GroupLabels)
	}
	assert.NotContains(t, plain, "[+]")
	assert.NotContains(t, plain, "[-]")
	assert.NotContains(t, plain, "折叠")
	pressPrompt(p, "space")
	assert.Equal(t, "开发环境", p.currentHost().Alias)
	assert.NotNil(t, pressPrompt(p, "enter"))
	assert.Equal(t, "开发环境", p.selected.Alias)
}

func TestPromptHeaderVersion(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: 开发环境, host: dev.example.com}\n")
	header := func() string {
		t.Helper()
		line, _, _ := strings.Cut(ansi.Strip(p.View().Content), "\n")
		require.Equal(t, p.width, ansi.StringWidth(line))
		require.True(t, strings.HasSuffix(line, "  v"+kTsshVersion+" "), line)
		return line
	}
	p.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	require.Contains(t, header(), "config  v")
	pressPrompt(p, "?")
	require.Contains(t, header(), "帮助")
	pressPrompt(p, "esc")
	pressPrompt(p, "/")
	pressPrompt(p, strings.Repeat("生产环境", 20)+"测试")
	for _, width := range []int{120, 40, 24 + len(promptVersion), 14 + len(promptVersion)} {
		p.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		require.Contains(t, header(), "测试▏")
	}
	p.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	pressPrompt(p, "esc")
	pressPrompt(p, "e")
	require.Contains(t, header(), "config  v")
	pressPrompt(p, "f5")
	pressPrompt(p, "enter")
	require.Contains(t, header(), "规则")
}

func TestPromptPanelBorders(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: 开发环境, host: dev.example.com}\n")
	checkPlain := func(split bool, bottom int) {
		t.Helper()
		lines := strings.Split(ansi.Strip(p.View().Content), "\n")
		require.Len(t, lines, p.height)
		top, base := lines[1], lines[bottom]
		require.True(t, strings.HasPrefix(top, "┌─") && strings.HasSuffix(top, "─┐"), top)
		require.True(t, strings.HasPrefix(base, "└─") && strings.HasSuffix(base, "─┘"), base)
		left, _, hasJoint := strings.Cut(top, "┬")
		require.Equal(t, split, hasJoint)
		require.Equal(t, strings.NewReplacer("┌", "└", "┬", "┴", "┐", "┘").Replace(top), base)
		for _, line := range lines[2:bottom] {
			require.Equal(t, p.width, ansi.StringWidth(line))
			require.True(t, strings.HasPrefix(line, "│") && strings.HasSuffix(line, "│"), line)
			if split {
				col := ansi.StringWidth(left)
				require.Equal(t, "│", ansi.Cut(line, col, col+1))
			}
		}
	}
	checkFocus := func(detail bool) {
		t.Helper()
		if p.width < 76 {
			checkPlain(false, 21)
			return
		}
		lines := strings.Split(p.View().Content, "\n")
		require.Len(t, lines, p.height)
		left, _ := p.panelWidths()
		col := left + 2
		top, base, sides := "┏━┱─┐", "┗━┹─┘", "┃┃│"
		if detail {
			top, base, sides = "┌─┲━┓", "└─┺━┛", "│┃┃"
		}
		checkEdge := func(row, pattern string) {
			t.Helper()
			r := []rune(pattern)
			want := string(r[0]) + strings.Repeat(string(r[1]), col-1) + string(r[2]) +
				strings.Repeat(string(r[3]), p.width-col-2) + string(r[4])
			require.Equal(t, want, ansi.Strip(row))
			require.Contains(t, row, "\033["+promptAccent+"m")
			require.Contains(t, row, "\033["+promptRule+"m")
		}
		checkEdge(lines[1], top)
		checkEdge(lines[21], base)
		for _, row := range lines[2:21] {
			plain := ansi.Strip(row)
			require.Equal(t, p.width, ansi.StringWidth(plain))
			require.Equal(t, sides, ansi.Cut(plain, 0, 1)+ansi.Cut(plain, col, col+1)+ansi.Cut(plain, p.width-1, p.width))
			require.Contains(t, row, "\033["+promptAccent+"m┃")
			require.Contains(t, row, "\033["+promptAccent+"m ┃ ")
			require.Contains(t, row, "\033["+promptRule+"m│")
		}
	}
	for _, width := range []int{40, 72, 76, 81, 110} {
		p.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		header := strings.Split(p.View().Content, "\n")[0]
		checkFocus(false)
		pressPrompt(p, "v")
		require.Equal(t, header, strings.Split(p.View().Content, "\n")[0])
		checkFocus(true)
		pressPrompt(p, "esc")
		pressPrompt(p, "?")
		checkPlain(false, 21)
		pressPrompt(p, "esc")
		pressPrompt(p, "e")
		checkPlain(width >= 72, 19)
		pressPrompt(p, "esc")
	}
}

func TestPromptResponsiveChineseLayout(t *testing.T) {
	for _, size := range [][2]int{{120, 30}, {100, 24}, {80, 24}, {60, 16}, {40, 12}, {20, 8}, {8, 4}, {1, 1}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			p := newSSHPrompt(promptTestHosts(), "")
			p.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			for _, help := range []bool{false, true} {
				p.showShortcuts = help
				view := p.View()
				assert.True(t, view.AltScreen)
				lines := strings.Split(view.Content, "\n")
				assert.LessOrEqual(t, len(lines), size[1])
				for _, line := range lines {
					assert.Equal(t, size[0], ansi.StringWidth(line))
				}
			}
			p.showShortcuts = false
			plain := ansi.Strip(p.View().Content)
			if size[0] >= 76 {
				assert.Contains(t, plain, "连接详情")
				assert.Contains(t, plain, "root")
			}
			if size[0] >= 40 {
				assert.Contains(t, plain, "开发环境")
			}
			assert.NotContains(t, plain, "SSH Details")
		})
	}
}

func TestPromptEmptyAndHelpStates(t *testing.T) {
	p := newSSHPrompt(nil, "")
	assert.Contains(t, ansi.Strip(p.View().Content), "暂无可用主机")
	assert.Nil(t, pressPrompt(p, "enter"))
	p = newSSHPrompt(promptTestHosts(), "missing")
	assert.Contains(t, ansi.Strip(p.View().Content), "未找到匹配的主机")
	assert.Nil(t, pressPrompt(p, "enter"))
	pressPrompt(p, "ctrl+e")
	pressPrompt(p, "?")
	assert.Contains(t, ansi.Strip(p.View().Content), "快捷键说明")
	assert.Nil(t, pressPrompt(p, "enter"), "help must not start a connection")
	pressPrompt(p, "end")
	assert.Contains(t, ansi.Strip(p.View().Content), "关闭帮助")
	assert.Equal(t, "开发环境", p.currentHost().Alias)
	pressPrompt(p, "esc")
	assert.False(t, p.showShortcuts)
}

func TestPromptHostColumnsStayAligned(t *testing.T) {
	for _, width := range []int{38, 50, 70} {
		for _, host := range promptTestHosts() {
			row := promptHostColumns(host.Alias, host.Host, width)
			assert.Equal(t, width, ansi.StringWidth(row))
			assert.Contains(t, row, host.Host)
			if width >= 50 {
				assert.Contains(t, row, host.Alias)
			}
		}
	}
	first := truncatePromptMiddle("production-europe-primary", 15)
	second := truncatePromptMiddle("production-europe-backup", 15)
	assert.NotEqual(t, first, second)
	assert.Contains(t, first, "…")
}

func TestConsoleChineseAndResize(t *testing.T) {
	m := initMenuModel(60, 80)
	m.items = []*menuItem{{key: ".", label: getText("console/terminate")}}
	assert.Contains(t, ansi.Strip(m.View().Content), "会话控制台")
	assert.Contains(t, ansi.Strip(m.View().Content), "断开当前 SSH 会话")
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 20})
	assert.Equal(t, 30, m.menuWidth)
	assert.Len(t, m.items, 1)
	assert.NotPanics(t, func() { initMenuModel(0, 0).View() })
}

func TestPromptHelpPreservesSearch(t *testing.T) {
	p := newSSHPrompt(promptTestHosts(), "")
	pressPrompt(p, "/")
	pressPrompt(p, "华东")
	pressPrompt(p, "?")
	pressPrompt(p, "esc")
	assert.False(t, p.showShortcuts)
	assert.True(t, p.search)
	assert.Equal(t, "华东", p.query)
	pressPrompt(p, "esc")
	assert.False(t, p.search)
	assert.Len(t, p.visible, 3)
}

func TestPromptDetailsScrolling(t *testing.T) {
	p := newSSHPrompt(promptTestHosts(), "")
	p.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	pressPrompt(p, "f3")
	lines := p.detailLines()
	require.Greater(t, len(lines), p.pageSize())
	pressPrompt(p, "v")
	assert.True(t, p.detailFocus)
	assert.Contains(t, ansi.Strip(p.View().Content), "v/Esc 列表")
	pressPrompt(p, "right")
	assert.Equal(t, p.pageSize(), p.detailOffset)
	assert.Equal(t, "开发环境", p.currentHost().Alias)
	pressPrompt(p, "end")
	assert.Equal(t, len(lines)-p.pageSize(), p.detailOffset)
	assert.Contains(t, ansi.Strip(p.View().Content), ansi.Strip(lines[len(lines)-1]))
	pressPrompt(p, "down")
	assert.Equal(t, len(lines)-p.pageSize(), p.detailOffset)
	pressPrompt(p, "home")
	assert.Zero(t, p.detailOffset)
	pressPrompt(p, "esc")
	pressPrompt(p, "down")
	assert.Equal(t, "数据库", p.currentHost().Alias)
	assert.Zero(t, p.detailOffset)
	pressPrompt(p, "v")
	pressPrompt(p, "end")
	p.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	narrow := p.View().Content
	assert.Contains(t, ansi.Strip(narrow), "连接详情")
	for _, line := range strings.Split(narrow, "\n") {
		assert.Equal(t, 40, ansi.StringWidth(line))
	}
	pressPrompt(p, "home")
	assert.Contains(t, ansi.Strip(p.View().Content), "数据库")
	pressPrompt(p, "v")
	assert.False(t, p.detailFocus)
	assert.Contains(t, ansi.Strip(p.View().Content), "v 详情")
	assert.Contains(t, ansi.Strip(p.View().Content), "主机名称")
}

func TestPromptConfiguredDetailsAndToggle(t *testing.T) {
	main, err := parseConfig([]byte("version: 1\ndefaults: {user: deploy, port: 22, transfer: {zmodem: false}}\nhosts: [{name: 开发环境, host: dev.example.com, password: secret-value}]"))
	require.NoError(t, err)
	for _, width := range []int{100, 40} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			p := newSSHPrompt(promptTestHosts(), "")
			p.config = &tsshConfig{config: main}
			p.Update(tea.WindowSizeMsg{Width: width, Height: 24})
			pressPrompt(p, "f2")
			configured := ansi.Strip(strings.Join(p.detailLines(), "\n"))
			assert.Contains(t, configured, "主机别名")
			assert.Contains(t, configured, "Port（全局）")
			assert.Contains(t, configured, "User（全局）")
			assert.Contains(t, configured, "EnableZmodem（全局）")
			assert.Contains(t, configured, "Password（配置）")
			assert.NotContains(t, configured, "secret-value")
			assert.NotContains(t, configured, "默认")
			assert.NotContains(t, configured, "未设置")
			assert.Contains(t, ansi.Strip(p.View().Content), "a 全部")

			pressPrompt(p, "f3")
			all := ansi.Strip(strings.Join(p.detailLines(), "\n"))
			assert.Contains(t, all, "默认")
			assert.Contains(t, all, "未设置")
			pressPrompt(p, "end")
			require.Positive(t, p.detailOffset)
			pressPrompt(p, "f3")
			assert.Zero(t, p.detailOffset)
			assert.Equal(t, configured, ansi.Strip(strings.Join(p.detailLines(), "\n")))

			pressPrompt(p, "esc")
			pressPrompt(p, "down")
			assert.NotContains(t, ansi.Strip(strings.Join(p.detailLines(), "\n")), "默认")
			pressPrompt(p, "/")
			pressPrompt(p, "华东")
			pressPrompt(p, "f3")
			assert.True(t, p.showAllConfig)
			assert.True(t, p.search)
			assert.Equal(t, "华东", p.query)
			pressPrompt(p, "?")
			pressPrompt(p, "f3")
			assert.True(t, p.showAllConfig, "help must not toggle config visibility")
		})
	}
}

func TestPromptDetailsNeverTruncateValues(t *testing.T) {
	value := strings.Repeat("长路径/", 30) + "文件末尾.pem"
	entries := []promptConfigEntry{{"IdentityFile", value, "配置"}, {"UnsetOption", "未设置", "默认"}}
	lines := promptDetails(entries, 32)
	var values []string
	for _, line := range lines {
		assert.LessOrEqual(t, ansi.StringWidth(line), 32)
		if strings.HasPrefix(line, "  ") {
			values = append(values, strings.TrimPrefix(line, "  "))
		}
	}
	assert.Contains(t, strings.Join(values, ""), value)
	assert.Contains(t, ansi.Strip(strings.Join(lines, "\n")), "未设置")
}
