package tssh

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestPromptConfirmationModal(t *testing.T) {
	const config = `version: 1
hosts:
  - name: work
    host: server
    user: test
    answers: [{answer: SECRET}, {answer: second}]
    forwards:
      - {type: local, listen: 7000, target: localhost:80}
      - {type: local, listen: 7100, target: localhost:81}
`
	for _, tc := range []struct {
		title, action, target, key string
		open                       []string
	}{
		{"删除登录应答规则？", "删除", "后续按题号匹配的规则将提前一题", "ctrl+d",
			[]string{"esc", "tab", "tab", "left"}},
		{"删除端口转发规则？", "删除", "7000", "ctrl+d", []string{"esc", "esc", "f5", "enter", "left"}},
		{"清除临时登录提示？", "清除", "主机：work", "ctrl+u", []string{"down"}},
		{"导入登录提示？", "导入", "将优先于第 1 题", "enter", nil},
	} {
		t.Run(tc.title, func(t *testing.T) {
			p, path := questionTestPrompt(t, config, "code: ", "second: ")
			answerKeys(p, tc.open...)
			before := p.View().Content
			pressPrompt(p, tc.key)
			require.NotNil(t, p.confirmDialog)
			view := ansi.Strip(p.View().Content)
			for _, s := range []string{"╭─", "╰─", tc.title, tc.target, "取消", "y " + tc.action, "Esc/n 取消"} {
				require.Contains(t, view, s)
			}
			require.NotContains(t, view, "SECRET")
			p.Update(tea.PasteMsg{Content: "y\n"})
			p.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
			answerKeys(p, "pgdown", "ctrl+s", "ctrl+n", "f7", "enter")
			require.Nil(t, p.confirmDialog)
			require.Equal(t, before, p.View().Content)
			answerKeys(p, tc.key, "right", "n")
			require.Equal(t, before, p.View().Content)

			answerKeys(p, tc.key, "tab")
			for _, size := range [][2]int{{120, 30}, {40, 12}, {24, 8}, {8, 4}, {1, 1}, {80, 24}} {
				p.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				lines := strings.Split(p.View().Content, "\n")
				require.Len(t, lines, size[1])
				for _, line := range lines {
					require.Equal(t, size[0], ansi.StringWidth(line))
				}
			}
			pressPrompt(p, "enter")
			require.Nil(t, p.confirmDialog)
			switch tc.action {
			case "删除":
				if f := p.editor.forward; f != nil {
					require.Len(t, f.rules, 1)
					require.Equal(t, "7100", f.ruleLabel(0))
				} else {
					a := p.editor.answerEditor
					require.Len(t, a.rules, 1)
					require.Equal(t, "second", a.rules[0].Answer)
					pressPrompt(p, "ctrl+d")
					require.Contains(t, ansi.Strip(p.View().Content), "禁用本机自动应答")
				}
			case "清除":
				require.Nil(t, p.picker)
				require.Nil(t, p.editor.captured)
			case "导入":
				require.Len(t, p.editor.answerEditor.rules, 3)
				require.Equal(t, "code: ", p.editor.answerEditor.rules[2].Question)
			}
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, config, string(data))
		})
	}
}
