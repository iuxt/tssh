package tssh

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

func TestQuestionSessionHelper(t *testing.T) {
	if path := os.Getenv("TSSH_TEST_QUESTIONS"); path != "" {
		isTerminal = false
		os.Exit(TsshMain([]string{promptSessionArg, "work", "-F", path}))
	}
}

func TestLoginQuestionsThroughJumpAndSessionPipe(t *testing.T) {
	isolatedLoginHome(t)
	challenge := func(question string) *ssh.ServerConfig {
		return &ssh.ServerConfig{KeyboardInteractiveCallback: func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			replies, err := ask("test", "instruction", []string{question}, []bool{false})
			if err != nil {
				return nil, err
			}
			if len(replies) != 1 || replies[0] != "dummy-reply" {
				return nil, fmt.Errorf("unexpected reply")
			}
			return nil, nil
		}}
	}
	target := serveTestSSH(t, nil, challenge("code: "), "")
	jump := serveTestSSH(t, nil, challenge("jump: "), target)
	_, port, err := net.SplitHostPort(target)
	require.NoError(t, err)
	config := fmt.Sprintf(`version: 1
defaults:
  user: test
  preferred_authentications: keyboard-interactive
  answers: [{answer: dummy-reply}]
  strict_host_key_checking: accept-new
  user_known_hosts_files: [%q]
  global_known_hosts_files: [none]
  connect_timeout: 3
hosts:
  - name: work
    host: 127.0.0.1
    port: %s
    proxy_jump: %s
`, filepath.ToSlash(filepath.Join(t.TempDir(), "known_hosts")), port, jump)
	p, path := editorTestPrompt(t, config)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestQuestionSessionHelper$")
	cmd.Env = append(os.Environ(), "TSSH_TEST_QUESTIONS="+path)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	s, err := startPromptSession(cmd)
	require.NoError(t, err)
	defer func() {
		if s.cmd.ProcessState == nil {
			s.cancel()
		}
	}()
	first := s.read()
	require.Equal(t, "test@"+target, first.Target)
	require.Nil(t, first.Questions)
	handoff := s.read()
	require.True(t, handoff.Terminal, "%+v", handoff)
	require.Nil(t, handoff.Questions)
	code, interrupted, final, err := s.resume()
	require.NoError(t, err)
	require.False(t, interrupted)
	// The test endpoint accepts authentication but intentionally rejects shell channels.
	require.Equal(t, kExitCodeOpenSession, code, stderr.String())
	require.Empty(t, final.Failure)
	p.rememberQuestions(final.Questions)
	require.NotNil(t, p.questions, stderr.String())
	require.Equal(t, []loginQuestion{{"code: ", 1, 1}}, p.questions.Items)
	data, err := json.Marshal(final)
	require.NoError(t, err)
	for _, text := range []string{"jump:", "dummy-reply", "instruction"} {
		require.NotContains(t, string(data), text)
	}
}

func TestLoginQuestionLimitsAndLogs(t *testing.T) {
	q := &loginQuestions{}
	q.record(1, "code:", false)
	q.record(2, "code: ", false)
	q.record(3, "code:", true)
	require.Equal(t, []loginQuestion{{"code:", 1, 2}, {"code: ", 2, 1}}, q.Items)
	for _, bad := range []string{"", "\x1b[2J", "\xff", "\u202e", strings.Repeat("x", maxQuestionBytes+1)} {
		q.record(4, bad, false)
		q.record(5, bad, true)
	}
	require.Equal(t, 5, q.Skipped)
	for i := 2; i <= maxLoginQuestions; i++ {
		q.record(i+5, fmt.Sprintf("%0*d", maxQuestionBytes, i), false)
	}
	q.record(40, "code:", true)
	require.Len(t, q.Items, maxLoginQuestions)
	require.Equal(t, 3, q.Items[0].Count)
	require.Equal(t, 6, q.Skipped)
	require.Equal(t, "a\r\nb\r\nc", terminalQuestion("a\nb\r\nc"))
	require.NotContains(t, terminalQuestion("\x1b[2J"), "\x1b")
	editorTestPrompt(t, "version: 1\nhosts: [{name: dev}]\n")
	const marker = "QUESTION_MARKER"
	logs := captureLoginLogs(t, func() { readQuestionAnswerConfig(&sshParam{args: &sshArgs{Destination: "dev"}}, 1, marker) })
	require.NotContains(t, logs, marker)
	require.NotContains(t, logs, fmt.Sprintf("%x", marker))
}

