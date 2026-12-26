package tssh

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func answerKeys(p *sshPrompt, keys ...string) {
	for _, key := range keys {
		pressPrompt(p, key)
	}
}

func TestPromptAnswersCreateAndSave(t *testing.T) {
	p, path := editorTestPrompt(t, "")
	p.openEditor(true)
	pressPrompt(p, "work")
	answerKeys(p, "pgdown", "down", "down", "down")
	require.Equal(t, "Answers", hostEditorFields[p.editor.focus].key)
	p.Update(tea.PasteMsg{Content: "ignored"})
	require.Empty(t, p.editor.values[p.editor.focus])
	answerKeys(p, "enter", "tab", "tab", " yes ", "ctrl+n", "space", "tab", "code:", "space", "tab", "space", "space", "space", "tab")
	p.Update(tea.PasteMsg{Content: "helper %q"})
	view := ansi.Strip(p.View().Content)
	require.Contains(t, view, "code:␠")
	require.Contains(t, view, "OTP 命令")
	require.NotContains(t, view, "helper")
	answerKeys(p, "ctrl+n", "tab", "space", "space", "space", "space")
	require.Contains(t, ansi.Strip(p.View().Content), "手动输入")
	answerKeys(p, "ctrl+n", "tab", "space", "tab", "helper %n", "ctrl+n", "tab", "space", "space", "tab", "SECRET_MARKER", "ctrl+s")
	require.Nil(t, p.editor.answerEditor)
	require.Contains(t, ansi.Strip(p.View().Content), "*› 登录应答")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Empty(t, data)
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor)
	require.Equal(t, []yamlAnswer{{Answer: " yes "}, {Question: "code: ", OTP: "helper %q"}, {}, {Command: "helper %n"}, {TOTP: "SECRET_MARKER"}}, p.config.config.hosts[0].Options.Credentials.Answers)
	require.Equal(t, " yes ", getConfig("work", "QuestionAnswer1"))
	require.Equal(t, "helper %q", getConfig("work", "Otp636f64653a20"))
	require.Empty(t, getConfig("work", "QuestionAnswer3"))
	require.Equal(t, "helper %n", getConfig("work", "QuestionAnswer4Command"))
	require.Equal(t, "SECRET_MARKER", getConfig("work", "TotpSecret5"))
	data, err = os.ReadFile(path)
	require.NoError(t, err)
	require.NotContains(t, string(data), "answer: \"\"")
	require.NotContains(t, ansi.Strip(p.View().Content), "SECRET_MARKER")
}

func TestPromptAnswersInheritance(t *testing.T) {
	const initial = `version: 1
defaults:
  answers: [{answer: global}]
profiles:
  work:
    answers: [{question: 'code: ', otp: helper}, {}, {command: cmd}]
  off:
    answers: []
hosts:
  - name: dev
    profile: work
`
	p, path := editorTestPrompt(t, initial)
	open := func() {
		p.openEditor(false)
		setEditorField(t, p.editor, "Answers", "")
	}
	open()
	require.Contains(t, p.editor.answerSummary(), "模板 · 3 条")
	answerKeys(p, "enter", "ctrl+s", "ctrl+s")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, initial, string(data))
	open()
	setEditorField(t, p.editor, "Profile", "off")
	require.Contains(t, p.editor.answerSummary(), "已禁用")
	setEditorField(t, p.editor, "Profile", "")
	require.Contains(t, p.editor.answerSummary(), "全局 · 1 条")
	pressPrompt(p, "esc")
	open()
	answerKeys(p, "enter", "ctrl+d", "enter")
	require.Len(t, p.editor.answerEditor.rules, 3)
	pressPrompt(p, "ctrl+d")
	require.Contains(t, ansi.Strip(p.View().Content), "提前一题")
	answerKeys(p, "y", "ctrl+s", "ctrl+s")
	require.Nil(t, p.editor)
	require.Equal(t, "cmd", getConfig("dev", "QuestionAnswer2Command"))
	require.Len(t, p.config.config.profileAnswers["work"], 3)
	open()
	answerKeys(p, "enter", "ctrl+d", "y", "ctrl+d", "y")
	require.Contains(t, ansi.Strip(p.View().Content), "已禁用")
	answerKeys(p, "ctrl+s", "ctrl+s")
	require.Nil(t, p.editor)
	require.Empty(t, getConfig("dev", "QuestionAnswer3Command"))
	require.Equal(t, []yamlAnswer{}, p.config.config.hosts[0].Options.Credentials.Answers)
	open()
	answerKeys(p, "ctrl+u", "ctrl+s")
	require.Nil(t, p.editor)
	require.Nil(t, p.config.config.hosts[0].Options.Credentials.Answers)
	require.Equal(t, "cmd", getConfig("dev", "QuestionAnswer3Command"))
}

