package tssh

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestConnectionDialog(t *testing.T) {
	p := newSSHPrompt(promptTestHosts(), "生产")
	p.Update(tea.WindowSizeMsg{Width: 108, Height: 25})
	pressPrompt(p, "down")
	host := p.currentHost()
	d := &connectionDialog{target: "admin@[::1]:2222"}
	p.selected, p.connection = host, d
	v := p.View()
	require.True(t, v.AltScreen)
	lines := strings.Split(ansi.Strip(v.Content), "\n")
	require.Contains(t, lines[0], "筛选")
	require.Contains(t, lines[2], "连接详情")
	require.Equal(t, "╭"+strings.Repeat("─", 42)+"╮", ansi.Cut(lines[8], 32, 76))
	require.Contains(t, lines[10], "⠋ 正在连接")
	require.Contains(t, lines[12], host.Alias)
	require.Contains(t, lines[13], d.target)
	require.Contains(t, lines[15], "Esc 取消连接")
	require.Contains(t, lines[16], "╰")
	p.Update(connectionTick{d})
	require.Contains(t, ansi.Strip(p.View().Content), "⠙ 正在连接")
	for _, key := range []string{"up", "enter", "n", "e", "f6", "/", "q", "?"} {
		require.Nil(t, pressPrompt(p, key))
	}
	p.Update(tea.MouseWheelMsg{X: 4, Y: 5, Button: tea.MouseWheelUp})
	require.Same(t, host, p.currentHost())
	require.Same(t, d, p.connection)
	require.False(t, p.quit)
	pressPrompt(p, "esc")
	require.Nil(t, p.connection)
	require.Nil(t, p.selected)
	require.Equal(t, "生产", p.keywords)
	require.Same(t, host, p.currentHost())
	require.NotContains(t, p.View().Content, "正在连接")
	p.connection = &connectionDialog{}
	p.Update(connectionUpdate{d, sessionEvent{Terminal: true}})
	p.Update(connectionTick{d})
	require.False(t, p.connection.handoff)
	require.Zero(t, p.connection.frame)
}

func TestHostShortcutsAfterSessionExit(t *testing.T) {
	p, path := editorTestPrompt(t, sampleQuestionsConfig)
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	// Even an unexpected question event from a normal session must be ignored.
	q := &loginQuestions{Path: path, Alias: "work", User: "test", Addr: "server:22"}
	q.record(1, "private:", false)
	for _, questions := range []*loginQuestions{nil, q} {
		p.selected = p.currentHost()
		p.connection = &connectionDialog{handoff: true}
		p.finishConnection(p.selected.Alias, 0, sessionEvent{Questions: questions})

		view := p.View().Content
		lines := strings.Split(ansi.Strip(view), "\n")
		footer := lines[len(lines)-2]
		require.Contains(t, footer, "PgUp/Dn 调序")
		require.Contains(t, footer, "F6 删除")
		require.NotContains(t, view, "F7")
		require.Nil(t, pressPrompt(p, "f7"))
		require.Equal(t, view, p.View().Content)
	}
	require.NotContains(t, strings.Join(promptHelp(80), "\n"), "F7")
	answerKeys(p, "e", "pgdown", "down", "down", "down")
	require.NotContains(t, p.View().Content, "F7")
	pressPrompt(p, "enter")
	require.Contains(t, ansi.Strip(p.View().Content), "F7 试登录")
}

func TestConnectionSizeAndFailure(t *testing.T) {
	p := newSSHPrompt(promptTestHosts(), "")
	p.startSession = func(string) (*promptSession, error) { return nil, errors.New("无法启动\x1b[2J\r\nSSH") }
	pressPrompt(p, "enter")
	v := p.View().Content
	require.Contains(t, v, "连接失败")
	require.Contains(t, v, "无法启动  SSH")
	require.NotContains(t, v, "\x1b[2J")
	pressPrompt(p, "enter")
	require.Nil(t, p.connection)
	p.connection = &connectionDialog{}
	for _, failure := range []string{"", strings.Repeat("连接超时", 40) + "refused"} {
		p.connection.failure = failure
		for _, w := range []int{1, 9, 18, 37, 44, 69, 76, 101, 108, 121} {
			for _, h := range []int{1, 2, 3, 4, 5, 6, 7, 9, 24} {
				p.Update(tea.WindowSizeMsg{Width: w, Height: h})
				lines := strings.Split(p.View().Content, "\n")
				require.Len(t, lines, h)
				for _, line := range lines {
					require.Equal(t, w, ansi.StringWidth(line), "%dx%d %q", w, h, line)
				}
				if w >= 18 && h >= 2 {
					require.Contains(t, ansi.Strip(strings.Join(lines, "\n")), "Esc")
				}
			}
		}
	}
}

