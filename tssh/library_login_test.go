package tssh

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

type quietServerConn struct {
	net.Conn
	silent atomic.Bool
}

func (c *quietServerConn) Write(data []byte) (int, error) {
	if c.silent.Load() {
		return len(data), nil
	}
	return c.Conn.Write(data)
}

func testLoginArgs(t *testing.T, addr string) *SshArgs {
	t.Helper()
	host, port, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "config")
	config := fmt.Sprintf(`version: 1
hosts:
  - name: target
    host: %s
    port: %s
defaults:
  user: test
  password: dummy
  preferred_authentications: password
  strict_host_key_checking: accept-new
  user_known_hosts_files: [%q]
  global_known_hosts_files: [none]
  server_alive_interval: 1
  server_alive_count_max: 1
  connect_timeout: 3
`, host, port, filepath.ToSlash(path+".hosts"))
	require.NoError(t, os.WriteFile(path, []byte(config), 0600))
	return &SshArgs{Destination: "target", ConfigFile: path}
}

func isolatedLoginHome(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

func TestConcurrentLibraryLogins(t *testing.T) {
	isolatedLoginHome(t)
	previous, home := userConfig, userHomeDir
	connections := make(chan *quietServerConn, 1)
	addresses := []string{
		handshakeTestServer(t, func(c net.Conn) net.Conn {
			conn := &quietServerConn{Conn: c}
			connections <- conn
			return conn
		}),
		handshakeTestServer(t, nil),
		handshakeTestServer(t, nil),
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	args := make([]*SshArgs, len(addresses))
	clients := make([]SshClient, len(addresses))
	errs := make([]error, len(addresses))
	for i, addr := range addresses {
		args[i] = testLoginArgs(t, addr)
		args[i].Debug = i == 1
		wg.Go(func() {
			<-start
			clients[i], errs[i] = SshLogin(args[i])
		})
	}
	close(start)
	wg.Wait()
	for i, client := range clients {
		require.NoError(t, errs[i])
		t.Cleanup(func() { _ = client.Close() })
		remote := client.(*sshClientWrapper).client.RemoteAddr().(*net.TCPAddr)
		require.Equal(t, addresses[i], remote.String())
		data, err := os.ReadFile(args[i].ConfigFile + ".hosts")
		require.NoError(t, err)
		require.Contains(t, string(data), fmt.Sprintf("[127.0.0.1]:%d", remote.Port))
	}
	require.Same(t, previous, userConfig)
	require.Equal(t, home, userHomeDir)
	closed := clients[2].(*sshClientWrapper)
	require.NoError(t, closed.Close())
	select {
	case <-closed.done:
	default:
		t.Fatal("Close did not stop keepalive")
	}
	(<-connections).silent.Store(true)
	done := make(chan error, 1)
	go func() { done <- clients[0].Wait() }()
	select {
	case err := <-done:
		require.ErrorIs(t, err, os.ErrDeadlineExceeded)
	case <-time.After(4 * time.Second):
		t.Fatal("traffic on another connection prevented timeout")
	}
	// Keep the process alive beyond a second interval after normal close.
	time.Sleep(1100 * time.Millisecond)
	require.False(t, closed.timedOut.Load())
	_, _, err := clients[1].SendRequest("still-alive", true, nil)
	require.NoError(t, err)
}

func TestLibraryPeerDisconnectStopsKeepalive(t *testing.T) {
	isolatedLoginHome(t)
	server := make(chan net.Conn, 1)
	addr := handshakeTestServer(t, func(c net.Conn) net.Conn { server <- c; return c })
	client, err := SshLogin(testLoginArgs(t, addr))
	require.NoError(t, err)
	defer client.Close()
	require.NoError(t, (<-server).Close())
	select {
	case <-client.(*sshClientWrapper).done:
	case <-time.After(3 * time.Second):
		t.Fatal("peer disconnect did not stop keepalive")
	}
	require.False(t, client.(*sshClientWrapper).timedOut.Load())
}

func TestPreferredAuthenticationsOnWire(t *testing.T) {
	isolatedLoginHome(t)
	for _, tc := range []struct{ order, first string }{
		{"", "password"},
		{"password,keyboard-interactive", "password"},
		{"keyboard-interactive,password", "keyboard-interactive"},
	} {
		t.Run(tc.order, func(t *testing.T) {
			used := make(chan string, 1)
			addr := serveTestSSH(t, nil, &ssh.ServerConfig{
				PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { used <- "password"; return nil, nil },
				KeyboardInteractiveCallback: func(ssh.ConnMetadata, ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
					used <- "keyboard-interactive"
					return nil, nil
				},
			}, "")
			args := testLoginArgs(t, addr)
			if tc.order != "" {
				args.Option = map[string][]string{"PreferredAuthentications": {tc.order}}
			}
			client, err := SshLogin(args)
			require.NoError(t, err)
			defer client.Close()
			require.Equal(t, tc.first, <-used)
		})
	}
	editorTestPrompt(t, "version: 1\nhosts:\n  - {name: a, preferred_authentications: \"password,keyboard-interactive,keyboard-interactive\", password_authentication: false}\n")
	param := &sshParam{args: &sshArgs{Destination: "a"}}
	require.Len(t, getAuthMethods(param), 1)
	require.NoError(t, param.args.Option.UnmarshalText([]byte("PreferredAuthentications=password")))
	require.Empty(t, getAuthMethods(param))
}

func TestLibraryProxyJumpChain(t *testing.T) {
	isolatedLoginHome(t)
	dst := handshakeTestServer(t, nil)
	second := serveTestSSH(t, nil, nil, dst)
	first := serveTestSSH(t, nil, nil, second)
	args := testLoginArgs(t, dst)
	data, err := os.ReadFile(args.ConfigFile)
	require.NoError(t, err)
	// Both jumps share a host but have distinct ports.
	data = bytes.Replace(data, []byte("defaults:"), []byte("    proxy_jump: "+first+","+second+"\ndefaults:"), 1)
	require.NoError(t, os.WriteFile(args.ConfigFile, data, 0600))
	client, err := SshLogin(args)
	require.NoError(t, err)
	defer client.Close()
	_, _, err = client.SendRequest("multi-hop", true, nil)
	require.NoError(t, err)
	require.NoError(t, client.Close())
}
