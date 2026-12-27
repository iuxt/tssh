/*
MIT License

Copyright (c) 2023-2026 The Trzsz SSH Authors.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

package tssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	kX11ChannelType   = "x11"
	kX11RequestName   = "x11-req"
	kAgentChannelType = "auth-agent@openssh.com"
	kAgentRequestName = "auth-agent-req@openssh.com"
)

// SshClient implements a traditional SSH client that supports shells,
// subprocesses, TCP port/streamlocal forwarding and tunneled dialing.
type SshClient interface {

	// Wait blocks until the connection has shut down. A keepalive timeout
	// returns an error matching os.ErrDeadlineExceeded.
	Wait() error

	// Close closes the underlying network connection.
	Close() error

	// NewSession opens a new Session for this client.
	NewSession() (SshSession, error)

	// DialTimeout initiates a connection to the addr from the remote host.
	DialTimeout(network, addr string, timeout time.Duration) (net.Conn, error)

	// Listen requests the remote peer to open a listening socket on addr.
	Listen(network, addr string) (net.Listener, error)

	// HandleChannelOpen returns a channel on which NewChannel requests
	// for the given type are sent. If the type already is being handled,
	// nil is returned. The channel is closed when the connection is closed.
	HandleChannelOpen(channelType string) <-chan ssh.NewChannel

	// SendRequest sends a global request, and returns the reply.
	SendRequest(name string, wantReply bool, payload []byte) (bool, []byte, error)
}

// SshSession represents a connection to a remote command or shell.
type SshSession interface {

	// Wait waits for the remote command to exit.
	Wait() error

	// Close closes the underlying network connection.
	Close() error

	// Shell starts a login shell on the remote host.
	Shell() error

	// Run runs cmd on the remote host.
	Run(cmd string) error

	// Start runs cmd on the remote host.
	Start(cmd string) error

	// WindowChange informs the remote host about a terminal window dimension
	// change to height rows and width columns.
	WindowChange(height, width int) error

	// Setenv sets an environment variable that will be applied to any
	// command executed by Shell or Run.
	Setenv(name, value string) error

	// StdinPipe returns a pipe that will be connected to the
	// remote command's standard input when the command starts.
	StdinPipe() (io.WriteCloser, error)

	// StdoutPipe returns a pipe that will be connected to the
	// remote command's standard output when the command starts.
	StdoutPipe() (io.Reader, error)

	// StderrPipe returns a pipe that will be connected to the
	// remote command's standard error when the command starts.
	StderrPipe() (io.Reader, error)

	// Output runs cmd on the remote host and returns its standard output.
	Output(cmd string) ([]byte, error)

	// CombinedOutput runs cmd on the remote host and returns its combined
	// standard output and standard error.
	CombinedOutput(cmd string) ([]byte, error)

	// RequestPty requests the association of a pty with the session on the remote host.
	RequestPty(term string, height, width int, termmodes ssh.TerminalModes) error

	// SendRequest sends an out-of-band channel request on the SSH channel
	// underlying the session.
	SendRequest(name string, wantReply bool, payload []byte) (bool, error)

	// RequestSubsystem requests the association of a subsystem with the session on the remote host.
	// A subsystem is a predefined command that runs in the background when the ssh session is initiated
	RequestSubsystem(subsystem string) error

	// RedrawScreen clear and redraw the screen right now
	RedrawScreen()

	// GetTerminalWidth returns the width of the terminal
	GetTerminalWidth() int

	// GetExitCode returns exit code if exists
	GetExitCode() int
}

// SshArgs specifies the arguments to log in to the remote server.
type SshArgs struct {

	// Destination specifies the remote server to log in to.
	// e.g., alias in ~/.tssh/config.yaml, [user@]hostname[:port].
	Destination string

	// IPv4Only forces ssh to use IPv4 addresses only
	IPv4Only bool

	// IPv6Only forces ssh to use IPv6 addresses only
	IPv6Only bool

	// Port to connect to on the remote host
	Port int

	// LoginName specifies the user to log in as on the remote machine
	LoginName string

	// Identity selects the identity (private key) for public key authentication
	Identity []string

	// CipherSpec specifies the cipher for encrypting the session
	CipherSpec string

	// ConfigFile specifies the YAML configuration file
	ConfigFile string

	// ProxyJump specifies the jump hosts separated by comma characters
	ProxyJump string

	// Option gives options in the format used in the configuration file
	Option map[string][]string

	// Debug causes ssh to print debugging messages about its progress
	Debug bool
}

// Each library login owns its configuration and its entire jump chain.
// Registration finishes before the client is published to the caller.
type loginResources struct {
	config     *tsshConfig
	afterLogin []func()
	onClose    []func()
}

func runCleanup(funcs []func()) {
	for i := len(funcs) - 1; i >= 0; i-- {
		funcs[i]()
	}
}

// Library log levels are scoped to the connection, independent of the CLI.
func (args *sshArgs) debug(format string, values ...any) {
	if args.library == nil {
		debug(format, values...)
	} else if args.Debug {
		fmt.Fprintf(os.Stderr, "debug: "+format+"\n", values...)
	}
}

func (args *sshArgs) warning(format string, values ...any) {
	if args.library == nil {
		warning(format, values...)
	} else if !args.quiet {
		fmt.Fprintf(os.Stderr, "Warning: "+format+"\n", values...)
	}
}

func (args *sshArgs) onDisconnect(f func()) {
	if r := args.library; r != nil {
		r.onClose = append(r.onClose, f)
	} else {
		addOnExitFunc(f)
	}
}

// SshLogin logs in to the remote server and creates a Client.
func SshLogin(args *SshArgs) (SshClient, error) {
	options := make(map[string][]string)
	for key, values := range args.Option {
		name := strings.ToLower(key)
		if _, ok := options[name]; ok {
			return nil, fmt.Errorf("option %s is repeated", name)
		}
		options[name] = append([]string(nil), values...)
	}
	cfg, err := newUserConfig(args.ConfigFile)
	if err != nil {
		return nil, err
	}
	r := &loginResources{config: cfg}
	sshConn, err := sshConnect(&sshArgs{
		library:     r,
		NoCommand:   true,
		Destination: args.Destination,
		IPv4Only:    args.IPv4Only,
		IPv6Only:    args.IPv6Only,
		Port:        args.Port,
		LoginName:   args.LoginName,
		Identity:    multiStr{append([]string(nil), args.Identity...)},
		CipherSpec:  args.CipherSpec,
		ConfigFile:  args.ConfigFile,
		ProxyJump:   args.ProxyJump,
		Option:      sshOption{options},
		Debug:       args.Debug,
	})
	if err != nil {
		runCleanup(r.onClose)
		return nil, err
	}
	return sshConn.client, nil
}

type sshConnection struct {
	client    SshClient
	session   SshSession
	exitChan  chan int
	serverIn  io.WriteCloser
	serverOut io.Reader
	serverErr io.Reader
	param     *sshParam
	cmd       string
	tty       bool
	closed    atomic.Bool
	closeOnce sync.Once
	exitMu    sync.Mutex
	exited    bool

	isTransferringFiles func() bool
}

func (c *sshConnection) Close() {
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		// A signal or keepalive timeout can arrive during session setup or
		// with a write blocked on the SSH window. Closing the transport
		// interrupts all channels without sending a competing stdin EOF.
		if c.client != nil {
			_ = c.client.Close()
		}
	})
}

func (c *sshConnection) waitUntilExit() int {
	done := make(chan int, 1)
	go func() {
		defer close(done)

		err := c.session.Wait()
		c.exitMu.Lock()
		if err != nil && enableWarningLogging && !c.exited {
			var msg string
			switch e := err.(type) {
			case *ssh.ExitError:
				msg = e.String()
			case *ssh.ExitMissingError:
				msg = "Connection lost: possible network interruption"
			default:
				msg = fmt.Sprintf("Connection error: %v", err)
			}

			if isTerminal && c.tty {
				_, _ = os.Stderr.Write([]byte("\n\r")) // make the top message still visible after exiting
			}
			warning("%s", msg)
		}

		c.exitMu.Unlock()
		done <- c.session.GetExitCode()
	}()

	select {
	case code := <-c.exitChan:
		debug("force exit with code: %d", code)
		return code
	case code := <-done:
		debug("session wait completed with code: %d", code)
		return code
	}
}

func (c *sshConnection) forceExit(code int, msg string) {
	c.exitMu.Lock()
	if c.exited {
		c.exitMu.Unlock()
		return
	}
	c.exited = true
	if enableWarningLogging {
		if isTerminal && c.tty {
			if isRunningTmuxIntegration() {
				detachTmuxIntegration()
			}
			_, _ = os.Stderr.Write([]byte("\n\r")) // make the top message still visible after exiting
		}
		warning("%s", msg)
	}
	c.exitMu.Unlock()

	go func() {
		time.Sleep(200 * time.Millisecond)
		if enableDebugLogging && debugCleanuped.Load() {
			debugCleanupWG.Wait()
			// the process is expected to exit before sleep returns
			time.Sleep(100 * time.Millisecond)
		}

		debug("closing did not trigger a normal exit")
		c.exitChan <- code

		go func() {
			time.Sleep(300 * time.Millisecond)
			if enableDebugLogging && debugCleanuped.Load() {
				debugCleanupWG.Wait()
				// the process is expected to exit before sleep returns
				time.Sleep(100 * time.Millisecond)
			}

			debug("force exit due to normal exit timeout")
			_, _ = doWithTimeout(func() (int, error) { cleanupOnClose(); return 0, nil }, 50*time.Millisecond)
			_, _ = doWithTimeout(func() (int, error) { cleanupOnExit(); return 0, nil }, 300*time.Millisecond)
			if enableDebugLogging {
				cleanupDebugResources()
			}
			os.Exit(kExitCodeForceExit)
		}()
	}()

	c.Close()
}

type sshSessionWrapper struct {
	*ssh.Session
	sizeMu   sync.Mutex
	height   int
	width    int
	exitCode atomic.Int64
}

// Session.Run, Output and CombinedOutput use ssh.Session.Wait internally,
// bypassing this wrapper's Wait. Record their results at the same boundary.
func (s *sshSessionWrapper) recordExitStatus(err error) error {
	var exitErr *ssh.ExitError
	switch {
	case err == nil:
		s.exitCode.Store(0)
	case errors.As(err, &exitErr) && exitErr.ExitStatus() > 0:
		s.exitCode.Store(int64(exitErr.ExitStatus()))
	default:
		s.exitCode.Store(255)
	}
	return err
}

func (s *sshSessionWrapper) Wait() error {
	return s.recordExitStatus(s.Session.Wait())
}

func (s *sshSessionWrapper) Run(cmd string) error {
	return s.recordExitStatus(s.Session.Run(cmd))
}

func (s *sshSessionWrapper) Output(cmd string) ([]byte, error) {
	out, err := s.Session.Output(cmd)
	return out, s.recordExitStatus(err)
}

func (s *sshSessionWrapper) CombinedOutput(cmd string) ([]byte, error) {
	out, err := s.Session.CombinedOutput(cmd)
	return out, s.recordExitStatus(err)
}

// The transfer filter and terminal keepalive can write from different
// goroutines. SSH channel writes and CloseWrite must be serialized.
type sessionInput struct {
	mu   sync.Mutex
	pipe io.WriteCloser
}

func (in *sessionInput) Write(p []byte) (int, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.pipe == nil {
		return 0, io.ErrClosedPipe
	}
	return in.pipe.Write(p)
}

func (in *sessionInput) Close() error {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.pipe == nil {
		return nil
	}
	err := in.pipe.Close()
	in.pipe = nil
	return err
}

func (s *sshSessionWrapper) StdinPipe() (io.WriteCloser, error) {
	pipe, err := s.Session.StdinPipe()
	if err != nil {
		return nil, err
	}
	return &sessionInput{pipe: pipe}, nil
}

func (s *sshSessionWrapper) RequestPty(term string, height, width int, termmodes ssh.TerminalModes) error {
	s.sizeMu.Lock()
	defer s.sizeMu.Unlock()
	s.height, s.width = height, width
	return s.Session.RequestPty(term, height, width, termmodes)
}

func (s *sshSessionWrapper) WindowChange(height, width int) error {
	s.sizeMu.Lock()
	defer s.sizeMu.Unlock()
	s.height, s.width = height, width
	return s.Session.WindowChange(height, width)
}

func (s *sshSessionWrapper) RedrawScreen() {
	// Keep the temporary size and its restore together so the restore
	// cannot overwrite a newer terminal resize.
	s.sizeMu.Lock()
	defer s.sizeMu.Unlock()
	if s.height <= 0 || s.width <= 0 {
		return
	}
	_ = s.Session.WindowChange(s.height, s.width+1)
	time.Sleep(10 * time.Millisecond) // fix redraw issue in `screen`
	_ = s.Session.WindowChange(s.height, s.width)
}

func (s *sshSessionWrapper) GetTerminalWidth() int {
	s.sizeMu.Lock()
	defer s.sizeMu.Unlock()
	return s.width
}

func (s *sshSessionWrapper) GetExitCode() int {
	return int(s.exitCode.Load())
}

type sshClientWrapper struct {
	client   *ssh.Client
	done     chan struct{}
	stopOnce sync.Once
	onClose  func()
	timedOut atomic.Bool
}

func (c *sshClientWrapper) stop(timeout bool) {
	c.stopOnce.Do(func() {
		c.timedOut.Store(timeout)
		close(c.done)
	})
}

func (c *sshClientWrapper) cleanup() {
	if c.onClose != nil {
		c.onClose()
	}
}

func (c *sshClientWrapper) Wait() error {
	err := c.client.Wait()
	c.stop(false)
	c.cleanup()
	if c.timedOut.Load() {
		return fmt.Errorf("SSH keepalive: %w", os.ErrDeadlineExceeded)
	}
	return err
}

func (c *sshClientWrapper) Close() error {
	c.stop(false)
	// Close the target before tearing down the transports it depends on.
	defer c.cleanup()
	_, err := doWithTimeout(func() (int, error) { return 0, c.client.Close() }, 300*time.Millisecond)
	return err
}

func (c *sshClientWrapper) NewSession() (SshSession, error) {
	session, err := c.client.NewSession()
	if err != nil {
		return nil, err
	}
	return &sshSessionWrapper{Session: session}, nil
}

func (c *sshClientWrapper) OpenChannel(channelType string, extra []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	return c.client.OpenChannel(channelType, extra)
}

func (c *sshClientWrapper) DialTimeout(network, addr string, timeout time.Duration) (conn net.Conn, err error) {
	if timeout > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		return c.client.DialContext(ctx, network, addr)
	} else {
		return c.client.Dial(network, addr)
	}
}

func (c *sshClientWrapper) Listen(network, addr string) (net.Listener, error) {
	return c.client.Listen(network, addr)
}

func (c *sshClientWrapper) HandleChannelOpen(channelType string) <-chan ssh.NewChannel {
	return c.client.HandleChannelOpen(channelType)
}

func (c *sshClientWrapper) SendRequest(name string, wantReply bool, payload []byte) (bool, []byte, error) {
	return c.client.SendRequest(name, wantReply, payload)
}

func sshNewClient(c ssh.Conn, chans <-chan ssh.NewChannel, reqs <-chan *ssh.Request) *sshClientWrapper {
	client := ssh.NewClient(c, chans, reqs)
	return &sshClientWrapper{client: client, done: make(chan struct{})}
}