// The helper must use the real inherited pipes, including on Windows.
func TestPromptSessionHelper(t *testing.T) {
	mode := os.Getenv("TSSH_TEST_SESSION")
	if mode == "" {
		return
	}
	isTerminal = false
	var err error
	childTerminal, _, err = openSessionPipes(false)
	require.NoError(t, err)
	childTerminal.send(sessionEvent{Target: "test@localhost:22"})
	if mode == "cancel" {
		time.Sleep(10 * time.Second)
		os.Exit(1)
	}
	if mode == "auth" {
		takeSessionTerminal()
		takeSessionTerminal()
	}
	if mode == "success" || mode == "questions" {
		takeSessionTerminal()
		if mode == "questions" {
			q := &loginQuestions{}
			for i := range maxLoginQuestions {
				q.record(i+1, strings.Repeat("<", maxQuestionBytes-1)+string(rune('a'+i)), false)
			}
			childTerminal.send(sessionEvent{Questions: q})
		}
		os.Exit(0)
	}
	childTerminal.send(sessionEvent{Failure: "connection refused"})
	os.Exit(kExitCodeLoginFailed)
}

func TestPromptSessionLifecycle(t *testing.T) {
	for _, mode := range []string{"cancel", "fail", "auth", "success", "questions"} {
		t.Run(mode, func(t *testing.T) {
			p := newSSHPrompt(promptTestHosts(), "")
			p.startSession = func(alias string) (*promptSession, error) {
				require.Equal(t, "开发环境", alias)
				cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestPromptSessionHelper$")
				cmd.Env = append(os.Environ(), "TSSH_TEST_SESSION="+mode)
				cmd.Stderr = os.Stderr
				return startPromptSession(cmd)
			}
			require.NotNil(t, pressPrompt(p, "enter"))
			d := p.connection
			require.NotNil(t, d.session)
			s := d.session
			defer func() {
				if s.cmd.ProcessState == nil {
					s.cancel()
				}
			}()
			_, next := p.Update(d.next())
			require.Equal(t, "test@localhost:22", d.target)
			require.NotNil(t, next)
			if mode == "cancel" {
				done := make(chan tea.Msg, 1)
				go func() { done <- next() }()
				pressPrompt(p, "esc")
				require.NotNil(t, s.cmd.ProcessState)
				require.Nil(t, p.connection)
				select {
				case msg := <-done:
					p.Update(msg)
					require.Nil(t, p.connection)
				case <-time.After(3 * time.Second):
					t.Fatal("cancel did not unblock status reader")
				}
				return
			}
			_, quit := p.Update(next())
			if mode == "fail" {
				require.Nil(t, quit)
				require.Contains(t, p.View().Content, "connection refused")
				require.NotNil(t, s.cmd.ProcessState)
				return
			}
			require.NotNil(t, quit)
			require.True(t, d.handoff)
			code, interrupted, final, err := s.resume()
			require.NoError(t, err)
			require.False(t, interrupted)
			if mode == "questions" {
				require.NotNil(t, final.Questions)
				require.Len(t, final.Questions.Items, maxLoginQuestions)
				require.Len(t, final.Questions.Items[maxLoginQuestions-1].Text, maxQuestionBytes)
			} else {
				require.Nil(t, final.Questions)
			}
			if mode == "auth" {
				require.Equal(t, kExitCodeLoginFailed, code)
				require.Equal(t, "connection refused", final.Failure)
			} else {
				require.Zero(t, code)
				require.Empty(t, final.Failure)
			}
		})
	}
}
