package tssh

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"trzsz-ssh/internal/forward"
)

func newExitStatusTestClient(t *testing.T, requestType string, status uint32) SshClient {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(privateKey)
	require.NoError(t, err)
	serverConfig := &ssh.ServerConfig{NoClientAuth: true}
	serverConfig.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		serverConn, err := listener.Accept()
		if err != nil {
			return
		}
		server, channels, requests, err := ssh.NewServerConn(serverConn, serverConfig)
		if err != nil {
			return
		}
		defer server.Close()
		go ssh.DiscardRequests(requests)
		for request := range channels {
			if request.ChannelType() != "session" {
				_ = request.Reject(ssh.UnknownChannelType, "unexpected channel")
				continue
			}
			channel, channelRequests, err := request.Accept()
			if err != nil {
				return
			}
			for channelRequest := range channelRequests {
				if channelRequest.Type != requestType {
					_ = channelRequest.Reply(false, nil)
					continue
				}
				_ = channelRequest.Reply(true, nil)
				_, _ = channel.Write([]byte("remote output"))
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
				_ = channel.Close()
				return
			}
		}
	}()
	clientConn, err := net.Dial("tcp", listener.Addr().String())
	require.NoError(t, err)
	conn, channels, requests, err := ssh.NewClientConn(clientConn, "test-host:22", &ssh.ClientConfig{
		User:            "test",
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	require.NoError(t, err)
	client := sshNewClient(conn, channels, requests)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestRemoteExitStatus(t *testing.T) {
	for _, method := range []string{"Wait", "Run", "Output", "CombinedOutput"} {
		t.Run(method, func(t *testing.T) {
			client := newExitStatusTestClient(t, "exec", 42)
			session, err := client.NewSession()
			require.NoError(t, err)
			defer session.Close()
			var output []byte
			switch method {
			case "Wait":
				require.NoError(t, session.Start("false"))
				err = session.Wait()
			case "Run":
				err = session.Run("false")
			case "Output":
				output, err = session.Output("false")
			case "CombinedOutput":
				output, err = session.CombinedOutput("false")
			}
			var exitErr *ssh.ExitError
			require.ErrorAs(t, err, &exitErr)
			require.Equal(t, 42, exitErr.ExitStatus())
			assert.Equal(t, 42, session.GetExitCode())
			if method == "Output" || method == "CombinedOutput" {
				assert.Equal(t, "remote output", string(output))
			}
		})
	}
}

func TestRedrawDuringWindowChange(t *testing.T) {
	client := newExitStatusTestClient(t, "unused", 0)
	session, err := client.NewSession()
	require.NoError(t, err)
	defer session.Close()
	require.NoError(t, session.WindowChange(24, 80))

	var wg sync.WaitGroup
	wg.Go(func() { session.RedrawScreen() })
	for width := 81; width <= 120; width++ {
		require.NoError(t, session.WindowChange(24, width))
		_ = session.GetTerminalWidth()
	}
	wg.Wait()
	require.Equal(t, 120, session.GetTerminalWidth())
}

func TestRemoteExitDuringStdinForward(t *testing.T) {
	client := newExitStatusTestClient(t, "exec", 0)
	session, err := client.NewSession()
	require.NoError(t, err)
	in, err := session.StdinPipe()
	require.NoError(t, err)
	conn := &sshConnection{client: client, session: session, serverIn: in}
	require.NoError(t, session.Start("true"))
	input := bytes.NewReader(make([]byte, 1<<20))
	var wg sync.WaitGroup
	wg.Go(func() { forwardInput(input, in, false, 0, 0, conn) })
	code := conn.waitUntilExit()
	conn.Close()
	wg.Wait()
	require.Zero(t, code)
}

func TestDoWithTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		require.NoError(t, doWithTimeout(func() error { return nil }, time.Second))
		require.ErrorIs(t, doWithTimeout(func() error { return io.ErrClosedPipe }, time.Second), io.ErrClosedPipe)

		release := make(chan struct{})
		defer close(release)
		start := time.Now()
		err := doWithTimeout(func() error {
			<-release
			return nil
		}, time.Second)
		require.EqualError(t, err, "timeout exceeded 1s")
		require.Equal(t, time.Second, time.Since(start))
	})
}

type blockedStdinClient struct {
	SshClient
	input *io.PipeReader
}

func (c *blockedStdinClient) Close() error { return c.input.Close() }

func TestSessionShutdownInterruptsBlockedStdin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		defer reader.Close()
		in := &sessionInput{pipe: writer}
		conn := &sshConnection{client: &blockedStdinClient{input: reader}, serverIn: in}
		done := make(chan struct{})
		go func() {
			defer close(done)
			forwardInput(bytes.NewReader([]byte("input")), in, false, 0, 0, conn)
		}()
		synctest.Wait()
		go conn.Close()
		synctest.Wait()
		select {
		case <-done:
			_, err := in.Write([]byte("late input"))
			require.ErrorIs(t, err, io.ErrClosedPipe)
		default:
			t.Fatal("connection close did not interrupt a blocked stdin write")
		}
	})
}

func TestSubsystemReturnsRemoteStatusWithoutStdinEOF(t *testing.T) {
	client := newExitStatusTestClient(t, "subsystem", 42)
	stdin, stdinWriter, err := os.Pipe()
	require.NoError(t, err)
	stdout, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	require.NoError(t, err)
	stderr, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	require.NoError(t, err)
	previousStdin, previousStdout, previousStderr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = stdin, stdout, stderr
	defer func() {
		os.Stdin, os.Stdout, os.Stderr = previousStdin, previousStdout, previousStderr
		_ = stdinWriter.Close()
		_ = stdin.Close()
		_ = stdout.Close()
		_ = stderr.Close()
	}()
	type result struct {
		code int
		err  error
	}
	done := make(chan result, 1)
	go func() {
		code, err := subsystemForward(client, "sftp")
		done <- result{code, err}
	}()
	select {
	case result := <-done:
		require.NoError(t, result.err)
		assert.Equal(t, 42, result.code)
	case <-time.After(2 * time.Second):
		_ = stdinWriter.Close()
		t.Fatal("subsystem waited for stdin EOF after the remote exit")
	}
	_, err = stdout.WriteString("still open")
	require.NoError(t, err)
	_, err = stderr.WriteString("still open")
	require.NoError(t, err)
}

func TestExitOnForwardFailure(t *testing.T) {
	previousConfig := userConfig
	userConfig = &tsshConfig{}
	defer func() { userConfig = previousConfig }()
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer occupied.Close()
	bindAddr := "127.0.0.1"
	port := occupied.Addr().(*net.TCPAddr).Port
	rule := &forward.Rule{
		Argument: "127.0.0.1:" + strconv.Itoa(port) + ":127.0.0.1:22",
		BindAddr: &bindAddr, BindPort: port, DestHost: "127.0.0.1", DestPort: 22,
	}
	args := &sshArgs{Destination: "test-host", LocalForward: forwardArgs{cfgs: []*forward.Rule{rule}},
		Option: sshOption{options: map[string][]string{"exitonforwardfailure": {"yes"}}}}
	connection := &sshConnection{param: &sshParam{args: args}}
	require.Error(t, sshPortForward(connection))
	args.Option.options["exitonforwardfailure"] = []string{"no"}
	require.NoError(t, sshPortForward(connection))
}
