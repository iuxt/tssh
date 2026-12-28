package tssh

import (
	"errors"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

// Exercise the same handoff and return as the foreground loop, without
// sharing stdin with the test runner. The process itself is tested separately.
func completeTrial(t *testing.T, p *sshPrompt, code int, final sessionEvent) {
	t.Helper()
	require.NotNil(t, p.connection)
	_, quit := p.Update(connectionUpdate{p.connection, sessionEvent{Terminal: true}})
	require.NotNil(t, quit)
	require.True(t, p.connection.handoff)
	p.finishConnection(p.selected.Alias, code, final)
	require.Nil(t, p.selected)
}

func TestCaptureFromNewHost(t *testing.T) {
	p, path := editorTestPrompt(t, "")
	answerKeys(p, "n", "service", "tab", "example.test", "tab", "tester", "tab", "2222",
		"pgdown", "down", "down", "down", "enter")
	e, a := p.editor, p.editor.answerEditor
	require.NotNil(t, a)
	require.Contains(t, ansi.Strip(p.View().Content), "F7 试登录")
	calls := 0
	p.startCapture = func(alias string, content []byte) (*promptSession, error) {
		calls++
		require.Equal(t, "service", alias)
		idx, err := parseConfig(content)
		require.NoError(t, err)
		require.Equal(t, "example.test", idx.byName[alias].first("HostName"))
		require.Equal(t, "2222", idx.byName[alias].first("Port"))
		require.Nil(t, idx.hosts[0].Options.Credentials.Answers)
		return nil, nil
	}
	require.NotNil(t, pressPrompt(p, "f7"))
	require.Nil(t, p.currentHost())
	require.Contains(t, ansi.Strip(p.View().Content), "正在试登录")
	q := &loginQuestions{Path: path, Alias: "service", User: "tester", Addr: "example.test:2222"}
	q.record(1, "first:", false)
	q.record(2, "code: ", false)
	completeTrial(t, p, 0, sessionEvent{Questions: q})
	view := ansi.Strip(p.View().Content)
	require.Contains(t, view, "试登录提示")
	require.Contains(t, view, "code:␠")
	require.Contains(t, view, "Ctrl+R")
	answerKeys(p, "down", "enter")
	require.Same(t, e, p.editor)
	require.Same(t, a, e.answerEditor)
	require.Nil(t, p.picker)
	require.Len(t, a.rules, 1)
	require.Equal(t, answerMethod, a.focus)
	require.Equal(t, yamlAnswer{Question: "code: "}, a.rules[0].yamlAnswer)
	require.Contains(t, ansi.Strip(p.View().Content), "F7 选提示")
	answerKeys(p, "space", "tab", "helper", "f7")
	require.Equal(t, 0, p.picker.selected)
	require.Equal(t, 1, p.picker.matches[1].rule)
	require.NotContains(t, p.View().Content, "helper")
	answerKeys(p, "enter", "tab", "reply", "f7", "down", "enter")
	require.Len(t, a.rules, 2)
	require.Equal(t, 0, a.selected)
	require.Equal(t, answerCommand, a.rules[0].method)
	require.Equal(t, 1, calls)
	answerKeys(p, "ctrl+s")
	require.Nil(t, e.answerEditor)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Empty(t, data)
	answerKeys(p, "enter", "f7", "ctrl+u", "y")
	require.Nil(t, e.captured)
	require.Len(t, e.answerEditor.rules, 2)
	answerKeys(p, "ctrl+s", "ctrl+s")
	require.Nil(t, p.editor)
	require.NotContains(t, p.View().Content, "F7")
	require.Equal(t, []yamlAnswer{{Question: "code: ", Command: "helper"}, {Question: "first:", Answer: "reply"}},
		p.config.config.hosts[0].Options.Credentials.Answers)
}

func TestCapturePreservesDraftAndSelection(t *testing.T) {
	p, path := editorTestPrompt(t, sampleQuestionsConfig)
	p.keywords = "work"
	p.filterHosts()
	answerKeys(p, "e", "pgdown", "down", "down", "down", "enter", "tab", "tab", "in-progress", "left")
	e, a := p.editor, p.editor.answerEditor
	p.startCapture = func(alias string, content []byte) (*promptSession, error) {
		require.Equal(t, "work", alias)
		require.NotContains(t, string(content), "in-progress")
		return nil, nil
	}
	answerKeys(p, "f7", "esc")
	require.Nil(t, e.captured)
	require.Nil(t, p.connection)
	require.Same(t, a, e.answerEditor)
	answerKeys(p, "f7", "ctrl+c")
	require.False(t, p.quit)
	require.Nil(t, p.connection)
	require.Same(t, a, e.answerEditor)
	require.Equal(t, answerValue, a.focus)
	require.Equal(t, len("in-progress")-1, a.caret)
	q := &loginQuestions{Path: path, Alias: "work", Addr: "server:22", User: "test"}
	q.record(1, "first:", false)
	pressPrompt(p, "f7")
	completeTrial(t, p, 0, sessionEvent{Questions: q})
	answerKeys(p, "enter")
	require.NotNil(t, p.confirmDialog)
	answerKeys(p, "esc", "esc")
	require.Equal(t, len("in-progress")-1, a.caret)
	answerKeys(p, "f7", "enter", "y")
	require.Len(t, a.rules, 2)
	require.Equal(t, "in-progress", a.rules[0].Answer)
	require.Equal(t, "first:", a.rules[1].Question)
	answerKeys(p, "f7", "ctrl+r")
	require.Nil(t, e.captured)
	require.Nil(t, p.picker)
	completeTrial(t, p, kExitCodeLoginFailed, sessionEvent{Failure: "refused\x1b[2J", Questions: q})
	require.Contains(t, ansi.Strip(p.View().Content), "返回登录应答")
	require.NotContains(t, p.View().Content, "\x1b[2J")
	answerKeys(p, "esc", "f7")
	completeTrial(t, p, kExitCodeSignalKill, sessionEvent{Failure: "interrupted"})
	require.Nil(t, p.connection)
	require.Contains(t, a.hint(), "已取消")
	pressPrompt(p, "f7")
	completeTrial(t, p, 0, sessionEvent{})
	require.Contains(t, a.hint(), "未发来")
	require.Nil(t, e.captured)
	require.Nil(t, p.picker)
	require.Same(t, a, e.answerEditor)
	require.Len(t, a.rules, 2)
	answerKeys(p, "esc", "esc")
	require.Equal(t, "work", p.currentHost().Alias)
	require.Equal(t, "work", p.keywords)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, sampleQuestionsConfig, string(data))
}