func questionTestPrompt(t *testing.T, config string, prompts ...string) (*sshPrompt, string) {
	t.Helper()
	p, path := editorTestPrompt(t, config)
	q := &loginQuestions{Path: path, Alias: "work", Addr: "server:22", User: "test"}
	for i, text := range prompts {
		q.record(i+1, text, false)
	}
	p.rememberQuestions(q)
	require.True(t, p.hasQuestions())
	return p, path
}

const sampleQuestionsConfig = "version: 1\nhosts:\n  - {name: work, host: server, user: test}\n  - {name: lab, host: server, user: test}\n"

func TestQuestionPickerImport(t *testing.T) {
	for _, text := range []string{"code: ", "code:", "请输入\t动态码\r\n验证: ", "\nleading\n\n", "yes", "x # y"} {
		t.Run(fmt.Sprintf("%q", text), func(t *testing.T) {
			initial := strings.ReplaceAll(sampleQuestionsConfig, "\n", "\r\n")
			p, path := questionTestPrompt(t, initial, text)
			require.Contains(t, ansi.Strip(p.View().Content), "F7")
			p.keywords = "work"
			p.filterHosts()
			answerKeys(p, "f7", "enter")
			a := p.editor.answerEditor
			require.Len(t, a.rules, 1)
			require.Equal(t, answerMethod, a.focus)
			require.Equal(t, yamlAnswer{Question: text}, a.rules[0].yamlAnswer)
			answerKeys(p, "tab", "first", "esc")
			require.Nil(t, p.editor)
			require.NotNil(t, p.picker)
			answerKeys(p, "esc")
			require.Equal(t, "work", p.keywords)
			require.Equal(t, "work", p.currentHost().Alias)
			answerKeys(p, "f7", "enter", "tab", "reply", "ctrl+s")
			require.Nil(t, p.picker)
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, initial, string(data))
			answerKeys(p, "ctrl+s")
			require.Nil(t, p.editor)
			require.Equal(t, []yamlAnswer{{Question: text, Answer: "reply"}}, p.config.config.hosts[0].Options.Credentials.Answers)
			answerKeys(p, "f7")
			require.Equal(t, 1, p.picker.matches[0].rule)
			answerKeys(p, "enter")
			require.Len(t, p.editor.answerEditor.rules, 1)
			require.NotContains(t, p.View().Content, "reply")
		})
	}
}

func TestQuestionPickerInherited(t *testing.T) {
	const initial = `version: 1
profiles:
  prod:
    answers: [{answer: ONE}, {question: 'code: ', otp: HELPER}]
hosts:
  - {name: work, host: server, user: test, profile: prod}
`
	p, path := questionTestPrompt(t, initial, "first: ", "code: ")
	answerKeys(p, "f7", "down", "enter")
	require.Equal(t, 1, p.editor.answerEditor.selected)
	require.NotContains(t, p.View().Content, "HELPER")
	answerKeys(p, "ctrl+s", "ctrl+s")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, initial, string(data))
	answerKeys(p, "f7", "enter")
	require.True(t, p.picker.confirming)
	require.Nil(t, p.editor)
	answerKeys(p, "enter")
	require.False(t, p.picker.confirming)
	answerKeys(p, "enter", "y")
	require.Equal(t, 2, p.editor.answerEditor.selected)
	answerKeys(p, "tab", "new", "ctrl+s", "ctrl+s")
	require.Equal(t, []yamlAnswer{{Answer: "ONE"}, {Question: "code: ", OTP: "HELPER"}, {Question: "first: ", Answer: "new"}}, p.config.config.hosts[0].Options.Credentials.Answers)
	require.Len(t, p.config.config.profileAnswers["prod"], 2)
}