func TestPromptAnswersEditing(t *testing.T) {
	const original = `version: 1
hosts:
  - name: server
    answers:
      - answer: ORIGINAL
      - question: 'code: ' # keep this
        command: HELPER
        answer: fallback
`
	p, path := editorTestPrompt(t, original)
	p.openEditor(false)
	setEditorField(t, p.editor, "Answers", "")
	answerKeys(p, "enter", "tab", "tab", "ctrl+u", "NEW", "esc")
	require.False(t, p.editor.answersChanged())
	answerKeys(p, "enter", "tab", "space", "ctrl+s")
	require.Contains(t, p.editor.answerEditor.err, "取值命令")
	p.Update(tea.PasteMsg{Content: "unsafe\nsecond"})
	require.Contains(t, p.editor.answerEditor.err, "控制字符")
	answerKeys(p, "my-helper", "ctrl+n", "space", "ctrl+s")
	require.Contains(t, p.editor.answerEditor.err, "提示原文")
	answerKeys(p, "code: ", "tab", "tab", "reply", "ctrl+s")
	require.Contains(t, p.editor.answerEditor.err, "重复")
	answerKeys(p, "backspace", "ctrl+s")
	require.Nil(t, p.editor.answerEditor)
	answerKeys(p, "enter", "pgdown", "tab", "tab", "space")
	require.Contains(t, ansi.Strip(p.View().Content), "多种方式")
	answerKeys(p, "ctrl+s", "ctrl+s")
	require.Nil(t, p.editor)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(data), "# keep this")
	require.Equal(t, []yamlAnswer{{Command: "my-helper"}, {Question: "code: ", Command: "HELPER", Answer: "fallback"}, {Question: "code:", Answer: "reply"}}, p.config.config.hosts[0].Options.Credentials.Answers)
}

func TestPromptAnswersLayoutAndMasking(t *testing.T) {
	p, _ := editorTestPrompt(t, `version: 1
hosts:
  - name: sample
    answers:
      - question: "登录\x1b[31m\n请输入验证码: "
        otp: SECRET_MARKER
      - totp: SECRET_MARKER
      - answer: SECRET_MARKER
      - command: SECRET_MARKER
`)
	p.openEditor(false)
	setEditorField(t, p.editor, "Answers", "")
	pressPrompt(p, "enter")
	for range 4 {
		for range 4 {
			for _, size := range [][2]int{{100, 24}, {72, 12}, {40, 12}, {24, 9}, {12, 4}, {1, 1}} {
				p.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				content := p.View().Content
				require.NotContains(t, content, "SECRET")
				require.NotContains(t, content, "\x1b[31m")
				lines := strings.Split(content, "\n")
				require.LessOrEqual(t, len(lines), size[1])
				for _, line := range lines {
					require.Equal(t, size[0], ansi.StringWidth(line))
				}
			}
			pressPrompt(p, "tab")
		}
		pressPrompt(p, "pgdown")
	}
}

func TestPromptAnswersDiscardAndRetry(t *testing.T) {
	const config = "version: 1\nhosts:\n  - name: server\n    answers:\n      - answer: one\n      - answer: two # retained\n"
	p, path := editorTestPrompt(t, config)
	p.openEditor(false)
	setEditorField(t, p.editor, "Answers", "")
	answerKeys(p, "enter", "ctrl+d", "y", "tab", "tab", "ctrl+u", "updated", "ctrl+s")
	e := p.editor
	require.True(t, e.answersChanged())
	preview, err := e.content()
	require.NoError(t, err)
	require.Contains(t, string(preview), "updated # retained")
	require.NotContains(t, string(preview), "answer: one")
	again, err := e.content()
	require.NoError(t, err)
	require.Equal(t, preview, again)
	answerKeys(p, "enter", "tab", "tab", "ctrl+u", "discarded", "esc")
	require.Equal(t, "updated", e.answers[0].Answer)
	pressPrompt(p, "esc")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, config, string(data))
}
