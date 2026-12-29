//go:build !windows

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
	"bufio"
	"context"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
)

// getOpenSSH returns a usable OpenSSH binary path and its (major, minor) version.
func getOpenSSH() (string, int, int, error) {
	re := regexp.MustCompile(`OpenSSH.*?_(\d+)\.(\d+)`)

	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {

		sshPath := filepath.Join(dir, "ssh")

		info, err := os.Stat(sshPath)
		if err != nil || info.IsDir() {
			continue
		}

		out, err := exec.Command(sshPath, "-V").CombinedOutput()
		if err != nil {
			continue
		}

		matches := re.FindStringSubmatch(string(out))
		if len(matches) > 2 {
			majorVersion, minorVersion := -1, -1
			if v, err := strconv.ParseUint(matches[1], 10, 32); err == nil {
				majorVersion = int(v)
			}
			if v, err := strconv.ParseUint(matches[2], 10, 32); err == nil {
				minorVersion = int(v)
			}

			return sshPath, majorVersion, minorVersion, nil
		}
	}

	return "", 0, 0, fmt.Errorf("no usable ssh found in PATH")
}

type controlMaster struct {
	path    string
	args    []string
	cmd     *exec.Cmd
	ptmx    *os.File
	stdout  io.ReadCloser
	stderr  io.ReadCloser
	exited  atomic.Bool
	success atomic.Bool
}

func (c *controlMaster) handleStderr() {
	go func() {
		defer func() { _ = c.stderr.Close() }()
		var output []string
		scanner := bufio.NewScanner(c.stderr)
		for scanner.Scan() {
			out := scanner.Text()
			if c.success.Load() {
				continue
			}
			if strings.HasPrefix(out, "debug") {
				fmt.Fprintf(os.Stderr, "%s\r\n", out)
			} else {
				output = append(output, out)
			}
		}
		if !c.success.Load() {
			for _, out := range output {
				warning("%s", out)
			}
		}
	}()
}

func (c *controlMaster) handleStdout() <-chan error {
	doneCh := make(chan error, 1)
	go func() {
		defer func() { _ = c.stdout.Close() }()
		defer close(doneCh)
		buf := make([]byte, 1000)
		for {
			n, err := c.stdout.Read(buf)
			if err != nil || n <= 0 {
				doneCh <- fmt.Errorf("read stdout failed: %v", err)
				return
			}
			out := strings.TrimSpace(ansi.Strip(string(buf[:n])))
			if out == "" {
				continue
			}
			if out == "ok" {
				doneCh <- nil
			} else {
				doneCh <- fmt.Errorf("unexpected output from control master")
			}
			return
		}
	}()
	return doneCh
}

func (c *controlMaster) fillPassword(param *sshParam, expectCount int) (cancel context.CancelFunc) {
	var ctx context.Context
	expectTimeout := getExpectTimeout(param.args, "Ctrl")
	if expectTimeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), time.Duration(expectTimeout)*time.Second)
	} else {
		ctx, cancel = context.WithCancel(context.Background())
	}

	expect := &sshExpect{
		param: param,
		ctx:   ctx,
		pre:   "Ctrl",
		out:   make(chan []byte, 100),
	}
	go expect.wrapOutput(c.ptmx, nil, expect.out)
	go func() {
		expect.execInteractions(c.ptmx, expectCount)
		if ctx.Err() == context.DeadlineExceeded {
			warning("expect timeout after %d seconds", expectTimeout)
		}
	}()
	return
}

func (c *controlMaster) checkExit() <-chan struct{} {
	exitCh := make(chan struct{}, 1)
	go func() {
		defer close(exitCh)
		_ = c.cmd.Wait()
		c.exited.Store(true)
		if c.ptmx != nil {
			_ = c.ptmx.Close()
		}
		exitCh <- struct{}{}
	}()
	return exitCh
}

func (c *controlMaster) start(param *sshParam) error {
	takeSessionTerminal()
	var err error
	c.cmd = exec.Command(c.path, c.args...)
	expectCount := getExpectCount(param.args, "Ctrl")
	if expectCount > 0 {
		c.cmd.SysProcAttr = &syscall.SysProcAttr{
			Setsid:  true,
			Setctty: true,
		}
		pty, tty, err := pty.Open()
		if err != nil {
			return fmt.Errorf("open pty failed: %v", err)
		}
		defer func() { _ = tty.Close() }()
		c.cmd.Stdin = tty
		c.ptmx = pty
		cancel := c.fillPassword(param, expectCount)
		defer cancel()
	}
	if c.stdout, err = c.cmd.StdoutPipe(); err != nil {
		return fmt.Errorf("stdout pipe failed: %v", err)
	}
	if c.stderr, err = c.cmd.StderrPipe(); err != nil {
		return fmt.Errorf("stderr pipe failed: %v", err)
	}
	if err := c.cmd.Start(); err != nil {
		return fmt.Errorf("control master start failed: %v", err)
	}

	intCh := make(chan os.Signal, 1)
	signal.Notify(intCh, os.Interrupt)
	defer func() { signal.Stop(intCh); close(intCh) }()

	c.handleStderr()
	exitCh := c.checkExit()
	doneCh := c.handleStdout()

	defer func() {
		if !c.exited.Load() {
			param.args.onDisconnect(func() { c.quit(exitCh) })
		}
	}()

	for {
		select {
		case err := <-doneCh:
			if err != nil {
				return err
			}
			c.success.Store(true)
			return nil
		case <-exitCh:
			return fmt.Errorf("control master process exited")
		case <-intCh:
			c.quit(exitCh)
			return fmt.Errorf("user interrupt control master")
		}
	}
}

