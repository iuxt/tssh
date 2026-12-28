package tssh

import (
	"context"
	"errors"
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
	"github.com/creack/pty"
	"github.com/skeema/knownhosts"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

func TestHostKeyDialog(t *testing.T) {
	h := hostKeyPrompt{Host: "host\x1b[2J\r\n:22", Algorithm: "ED25519", Fingerprint: ssh.FingerprintSHA256(testPublicKey(t)), Changed: true}
	d := h.dialog(80, 24)
	view := d.View()
	require.True(t, view.AltScreen)
	require.NotContains(t, view.Content, "\x1b[2J")
	require.Contains(t, ansi.Strip(view.Content), h.Fingerprint)
	require.Contains(t, ansi.Strip(view.Content), "中间人攻击")
	_, cmd := d.Update(tea.PasteMsg{Content: "yes\n"})
	require.Nil(t, cmd)
	require.False(t, d.accepted)
	require.False(t, d.decide("tab"))
	require.True(t, d.confirm)
	d.resize(24, 8)
	require.Contains(t, d.content(""), "请放大终端")
	require.False(t, d.decide("y"))
	require.False(t, d.accepted)
	d.resize(32, 25)
	require.True(t, d.fits)
	require.Contains(t, strings.Join(d.details, ""), h.Fingerprint)
	require.True(t, d.decide("enter"))
	require.False(t, d.accepted)
}

// Exercise the actual child status and acknowledgement pipes, including a
// second independent key verification for the destination behind a jump host.
func TestHostKeyPromptSession(t *testing.T) {
	isolatedLoginHome(t)
	for _, tc := range []struct {
		name                           string
		changed, accept, jump, capture bool
	}{
		{name: "cancel new"},
		{name: "cancel replacement", changed: true},
		{name: "replace", changed: true, accept: true},
		{name: "jump and target", accept: true, jump: true},
		{name: "trial", accept: true, capture: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := serveTestSSH(t, nil, &ssh.ServerConfig{NoClientAuth: true}, "")
			_, port, err := net.SplitHostPort(target)
			require.NoError(t, err)
			path := filepath.Join(t.TempDir(), "known_hosts")
			var original string
			if tc.changed {
				original = knownhosts.Line([]string{target}, testPublicKey(t)) + "\n"
				require.NoError(t, os.WriteFile(path, []byte(original), 0600))
			}
			config := fmt.Sprintf(`version: 1
defaults:
  user: test
  strict_host_key_checking: ask
  user_known_hosts_files: [%q]
  global_known_hosts_files: [none]
hosts:
  - name: work
    host: 127.0.0.1
    port: %s
`, filepath.ToSlash(path), port)
			hosts := []string{target}
			if tc.jump {
				jump := serveTestSSH(t, nil, &ssh.ServerConfig{NoClientAuth: true}, target)
				config += "    proxy_jump: " + jump + "\n"
				hosts = []string{jump, target}
			}
			p, configPath := editorTestPrompt(t, config)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			var s *promptSession
			if tc.capture {
				answerKeys(p, "e", "pgdown", "down", "down", "down", "enter")
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCaptureSessionHelper$")
				cmd.Env = append(os.Environ(), captureTestPath+"="+configPath)
				s, err = startCaptureSession(cmd, []byte(config))
			} else {
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestQuestionSessionHelper$")
				cmd.Env = append(os.Environ(), "TSSH_TEST_QUESTIONS="+configPath)
				s, err = startPromptSession(cmd)
			}
			require.NoError(t, err)
			defer func() {
				if s.cmd.ProcessState == nil {
					s.cancel()
				}
			}()
			p.selected = p.currentHost()
			p.beginConnection(s, nil)
			d := p.connection
			_, next := p.Update(d.next())
			require.Equal(t, "test@"+target, d.target)
			var fingerprints []string
			for _, host := range hosts {
				event := next().(connectionUpdate)
				require.NotNil(t, event.HostKey, "%+v", event.sessionEvent)
				require.Equal(t, host, event.HostKey.Host)
				require.Equal(t, tc.changed, event.HostKey.Changed)
				fingerprints = append(fingerprints, event.HostKey.Fingerprint)
				_, next = p.Update(event)
				view := ansi.Strip(p.View().Content)
				require.Contains(t, view, host)
				require.Contains(t, view, "ED25519")
				require.Contains(t, view, event.HostKey.Fingerprint)
				require.Contains(t, view, "取消")
				require.NotContains(t, view, "正在连接")
				require.False(t, d.handoff)
				require.False(t, d.hostKey.confirm)
				if tc.changed {
					require.Contains(t, view, "替换旧密钥")
				} else {
					require.Contains(t, view, "首次连接")
				}
				if !tc.accept {
					pressPrompt(p, "enter")
					require.Nil(t, p.connection)
					require.Nil(t, p.selected)
					require.Equal(t, "work", p.currentHost().Alias)
					if tc.changed {
						data, err := os.ReadFile(path)
						require.NoError(t, err)
						require.Equal(t, original, string(data))
					} else {
						require.NoFileExists(t, path)
					}
					return
				}
				if tc.capture {
					pressPrompt(p, "y")
				} else {
					answerKeys(p, "right", "enter")
				}
				require.Nil(t, d.hostKey)
			}
			p.Update(next())
			require.True(t, d.handoff)
			_, _, final, err := s.resume()
			require.NoError(t, err)
			require.Empty(t, final.Failure)
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Len(t, strings.Split(strings.TrimSpace(string(data)), "\n"), len(hosts))
			for _, fingerprint := range fingerprints {
				var k ssh.PublicKey
				_, _, k, _, data, err = ssh.ParseKnownHosts(data)
				require.NoError(t, err)
				require.Equal(t, fingerprint, ssh.FingerprintSHA256(k))
			}
		})
	}
}

func TestHostKeyDirectTerminal(t *testing.T) {
	const helper = "TSSH_TEST_DIRECT_HOST_KEY"
	if os.Getenv(helper) == "1" {
		require.NoError(t, askHostKey("direct:22", "", testPublicKey(t), false))
		return
	}
	master, tty, err := pty.Open()
	if errors.Is(err, pty.ErrUnsupported) {
		t.Skip("requires a pseudo-terminal")
	}
	require.NoError(t, err)
	defer master.Close()
	defer tty.Close()
	require.NoError(t, pty.Setsize(tty, &pty.Winsize{Cols: 90, Rows: 24}))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHostKeyDirectTerminal$")
	cmd.Env = append(os.Environ(), helper+"=1")
	cmd.Stdin, cmd.Stderr = tty, tty
	require.NoError(t, cmd.Start())
	tty.Close()
	var output strings.Builder
	buf := make([]byte, 4096)
	for !strings.Contains(output.String(), "SHA256:") {
		n, err := master.Read(buf)
		require.NoError(t, err, output.String())
		output.Write(buf[:n])
	}
	_, err = master.WriteString("\t\r")
	require.NoError(t, err)
	require.NoError(t, cmd.Wait(), output.String())
	require.Contains(t, ansi.Strip(output.String()), "信任此主机密钥")
}