func TestCaptureTargetBinding(t *testing.T) {
	p, path := editorTestPrompt(t, sampleQuestionsConfig)
	p.openEditor(false)
	e := p.editor
	setEditorField(t, e, "Host", "renamed")
	setEditorField(t, e, "User", "trial")
	setEditorField(t, e, "Answers", "")
	p.startCapture = func(alias string, content []byte) (*promptSession, error) {
		require.Equal(t, "renamed", alias)
		return nil, nil
	}
	answerKeys(p, "enter", "f7")
	q := &loginQuestions{Path: path, Alias: "renamed", Addr: "server:22", User: "test"}
	q.record(1, "first", false)
	q.record(2, "second", false)
	completeTrial(t, p, 0, sessionEvent{Questions: q})
	require.Nil(t, p.picker)
	require.Contains(t, e.answerEditor.err, "不一致")
	q.User = "trial"
	pressPrompt(p, "f7")
	completeTrial(t, p, 0, sessionEvent{Questions: q})
	answerKeys(p, "enter", "tab", "one", "f7", "enter", "tab", "two", "ctrl+s")
	require.Len(t, e.answers, 2)
	setEditorField(t, e, "Port", "2222")
	setEditorField(t, e, "Answers", "")
	pressPrompt(p, "enter")
	require.Nil(t, e.captured)
	pressPrompt(p, "f7")
	other := *q
	other.Addr = "server:2222"
	completeTrial(t, p, 0, sessionEvent{Questions: &other})
	require.Contains(t, ansi.Strip(p.View().Content), "原目标规则")
	pressPrompt(p, "enter")
	require.Contains(t, e.answerEditor.hint(), "重新导入")
	// Deleting the last import must not lose the first rule's binding.
	answerKeys(p, "pgdown", "ctrl+d", "y", "ctrl+s", "ctrl+s")
	require.Contains(t, e.err, "目标已变更")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, sampleQuestionsConfig, string(data))
	setEditorField(t, e, "Port", "")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor)
	require.Equal(t, "renamed", p.currentHost().Alias)
	require.Equal(t, "one", p.config.config.hosts[0].Options.Credentials.Answers[0].Answer)
}

func TestCaptureWithUnfinishedRule(t *testing.T) {
	p, path := editorTestPrompt(t, sampleQuestionsConfig)
	p.startCapture = func(string, []byte) (*promptSession, error) { return nil, nil }
	answerKeys(p, "e", "pgdown", "down", "down", "down", "enter", "space", "tab", "tab", "space", "f7")
	q := &loginQuestions{Path: path, Alias: "work", Addr: "server:22", User: "test"}
	q.record(1, "hello", false)
	completeTrial(t, p, 0, sessionEvent{Questions: q})
	pressPrompt(p, "enter")
	a := p.editor.answerEditor
	require.Len(t, a.rules, 1)
	require.Equal(t, "hello", a.rules[0].Question)
	require.Equal(t, answerCommand, a.rules[0].method)
	pressPrompt(p, "f7")
	require.Equal(t, "命令输出", p.picker.matches[0].method)
	answerKeys(p, "esc", "ctrl+d", "y", "f7", "enter")
	require.Len(t, a.rules, 1)
	require.Equal(t, answerFixed, a.rules[0].method)
	require.Equal(t, "hello", a.rules[0].Question)
}

func TestCaptureValidationAndLayout(t *testing.T) {
	p, _ := editorTestPrompt(t, "")
	answerKeys(p, "n", "pgdown", "down", "down", "down", "enter", "f7")
	require.Contains(t, p.editor.answerEditor.err, "前台")
	p.startCapture = func(alias string, content []byte) (*promptSession, error) {
		return nil, errors.New("failed")
	}
	pressPrompt(p, "f7")
	require.Contains(t, p.editor.answerEditor.err, "主机别名")
	require.Nil(t, p.connection)
	require.Equal(t, "Answers", hostEditorFields[p.editor.focus].key)
	answerKeys(p, "esc", "pgup", "new", "pgdown", "down", "down", "down", "enter", "f7")
	require.NotNil(t, p.connection)
	for _, size := range [][2]int{{92, 22}, {40, 12}, {24, 9}, {12, 4}, {1, 1}} {
		p.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		lines := strings.Split(p.View().Content, "\n")
		require.Len(t, lines, size[1])
		for _, line := range lines {
			require.Equal(t, size[0], ansi.StringWidth(line))
		}
	}
	pressPrompt(p, "esc")
	require.NotNil(t, p.editor.answerEditor)
}
