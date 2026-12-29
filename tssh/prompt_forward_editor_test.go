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
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPromptForwardEditorCreateRules(t *testing.T) {
	const original = "version: 1\nhosts:\n  - {name: existing, host: existing.example}\n"
	p, path := editorTestPrompt(t, original)
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	pressPrompt(p, "n")
	pressPrompt(p, "dev")
	pressPrompt(p, "pgdown")
	assert.Equal(t, "认证", hostEditorFields[p.editor.focus].group)
	pressPrompt(p, "pgup")
	assert.Equal(t, "Host", hostEditorFields[p.editor.focus].key)
	pressPrompt(p, "f5")
	assert.Equal(t, "LocalForward", hostEditorFields[p.editor.focus].key)
	pressPrompt(p, "enter")
	require.NotNil(t, p.editor.forward)
	view := ansi.Strip(p.View().Content)
	assert.Contains(t, view, "本机监听")
	assert.Contains(t, view, "由 SSH 服务器访问")

	pressPrompt(p, "65536")
	pressPrompt(p, "ctrl+s")
	require.NotNil(t, p.editor.forward)
	assert.Contains(t, p.editor.forward.err, "监听端口")
	pressPrompt(p, "ctrl+u")
	pressPrompt(p, "8080")
	pressPrompt(p, "tab")
	require.Equal(t, forwardTargetPort, p.editor.forward.focus)
	pressPrompt(p, "ctrl+s")
	assert.Contains(t, p.editor.forward.err, "目标端口")
	assert.Equal(t, forwardTargetPort, p.editor.forward.focus)
	pressPrompt(p, "80")
	view = ansi.Strip(p.View().Content)
	assert.Contains(t, view, "本机 端口 8080")
	assert.Contains(t, view, "→ SSH 服务器 localhost:80")

	pressPrompt(p, "ctrl+n")
	pressPrompt(p, "9090")
	pressPrompt(p, "pgup")
	assert.Equal(t, 0, p.editor.forward.selected)
	pressPrompt(p, "pgdown")
	pressPrompt(p, "ctrl+d")
	pressPrompt(p, "y")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor.forward)
	assert.Contains(t, ansi.Strip(p.View().Content), "1 条规则")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, original, string(data), "applying a rule only updates the form")

	pressPrompt(p, "down")
	pressPrompt(p, "enter")
	view = ansi.Strip(p.View().Content)
	assert.Contains(t, view, "SSH 服务器监听")
	assert.Contains(t, view, "由本机访问")
	pressPrompt(p, "9000")
	pressPrompt(p, "enter")
	pressPrompt(p, "3000")
	pressPrompt(p, "tab")
	pressPrompt(p, "[::1]")
	pressPrompt(p, "tab")
	pressPrompt(p, "::1")
	pressPrompt(p, "shift+tab")
	assert.Equal(t, forwardBindHost, p.editor.forward.focus)
	pressPrompt(p, "up")
	assert.Equal(t, forwardBindPort, p.editor.forward.focus)
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor.forward)

	pressPrompt(p, "down")
	pressPrompt(p, "enter")
	pressPrompt(p, "1080")
	view = ansi.Strip(p.View().Content)
	assert.Contains(t, view, "应用代理设置")
	assert.Contains(t, view, "SOCKS  端口 1080")
	assert.Contains(t, view, "SSH 服务器访问应用指定的目标")
	assert.NotContains(t, view, "目标端口")
	assert.NotContains(t, view, "目标地址")
	pressPrompt(p, "ctrl+s")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor, p.notice)
	assert.Equal(t, []string{"8080 localhost:80"}, getAllConfig("dev", "LocalForward"))
	assert.Equal(t, []string{"[::1]:9000 [::1]:3000"}, getAllConfig("dev", "RemoteForward"))
	assert.Equal(t, []string{"1080"}, getAllConfig("dev", "DynamicForward"))
}

