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

func TestPromptDeleteConfirmationAndCancel(t *testing.T) {
	original := "version: 1\nhosts:\n  - {name: 开发主机, user: root}\n  - {name: other, user: ubuntu}\n"
	p, path := editorTestPrompt(t, original)
	for _, key := range []string{"esc", "n", "enter"} {
		pressPrompt(p, "delete")
		require.NotNil(t, p.confirmDialog)
		assert.False(t, p.confirmDialog.confirm)
		view := ansi.Strip(p.View().Content)
		assert.Contains(t, view, "删除主机？")
		assert.Contains(t, view, "开发主机")
		assert.Contains(t, view, "文件：")
		assert.Contains(t, view, "取消")
		pressPrompt(p, key)
		assert.Nil(t, p.confirmDialog)
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, original, string(data))
		assert.Nil(t, p.selected)
	}
	pressPrompt(p, "f6")
	p.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	p.Update(tea.PasteMsg{Content: "y\n"})
	pressPrompt(p, "j")
	pressPrompt(p, "e")
	assert.Equal(t, "开发主机", p.currentHost().Alias)
	assert.False(t, p.confirmDialog.confirm)
	assert.Nil(t, p.editor)
	pressPrompt(p, "right")
	assert.True(t, p.confirmDialog.confirm)
	pressPrompt(p, "enter")
	require.Nil(t, p.confirmDialog)
	require.Len(t, p.hosts, 1)
	assert.Equal(t, "other", p.currentHost().Alias)
	assert.Contains(t, p.notice, "已删除：开发主机")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "开发主机")
	assert.Contains(t, string(data), "ubuntu")
}

func TestPromptDeleteRejectsExternalChanges(t *testing.T) {
	p, main := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: target, user: root}\n")
	pressPrompt(p, "f6")
	require.NotNil(t, p.confirmDialog)
	concurrent := "version: 1\nhosts:\n  - {name: target, user: external}\n  - {name: new, user: keep}\n"
	require.NoError(t, os.WriteFile(main, []byte(concurrent), 0600))
	pressPrompt(p, "y")
	require.NotNil(t, p.confirmDialog)
	assert.Contains(t, p.confirmDialog.err, "其他程序修改")
	assert.False(t, p.confirmDialog.confirm)
	data, err := os.ReadFile(main)
	require.NoError(t, err)
	assert.Equal(t, concurrent, string(data))
	assert.Nil(t, p.selected)
	pressPrompt(p, "esc")
	assert.Nil(t, p.confirmDialog)
}

func TestPromptDeleteLastHostAndPreservesFilter(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: first, user: root}\n  - {name: last, user: root}\n")
	p.keywords = "last"
	p.filterHosts()
	pressPrompt(p, "f6")
	pressPrompt(p, "y")
	assert.Equal(t, "last", p.keywords)
	assert.Empty(t, p.visible)
	assert.Nil(t, p.currentHost())
	pressPrompt(p, "ctrl+e")
	pressPrompt(p, "delete")
	pressPrompt(p, "y")
	assert.Empty(t, p.hosts)
	assert.Contains(t, ansi.Strip(p.View().Content), "暂无可用主机")
	pressPrompt(p, "f6")
	assert.Nil(t, p.confirmDialog)
	assert.Contains(t, p.notice, "请先选择")
}

func TestPromptDeleteKeysRespectInputAndHelp(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: server, user: root}\n")
	pressPrompt(p, "d")
	pressPrompt(p, "D")
	assert.Nil(t, p.confirmDialog)
	pressPrompt(p, "/")
	pressPrompt(p, "d")
	pressPrompt(p, "f6")
	pressPrompt(p, "delete")
	assert.Equal(t, "d", p.query)
	assert.Nil(t, p.confirmDialog)
	pressPrompt(p, "esc")
	pressPrompt(p, "?")
	pressPrompt(p, "f6")
	pressPrompt(p, "delete")
	assert.Nil(t, p.confirmDialog)
	pressPrompt(p, "esc")
	pressPrompt(p, "e")
	pressPrompt(p, "f6")
	assert.NotNil(t, p.editor)
	assert.Nil(t, p.confirmDialog)
}

func TestPromptDeleteDialogLayout(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: 开发主机, user: root}\n")
	pressPrompt(p, "f6")
	require.NotNil(t, p.confirmDialog)
	for _, height := range []int{1, 2, 3, 4, 6} {
		p.Update(tea.WindowSizeMsg{Width: 40, Height: height})
		for _, errText := range []string{"", "删除失败"} {
			p.confirmDialog.err = errText
			assert.Contains(t, ansi.Strip(p.View().Content), "开发主机", "height=%d, error=%q", height, errText)
		}
	}
	for _, size := range [][2]int{{120, 30}, {80, 24}, {40, 12}, {24, 8}, {8, 4}, {1, 1}} {
		p.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, errText := range []string{"", "删除失败：" + strings.Repeat("很长的错误路径/", 20)} {
			p.confirmDialog.err = errText
			view := p.View()
			assert.True(t, view.AltScreen)
			lines := strings.Split(view.Content, "\n")
			require.Len(t, lines, size[1])
			for _, line := range lines {
				assert.Equal(t, size[0], ansi.StringWidth(line))
			}
		}
	}
}
