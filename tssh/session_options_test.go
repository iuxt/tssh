package tssh

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

func TestGatewayPortsOptionPrecedence(t *testing.T) {
	editorTestPrompt(t, "version: 1\nhosts:\n  - {name: a, gateway_ports: true}\n  - {name: b, gateway_ports: false}\n")
	a := &sshArgs{Destination: "a"}
	require.True(t, isGatewayPorts(a))
	require.NoError(t, a.Option.UnmarshalText([]byte("GatewayPorts=no")))
	require.False(t, isGatewayPorts(a))
	a.Gateway = true
	require.True(t, isGatewayPorts(a))
	b := &sshArgs{Destination: "b"}
	require.False(t, isGatewayPorts(b))
	require.NoError(t, b.Option.UnmarshalText([]byte("GatewayPorts=yes")))
	require.True(t, isGatewayPorts(b))
	loopback := "127.0.0.1"
	listeners := listenOnLocalTCP(isGatewayPorts(b), &loopback, "0", "test", false, 0177)
	defer cleanupOnClose()
	require.Len(t, listeners, 1)
	require.True(t, listeners[0].Addr().(*net.TCPAddr).IP.IsLoopback())
}

func TestWindowsRedirectedBytes(t *testing.T) {
	raw := []byte{0, 13, 10, 10, 255}
	for _, split := range []bool{false, true} {
		reader := func(b []byte) io.Reader {
			r := bytes.NewReader(b)
			if split {
				return iotest.OneByteReader(r)
			}
			return r
		}
		in, out := new(expectBufferCloser), new(expectBufferCloser)
		forwardInput(reader(raw), in, true, 0, 0, &sshConnection{})
		require.Equal(t, raw, in.Bytes())
		forwardOutput(reader(in.Bytes()), out, true, false)
		require.Equal(t, raw, out.Bytes())
	}
}

func TestSelectedAliasKeepsLiteralDestination(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\nhosts:\n  - {name: demo@prod, host: saved.example, user: configured, port: 1234}\n  - {name: \"demo:2345\", host: saved.example, user: configured, port: 1234}\n")
	require.Len(t, p.hosts, 2)
	for _, host := range p.hosts {
		param, err := getSshParam(&sshArgs{Destination: host.Alias, selectedAlias: true}, false)
		require.NoError(t, err)
		require.Equal(t, "saved.example:1234", param.addr)
		require.Equal(t, "configured", param.user)
	}
	for _, dest := range []string{"demo@prod:1234", "demo@[::1]:1234"} {
		param, err := getSshParam(&sshArgs{Destination: dest}, false)
		require.NoError(t, err)
		require.Equal(t, "demo", param.user)
		require.Equal(t, strings.TrimPrefix(dest, "demo@"), param.addr)
	}
}

func TestProxyJumpCycleAndDepth(t *testing.T) {
	for _, tc := range []struct{ config, chain string }{
		{"defaults: {proxy_jump: jump}", "prod -> jump -> jump"},
		{"hosts: [{name: prod, proxy_jump: jump},{name: jump, proxy_jump: prod}]", "prod -> jump -> prod"},
		{"hosts: [{name: prod, proxy_jump: prod}]", "prod -> prod"},
	} {
		_, path := editorTestPrompt(t, "version: 1\n"+tc.config)
		_, err := SshLogin(&SshArgs{Destination: "prod", ConfigFile: path})
		require.ErrorContains(t, err, tc.chain)
	}
	path := []string{"target"}
	for i := range 32 {
		next := fmt.Sprintf("jump:%d", i+1)
		require.NoError(t, checkProxyJump(path, next))
		path = append(path, next)
	}
	require.ErrorContains(t, checkProxyJump(path, "last"), "too many hops")
}

type ptyTestSession struct {
	SshSession
	sizes [][2]int
}

func (s *ptyTestSession) StdinPipe() (io.WriteCloser, error) { return nil, nil }
func (s *ptyTestSession) StdoutPipe() (io.Reader, error)     { return nil, nil }
func (s *ptyTestSession) StderrPipe() (io.Reader, error)     { return nil, nil }
func (s *ptyTestSession) Setenv(string, string) error        { return nil }
func (s *ptyTestSession) RequestPty(_ string, h, w int, _ ssh.TerminalModes) error {
	s.sizes = append(s.sizes, [2]int{w, h})
	return nil
}

type ptyTestClient struct {
	SshClient
	session *ptyTestSession
}

func (c *ptyTestClient) NewSession() (SshSession, error) { return c.session, nil }

func TestRequestTTYOnRedirectedInput(t *testing.T) {
	previous := isTerminal
	defer func() { isTerminal = previous }()
	isTerminal = false
	editorTestPrompt(t, "version: 1\nhosts:\n  - {name: forced, request_tty: force}\n  - {name: normal, request_tty: yes}\n")
	for _, host := range []string{"forced", "normal"} {
		session := new(ptyTestSession)
		param := &sshParam{args: &sshArgs{Destination: host}}
		_, tty, err := parseCmdAndTTY(param)
		require.NoError(t, err)
		require.NoError(t, openSession(&sshConnection{client: &ptyTestClient{session: session}, param: param, tty: tty}))
		if host == "forced" {
			require.Equal(t, [][2]int{{80, 24}}, session.sizes)
		} else {
			require.Empty(t, session.sizes)
		}
	}
}

func TestDeleteHostLeavesProfileAndDefaults(t *testing.T) {
	p, path := editorTestPrompt(t, "version: 1\ndefaults: {port: 2222}\nprofiles: {base: {user: first}}\nhosts: [{name: a, profile: base}]")
	require.Len(t, p.hosts, 1)
	require.Equal(t, "2222", p.currentHost().Port)
	require.Equal(t, "first", p.currentHost().User)
	pressPrompt(p, "delete")
	pressPrompt(p, "y")
	require.Empty(t, p.hosts)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(content), "profiles:")
	require.Equal(t, "2222", getConfig("a", "Port"))
}
