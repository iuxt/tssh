package tssh

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func captureLoginLogs(t *testing.T, run func()) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "output")
	log, err := os.Create(path)
	require.NoError(t, err)
	defer log.Close()
	stderr, writer := os.Stderr, debugStderrWriter
	debugOn, warnOn := enableDebugLogging, enableWarningLogging
	pane := tmuxDebugPaneInited.Swap(true)
	width := currentTerminalWidth.Swap(0)
	defer func() {
		currentTerminalWidth.Store(width)
		tmuxDebugPaneInited.Store(pane)
		enableDebugLogging, enableWarningLogging = debugOn, warnOn
		os.Stderr, debugStderrWriter = stderr, writer
	}()
	os.Stderr, debugStderrWriter = log, log
	enableDebugLogging, enableWarningLogging = true, true
	run()
	output, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(output)
}

func TestCredentialDetailsAndLogs(t *testing.T) {
	const marker = "SECRET_MARKER"
	config := `version: 1
hosts:
  - name: a
    host: visible.example
    password_command: SECRET_MARKER
    answers:
      - {answer: SECRET_MARKER, totp: SECRET_MARKER, otp: SECRET_MARKER}
      - {question: "code: ", command: SECRET_MARKER, otp: SECRET_MARKER}
    expect: [{pattern: prompt, send: SECRET_MARKER}]
    ctrl_expect: [{pattern: prompt, cases: ["yes SECRET_MARKER"]}]
`
	keys := []string{"OtpCommand1", "Otp636f64653a20", "636f64653a20Command", "TotpSecret1", "QuestionAnswer1", "PasswordCommand", "ExpectSendText1", "CtrlExpectCaseSendText1"}
	p, _ := editorTestPrompt(t, config)
	p.width = 240
	for _, all := range []bool{false, true} {
		p.showAllConfig = all
		details := strings.Join(p.detailLines(), "\n")
		require.Contains(t, details, "visible.example")
		for _, key := range keys {
			require.Contains(t, strings.ToLower(details), strings.ToLower(key))
		}
		require.NotContains(t, details, marker)
	}
	param := &sshParam{args: &sshArgs{Destination: "a"}}
	output := captureLoginLogs(t, func() {
		require.Empty(t, execSecretCommand(param, "missing-"+marker+" "+marker))
		require.Empty(t, getOtpCommandOutput("missing-"+marker+" %q", marker))
		require.Empty(t, execSecretCommand(param, "%Z"+marker))
		e := &sshExpect{ctx: context.Background(), param: param}
		var sent bytes.Buffer
		require.True(t, newTextSender(e, marker+"\\r").sendInput(&sent, "1"))
		require.Equal(t, marker+"\r", sent.String())
		_, err := e.captureOutput(&sent, make(chan []byte, 1))
		require.ErrorIs(t, err, io.EOF)
		_, _, err = new(caseSendList).splitConfig(marker)
		require.Error(t, err)
		require.NotContains(t, err.Error(), marker)
	})
	require.Contains(t, output, "expect 1")
	require.Contains(t, output, "authentication command failed")
	require.NotContains(t, output, marker)
}

func TestCompressionSupportIsExplicit(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: a, compression: true, proxy_jump: a, preferred_authentications: password, user_known_hosts_files: [none], global_known_hosts_files: [none]}\n")
	p.width = 240
	require.Contains(t, strings.Join(p.detailLines(), "\n"), "仅 OpenSSH 主连接")
	output := captureLoginLogs(t, func() {
		param, err := getSshParam(&sshArgs{Destination: "a"}, false)
		require.NoError(t, err)
		_, err = tcpLogin(param, nil)
		require.ErrorContains(t, err, "ProxyJump")
	})
	require.Contains(t, output, "Continuing without compression")
}