func (c *controlMaster) quit(exitCh <-chan struct{}) {
	if c.exited.Load() {
		return
	}
	_ = c.cmd.Process.Signal(syscall.SIGINT)
	timer := time.AfterFunc(500*time.Millisecond, func() {
		_ = c.cmd.Process.Kill()
	})
	select {
	case <-time.After(time.Second):
	case <-exitCh:
	}
	timer.Stop()
}

// Only native options are allowed into the child config and ssh argv.
// In particular, never forward credentials, Expect steps or tssh extensions.
func controlOption(key string) bool {
	switch strings.ToLower(key) {
	case "hostname", "user", "port", "addressfamily", "proxyjump", "proxycommand", "controlmaster", "controlpath", "controlpersist",
		"stricthostkeychecking", "preferredauthentications", "hostkeyalias", "identityagent", "ciphers", "hostkeyalgorithms", "pubkeyacceptedalgorithms",
		"macs", "kexalgorithms", "loglevel", "streamlocalbindmask", "forwardx11timeout", "xauthlocation", "canonicalizehostname", "canonicalizemaxdots",
		"connecttimeout", "serveraliveinterval", "serveralivecountmax", "identitiesonly", "passwordauthentication", "pubkeyauthentication",
		"kbdinteractiveauthentication", "gssapiauthentication", "forwardagent", "forwardx11", "forwardx11trusted", "gatewayports",
		"clearallforwardings", "exitonforwardfailure", "streamlocalbindunlink", "compression", "canonicalizefallbacklocal", "batchmode", "tcpkeepalive",
		"identityfile", "certificatefile", "userknownhostsfile", "globalknownhostsfile", "canonicaldomains", "sendenv", "setenv",
		"localforward", "remoteforward", "dynamicforward":
		return true
	}
	return false
}

func controlMasterArgs(param *sshParam, configPath string) []string {
	cmdArgs := []string{"-T", "-oRemoteCommand=none", "-oConnectTimeout=" + strconv.Itoa(int(getConnectTimeout(param.args)/time.Second))}
	cmdArgs = append(cmdArgs, "-F", configPath, "-oHostName="+param.host, "-l", param.user, "-p", param.port)

	args := param.args
	if args.Debug {
		cmdArgs = append(cmdArgs, "-v")
	}
	if args.IPv4Only {
		cmdArgs = append(cmdArgs, "-4")
	}
	if args.IPv6Only {
		cmdArgs = append(cmdArgs, "-6")
	}
	if args.Gateway {
		cmdArgs = append(cmdArgs, "-g")
	}

	if args.NoForwardAgent {
		cmdArgs = append(cmdArgs, "-a")
	} else if args.ForwardAgent {
		cmdArgs = append(cmdArgs, "-A")
	}
	if args.NoX11Forward {
		cmdArgs = append(cmdArgs, "-x")
	} else {
		if args.X11Forward {
			cmdArgs = append(cmdArgs, "-X")
		}
		if args.X11Trusted {
			cmdArgs = append(cmdArgs, "-Y")
		}
	}

	if args.CipherSpec != "" {
		cmdArgs = append(cmdArgs, "-c", args.CipherSpec)
	}
	if args.ProxyJump != "" {
		cmdArgs = append(cmdArgs, "-J", args.ProxyJump)
	}

	for _, identity := range args.Identity.values {
		cmdArgs = append(cmdArgs, "-i", identity)
	}
	for _, b := range args.DynamicForward.binds {
		cmdArgs = append(cmdArgs, "-D", b.Argument)
	}
	for _, f := range args.LocalForward.cfgs {
		cmdArgs = append(cmdArgs, "-L", f.Argument)
	}
	for _, f := range args.RemoteForward.cfgs {
		cmdArgs = append(cmdArgs, "-R", f.Argument)
	}

	for key, values := range args.Option.options {
		if !controlOption(key) {
			continue
		}
		for _, value := range values {
			cmdArgs = append(cmdArgs, fmt.Sprintf("-o%s=%s", key, value))
		}
	}

	// getSshParam has removed tssh's user@host:port syntax. Keep the alias
	// for Host matching, passing its resolved connection values above.
	cmdArgs = append(cmdArgs, args.Destination)
	// 10 seconds is enough for tssh to connect
	cmdArgs = append(cmdArgs, "echo ok; sleep 10")
	return cmdArgs
}