func TestPromptForwardEditorPreservesExistingRulesAndSupportsRawPaste(t *testing.T) {
	const original = "version: 1\nhosts:\n  - {name: dev, forwards: [{type: local, listen: \":8080\", target: localhost/80}, {type: local, listen: /tmp/listen, target: /tmp/target}, {type: local, listen: \"%p\", target: \"localhost:81\"}]}\n"
	p, path := editorTestPrompt(t, original)
	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	pressPrompt(p, "enter")
	f := p.editor.forward
	require.NotNil(t, f)
	assert.Equal(t, "*", f.rules[0].values[forwardBindHost], "an explicit wildcard differs from omitting the address")
	assert.True(t, f.rules[1].raw)
	assert.True(t, f.rules[2].raw, "the existing port token is never expanded by the editor")
	pressPrompt(p, "ctrl+s")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, original, string(data))

	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	pressPrompt(p, "enter")
	pressPrompt(p, "ctrl+d")
	pressPrompt(p, "y")
	pressPrompt(p, "esc")
	pressPrompt(p, "enter")
	require.Len(t, p.editor.forward.rules, 3, "escaping the rule editor discards its changes")
	pressPrompt(p, "ctrl+n")
	pressPrompt(p, "ctrl+r")
	p.Update(tea.PasteMsg{Content: "5000 localhost:50\r\n6000 /tmp/new-target"})
	require.Len(t, p.editor.forward.rules, 5)
	pressPrompt(p, "ctrl+s")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor)
	assert.Equal(t, []string{":8080 localhost/80", "/tmp/listen /tmp/target", "%p localhost:81",
		"5000 localhost:50", "6000 /tmp/new-target"}, getAllConfig("dev", "LocalForward"))
}

func TestPromptForwardEditorPreservesRuleOrderAndComments(t *testing.T) {
	const initial = `version: 1
hosts:
  - name: demo
    forwards:
      # keep remote
      - type: remote
        listen: 9000 # backend
        target: localhost:80
      - type: local
        listen: 7000 # deleted
        target: localhost:81
      - {type: dynamic, listen: 1080}
      - type: local
        listen: 7100 # edited
        target: localhost:82
      - {type: local, listen: 7200, target: localhost:83} # unchanged
`
	p, path := editorTestPrompt(t, initial)
	answerKeys(p, "e", "f5", "enter", "ctrl+d", "y", "ctrl+r", "ctrl+r", "ctrl+u", "7111", "ctrl+s")
	// Reopen before saving, then insert a rule between the two surviving local rules.
	answerKeys(p, "enter", "ctrl+r")
	p.Update(tea.PasteMsg{Content: "7150 localhost:85\n"})
	answerKeys(p, "ctrl+s", "ctrl+s")
	require.Nil(t, p.editor, p.notice)
	require.Equal(t, []yamlForward{
		{Type: "remote", Listen: "9000", Target: "localhost:80"},
		{Type: "dynamic", Listen: "1080"},
		{Type: "local", Listen: "7111", Target: "localhost:82"},
		{Type: "local", Listen: "7150", Target: "localhost:85"},
		{Type: "local", Listen: "7200", Target: "localhost:83"},
	}, p.config.config.hosts[0].Options.Forwards)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NotContains(t, string(data), "# deleted")
	for _, text := range []string{"# keep remote", "9000 # backend", `"7111" # edited`, "# unchanged"} {
		require.Contains(t, string(data), text)
	}
}