func TestQuestionPickerPrivacyAndClear(t *testing.T) {
	p, path := questionTestPrompt(t, sampleQuestionsConfig, "private: ")
	require.NotContains(t, p.View().Content, "private")
	answerKeys(p, "down", "f7")
	require.Nil(t, p.picker)
	require.NotContains(t, p.View().Content, "F7")
	answerKeys(p, "up", "f7", "ctrl+u", "esc")
	require.NotNil(t, p.questions)
	answerKeys(p, "ctrl+u", "y")
	require.Nil(t, p.questions)
	require.Nil(t, p.picker)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, sampleQuestionsConfig, string(data))
	for _, key := range []string{"Port", "User", "HostName", "Host"} {
		p, _ := questionTestPrompt(t, sampleQuestionsConfig, "private: ")
		p.openEditor(false)
		setEditorField(t, p.editor, key, "2222")
		pressPrompt(p, "ctrl+s")
		require.Nil(t, p.questions, key)
	}
	p, _ = questionTestPrompt(t, sampleQuestionsConfig, "private: ")
	answerKeys(p, "f6", "y")
	require.Nil(t, p.questions)
	p, _ = questionTestPrompt(t, sampleQuestionsConfig, "private: ")
	pressPrompt(p, "enter")
	require.Nil(t, p.questions)
}

func TestQuestionPickerTargetBeforeSave(t *testing.T) {
	p, path := questionTestPrompt(t, sampleQuestionsConfig, "code: ")
	answerKeys(p, "f7", "enter", "tab", "sample", "ctrl+s")
	setEditorField(t, p.editor, "User", "other")
	pressPrompt(p, "ctrl+s")
	require.NotNil(t, p.editor)
	require.Contains(t, p.editor.err, "目标已变更")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, sampleQuestionsConfig, string(data))
	setEditorField(t, p.editor, "User", "test")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor)
	require.Equal(t, "code: ", p.config.config.hosts[0].Options.Credentials.Answers[0].Question)
}

func TestQuestionPickerResizeInAnswerEditor(t *testing.T) {
	for _, height := range []int{8, 30} {
		p, _ := questionTestPrompt(t, sampleQuestionsConfig, "START"+strings.Repeat("A", 800))
		p.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
		pressPrompt(p, "f7")
		for range 8 {
			pressPrompt(p, "pgdown")
		}
		require.Equal(t, 8, p.picker.offset)
		pressPrompt(p, "enter")
		require.NotNil(t, p.editor.answerEditor)
		p.Update(tea.WindowSizeMsg{Width: 160, Height: height})
		pressPrompt(p, "esc")
		require.Nil(t, p.editor)
		require.NotNil(t, p.picker)
		require.Contains(t, ansi.Strip(p.View().Content), "START")
	}
}

func TestQuestionPickerLayoutAndConflicts(t *testing.T) {
	p, _ := questionTestPrompt(t, `version: 1
hosts:
  - name: work
    host: server
    user: test
    answers: [{question: 'code: ', answer: secret}, {question: 'code: ', otp: helper}]
`, "code: ", strings.Repeat("长", 300)+"end ", "\x1b[2J")
	answerKeys(p, "f7", "enter")
	require.Nil(t, p.editor)
	require.Contains(t, p.picker.err, "多条")
	require.Contains(t, ansi.Strip(p.View().Content), "规则冲突")
	pressPrompt(p, "down")
	for _, size := range [][2]int{{90, 24}, {40, 11}, {24, 10}, {23, 8}, {1, 1}} {
		p.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := p.View().Content
		require.NotContains(t, view, "secret")
		require.NotContains(t, view, "helper")
		require.NotContains(t, view, "\x1b[2J")
		lines := strings.Split(view, "\n")
		require.LessOrEqual(t, len(lines), size[1])
		for _, line := range lines {
			require.Equal(t, size[0], ansi.StringWidth(line))
		}
		if size[0] > 1 {
			_, wrapped, _ := p.questionPreview()
			require.Equal(t, visibleQuestion(p.questions.Items[1].Text), strings.Join(wrapped, ""))
			for range len(wrapped) {
				pressPrompt(p, "pgdown")
				if strings.Contains(p.View().Content, "␠") {
					break
				}
			}
			require.Contains(t, ansi.Strip(p.View().Content), "␠")
			pressPrompt(p, "pgup")
		}
	}
}
