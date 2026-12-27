package tssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

const captureTestPath = "TSSH_TEST_CAPTURE_SESSION"

func TestCaptureSessionHelper(t *testing.T) {
	if path := os.Getenv(captureTestPath); path != "" {
		os.Exit(TsshMain([]string{promptCaptureArg, "work", "-F", path}))
	}
}

func TestCaptureLocalCommandHelper(t *testing.T) {
	if path := os.Getenv(captureTestPath); path != "" {
		require.NoError(t, os.WriteFile(path+".ran", nil, 0600))
	}
}

func TestCaptureInterrupt(t *testing.T) {
	const helper = "TSSH_TEST_IGNORE_INTERRUPT"
	if os.Getenv(helper) == "1" {
		signal.Ignore(os.Interrupt)
		_, _ = os.Stdout.WriteString("ready")
		time.Sleep(30 * time.Second)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCaptureInterrupt$")
	cmd.Env = append(os.Environ(), helper+"=1")
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	var ready [5]byte
	_, err = io.ReadFull(out, ready[:])
	require.NoError(t, err)
	require.Equal(t, "ready", string(ready[:]))
	signals := make(chan os.Signal, 1)
	signals <- os.Interrupt
	code, quit, err := waitSessionProcess(cmd, signals, true)
	require.NoError(t, err)
	require.NoError(t, ctx.Err(), "child was stopped only by the test deadline")
	require.False(t, quit)
	require.Equal(t, kExitCodeSignalKill, code)
	require.NotNil(t, cmd.ProcessState)
}

func TestCaptureSession(t *testing.T) {
	isolatedLoginHome(t)
	for _, mode := range []string{"interactive", "rejected", "no questions"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCaptureSessionHelper$")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			server := &ssh.ServerConfig{NoClientAuth: mode == "no questions", MaxAuthTries: 1}
			if !server.NoClientAuth {
				master, tty, err := pty.Open()
				if errors.Is(err, pty.ErrUnsupported) {
					t.Skip("manual input requires a pseudo-terminal")
				}
				require.NoError(t, err)
				defer master.Close()
				defer tty.Close()
				cmd.Stdin = tty
				_, err = master.WriteString("manual-first\nmanual-second\n")
				require.NoError(t, err)
				server.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
					replies, err := ask("test", "instruction", []string{"code:", "code: "}, []bool{false, false})
					if err != nil {
						return nil, err
					}
					if len(replies) != 2 || replies[0] != "manual-first" || replies[1] != "manual-second" {
						return nil, errors.New("expected manual input for both questions")
					}
					if mode == "rejected" {
						return nil, errors.New("declined")
					}
					return nil, nil
				}
			}
			target := serveTestSSH(t, nil, server, "")
			_, port, err := net.SplitHostPort(target)
			require.NoError(t, err)
			path := filepath.Join(t.TempDir(), "config.yaml")
			localCommand := fmt.Sprintf(`"%s" -test.run=^TestCaptureLocalCommandHelper$`, filepath.ToSlash(os.Args[0]))
			saved := fmt.Sprintf(`version: 1
hosts:
  - name: work
    host: 127.0.0.1
    port: %s
    user: saved
    preferred_authentications: keyboard-interactive
    answers: [{answer: old-first}, {question: 'code: ', answer: old-second}]
    strict_host_key_checking: accept-new
    user_known_hosts_files: [%q]
    global_known_hosts_files: [none]
    permit_local_command: true
    local_command: %q
`, port, filepath.ToSlash(path+".hosts"), localCommand)
			require.NoError(t, os.WriteFile(path, []byte(saved), 0600))
			draft := strings.Replace(saved, "user: saved", "user: trial", 1)
			// Exercise a draft larger than a pipe buffer before terminal handoff.
			draft += "#" + strings.Repeat("x", 128<<10) + "\n"
			cmd.Env = append(os.Environ(), captureTestPath+"="+path)
			s, err := startCaptureSession(cmd, []byte(draft))
			require.NoError(t, err)
			defer func() {
				if s.cmd.ProcessState == nil {
					s.cancel()
				}
			}()
			require.Equal(t, sessionEvent{Target: "trial@" + target}, s.read())
			require.Equal(t, sessionEvent{Terminal: true}, s.read())
			code, interrupted, final, err := s.resume()
			require.NoError(t, err)
			require.False(t, interrupted)
			if mode == "rejected" {
				require.Equal(t, kExitCodeLoginFailed, code)
				require.NotEmpty(t, final.Failure)
			} else {
				// The test server rejects all shell channels.
				require.Zero(t, code, "%s %s", final.Failure, stderr.String())
				require.Empty(t, final.Failure)
			}
			if mode == "interactive" {
				want := []loginQuestion{{"code:", 1, 1}, {"code: ", 2, 1}}
				require.Equal(t, &loginQuestions{Path: path, Alias: "work", User: "trial", Addr: target, Items: want}, final.Questions)
			} else {
				require.Nil(t, final.Questions)
			}
			require.NoFileExists(t, path+".ran")
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, saved, string(data))
		})
	}
}