func writeControlOptions(out *strings.Builder, v configValues) error {
	for _, key := range slices.Sorted(maps.Keys(v)) {
		entry := v[key]
		if !controlOption(key) {
			continue
		}
		var args []string
		for _, value := range entry.values {
			if value == "" {
				continue
			}
			if strings.ContainsAny(value, "\r\n\x00") {
				return fmt.Errorf("invalid %s", entry.key)
			}
			switch key {
			case "proxycommand", "localforward", "remoteforward", "dynamicforward":
				// A command or a pair of endpoints already contains its argument separators.
			default:
				if strings.ContainsAny(value, " \t#\"'\\") {
					value = strconv.Quote(value)
				}
			}
			switch key {
			case "userknownhostsfile", "globalknownhostsfile", "canonicaldomains", "setenv", "sendenv":
				args = append(args, value)
			default:
				fmt.Fprintf(out, "  %s %s\n", entry.key, value)
			}
		}
		if len(args) > 0 {
			fmt.Fprintf(out, "  %s %s\n", entry.key, strings.Join(args, " "))
		}
	}
	return nil
}

// ProxyJump children inherit -F. Each named host gets its fully resolved
// options exactly once, even for cumulative options such as IdentityFile.
func controlConfigContent(args *sshArgs) (string, error) {
	cfg := args.settings()
	cfg.doLoadConfig()
	if cfg.loadErr != nil {
		return "", cfg.loadErr
	}
	var out strings.Builder
	var exclusions []string
	for _, h := range cfg.config.hosts {
		fmt.Fprintf(&out, "Host %s\n", h.Name)
		if err := writeControlOptions(&out, cfg.config.byName[h.Name]); err != nil {
			return "", err
		}
		exclusions = append(exclusions, "!"+h.Name)
	}
	if len(cfg.config.defaults) > 0 {
		fmt.Fprintf(&out, "Host * %s\n", strings.Join(exclusions, " "))
		if err := writeControlOptions(&out, cfg.config.defaults); err != nil {
			return "", err
		}
	}
	return out.String(), nil
}

func startControlMaster(param *sshParam, sshPath string) error {
	config, err := os.CreateTemp("", "tssh-control-*.conf")
	if err != nil {
		return err
	}
	defer os.Remove(config.Name())
	defer config.Close()
	content, err := controlConfigContent(param.args)
	if err != nil {
		return err
	}
	if err := writeAll(config, []byte(content)); err != nil {
		return err
	}
	if err := config.Close(); err != nil {
		return err
	}
	cmdArgs := controlMasterArgs(param, config.Name())

	param.args.debug("starting control master: %s", sshPath)

	ctrlMaster := &controlMaster{path: sshPath, args: cmdArgs}
	if err := ctrlMaster.start(param); err != nil {
		return err
	}
	param.args.debug("start control master success")
	return nil
}

func connectViaControl(param *sshParam) *sshClientWrapper {
	args := param.args
	// OpenSSH would reinterpret a literal user@host alias as a login name.
	if args.selectedAlias && strings.Contains(args.Destination, "@") {
		return nil
	}
	ctrlMaster := getOptionConfig(args, "ControlMaster")
	ctrlPath := getOptionConfig(args, "ControlPath")

	switch strings.ToLower(ctrlPath) {
	case "", "none":
		return nil
	}

	sshPath, majorVersion, minorVersion, err := getOpenSSH()
	if err != nil {
		param.args.warning("can't find openssh program: %v", err)
		return nil
	}
	if majorVersion < 0 || minorVersion < 0 {
		param.args.warning("can't get openssh version of %s", sshPath)
		return nil
	}

	tokens := "%CdhijkLlnpru"
	if majorVersion < 9 || (majorVersion == 9 && minorVersion < 6) {
		tokens = "%CdhikLlnpru"
	}
	socket, err := expandTokens(ctrlPath, param, tokens)
	if err != nil {
		param.args.warning("expand ControlPath [%s] failed: %v", ctrlPath, err)
		return nil
	}
	socket = param.args.settings().resolveHomeDir(socket)

	switch strings.ToLower(ctrlMaster) {
	case "yes", "ask", "true":
		if isFileExist(socket) {
			param.args.warning("control socket [%s] already exists, disabling multiplexing", socket)
			return nil
		}
		fallthrough
	case "auto", "autoask":
		if err := startControlMaster(param, sshPath); err != nil {
			param.args.warning("start control master failed: %v", err)
		}
	}

	param.args.debug("login to [%s] via control path: %s", args.Destination, socket)

	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		param.args.warning("login to [%s] dial control path [%s] failed: %v", args.Destination, socket, err)
		return nil
	}

	ncc, chans, reqs, err := NewControlClientConn(conn)
	if err != nil {
		param.args.warning("login to [%s] new conn from control path [%s] failed: %v", args.Destination, socket, err)
		return nil
	}

	param.args.debug("login to [%s] via control path [%s] success", args.Destination, socket)
	return sshNewClient(ncc, chans, reqs)
}