func TestPromptForwardEditorFitsTerminalAndRetainsCaret(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: dev, forwards: [{type: local, listen: 8080, target: \"localhost:80\"}]}\n")
	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	pressPrompt(p, "enter")
	f := p.editor.forward
	require.NotNil(t, f)
	for _, size := range [][2]int{{120, 30}, {80, 8}, {40, 12}, {20, 6}, {8, 4}, {1, 1}} {
		p.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for i := 0; i < f.fieldCount(); i++ {
			f.selectRule(0, i)
			view := p.View()
			require.True(t, view.AltScreen)
			lines := strings.Split(view.Content, "\n")
			require.LessOrEqual(t, len(lines), size[1])
			for _, line := range lines {
				assert.Equal(t, size[0], ansi.StringWidth(line))
			}
			assert.Contains(t, ansi.Strip(view.Content), "▏")
		}
	}
}

func TestPromptForwardEditorRouteLayout(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: dev, forwards: [{type: remote, listen: \"127.0.0.1:2222\", target: \"localhost:8888\"}]}\n")
	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	pressPrompt(p, "down")
	pressPrompt(p, "enter")
	pressPrompt(p, "ctrl+n")
	for _, width := range []int{40, 68, 71, 72, 84, 120} {
		p.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		view := ansi.Strip(p.View().Content)
		if width < 72 {
			assert.Contains(t, view, "规则 2 / 2")
			assert.Contains(t, view, "2222    › 新建")
		} else {
			assert.Contains(t, view, "01   2222")
			assert.Contains(t, view, "› 02   新建")
			assert.Contains(t, view, "RemoteForward")
		}
		assert.Contains(t, view, "Ctrl+R")
		assert.Contains(t, view, "转发路径")
		assert.NotContains(t, view, "127.0.0.1:2222", "only preview the selected route")
		pressPrompt(p, "pgup")
		view = ansi.Strip(p.View().Content)
		assert.Contains(t, view, "SSH 服务器 127.0.0.1:2222")
		assert.Contains(t, view, "→ 本机 localhost:8888")
		pressPrompt(p, "pgdown")
	}
	pressPrompt(p, "0")
	pressPrompt(p, "tab")
	pressPrompt(p, "3000")
	view := ansi.Strip(p.View().Content)
	assert.Contains(t, view, "SSH 服务器 端口 自动分配")
	assert.Contains(t, view, "→ 本机 localhost:3000")
	assert.Contains(t, view, "localhost 指本机自身")
	pressPrompt(p, "ctrl+r")
	view = ansi.Strip(p.View().Content)
	assert.Contains(t, view, "0 localhost:3000")
	assert.Contains(t, view, "返回表单")
	assert.NotContains(t, view, "转发路径")
}

func TestPromptForwardEditorMatchesHostFrame(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: dev, forwards: [{type: local, listen: 8080, target: \"localhost:80\"}, {type: remote, listen: 2222, target: \"localhost:8888\"}, {type: dynamic, listen: \"127.0.0.1:1080\"}]}\n")
	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	for _, key := range []string{"LocalForward", "RemoteForward", "DynamicForward"} {
		require.Equal(t, key, hostEditorFields[p.editor.focus].key)
		for _, size := range [][2]int{{24, 9}, {40, 12}, {71, 24}, {72, 24}, {80, 24}, {120, 30}, {160, 50}} {
			w, h := size[0], size[1]
			p.Update(tea.WindowSizeMsg{Width: w, Height: h})
			parent := strings.Split(p.View().Content, "\n")
			require.Len(t, parent, h)
			pressPrompt(p, "enter")
			for _, raw := range []bool{false, true} {
				if raw {
					pressPrompt(p, "ctrl+r")
				}
				view := p.View().Content
				lines := strings.Split(view, "\n")
				require.Len(t, lines, h)
				bottom := h - editorFooterRows
				assert.Equal(t, parent[1], lines[1])
				assert.Equal(t, parent[bottom], lines[bottom])
				assert.Contains(t, view, "▏")
				for i, line := range lines {
					require.Equal(t, w, ansi.StringWidth(line))
					if i < 2 || i >= bottom {
						continue
					}
					body := ansi.Strip(line)
					require.True(t, strings.HasPrefix(body, "│") && strings.HasSuffix(body, "│"))
					want := strings.Split(ansi.Strip(parent[i]), "│")
					got := strings.Split(body, "│")
					require.Len(t, got, len(want))
					assert.Equal(t, ansi.StringWidth(want[1]), ansi.StringWidth(got[1]))
				}
				if !raw && h >= 24 {
					body := ansi.Strip(strings.Join(lines[2:bottom], "\n"))
					assert.Contains(t, body, "› 监听端口")
					assert.Contains(t, body, "转发路径")
					if key == "DynamicForward" {
						assert.Contains(t, body, "SOCKS  127.0.0.1:1080")
					} else {
						require.Contains(t, body, "目标端口")
						before, _, _ := strings.Cut(body, "目标端口")
						_, between, found := strings.Cut(before, "› 监听端口")
						assert.True(t, found && strings.Count(between, "\n") >= 4, "separate listener and destination")
					}
				}
			}
			pressPrompt(p, "esc")
			assert.Equal(t, parent, strings.Split(p.View().Content, "\n"))
		}
		pressPrompt(p, "down")
	}
}

func TestPromptForwardEditorScrollAndLongRoute(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n- name: dev\n  forwards:\n"+strings.Repeat("  - {type: local, listen: 8080, target: localhost:80}\n", 20))
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	pressPrompt(p, "enter")
	pressPrompt(p, "ctrl+n")
	pressPrompt(p, "12345")
	pressPrompt(p, "tab")
	pressPrompt(p, "54321")
	pressPrompt(p, "tab")
	before := ansi.Strip(p.View().Content)
	pressPrompt(p, strings.Repeat("长地址", 20))
	pressPrompt(p, "tab")
	pressPrompt(p, strings.Repeat("长目标", 20))
	after := ansi.Strip(p.View().Content)
	assert.Contains(t, after, "› 21   12345")
	assert.Contains(t, after, "▏")
	_, route, found := strings.Cut(after, "转发路径")
	require.True(t, found)
	assert.Contains(t, route, ":12345")
	assert.Contains(t, route, ":54321")
	for _, label := range []string{"本机监听", "由 SSH 服务器访问", "转发路径"} {
		a, _, _ := strings.Cut(before, label)
		b, _, _ := strings.Cut(after, label)
		assert.Equal(t, strings.Count(a, "\n"), strings.Count(b, "\n"), label)
	}
}
