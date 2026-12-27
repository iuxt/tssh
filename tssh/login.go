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
	"fmt"
	"io"
	"net"
	"os/exec"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trzsz/shellescape"
	"golang.org/x/crypto/ssh"
)

var kDefaultConnectTimeout = 10 * time.Second

type proxyJump struct {
	client SshClient
	name   string
}

type sshParam struct {
	args          *sshArgs
	host          string
	port          string
	user          string
	addr          string
	proxies       []string
	command       string
	control       bool
	proxy         *proxyJump
	ipv4          bool
	ipv6          bool
	loginComplete atomic.Bool
	lastRead      atomic.Int64
	jumpPath      []string
	questions     *loginQuestions
}

func (p *sshParam) setNetworkAddressFamily(conn net.Conn) {
	remoteAddr := conn.RemoteAddr()
	tcpAddr, ok := remoteAddr.(*net.TCPAddr)
	if !ok {
		return
	}
	if tcpAddr.IP.To4() != nil {
		p.ipv4 = true
	} else if tcpAddr.IP.To16() != nil {
		p.ipv6 = true
	}
}

func joinHostPort(host, port string) string {
	if !strings.HasPrefix(host, "[") && strings.ContainsRune(host, ':') {
		return fmt.Sprintf("[%s]:%s", host, port)
	}
	return fmt.Sprintf("%s:%s", host, port)
}

func parseDestination(dest string) (user, host, port string) {
	// user
	// idx := strings.Index(dest, "@")
	idx := strings.LastIndexByte(dest, '@')
	if idx >= 0 {
		user = strings.TrimSpace(dest[:idx])
		dest = dest[idx+1:]
	}

	// port
	idx = strings.Index(dest, "]:")
	if idx > 0 && dest[0] == '[' { // ipv6 port
		port = strings.TrimSpace(dest[idx+2:])
		dest = dest[1:idx]
	} else {
		tokens := strings.Split(dest, ":")
		if len(tokens) == 2 { // ipv4 port
			port = strings.TrimSpace(tokens[1])
			dest = tokens[0]
		}
	}

	host = strings.TrimSpace(dest)
	return
}

func canonicalizeHost(args *sshArgs, host string) (string, error) {
	maxDots := 1
	if canonicalizeMaxDots := args.settings().getConfig(host, "CanonicalizeMaxDots"); canonicalizeMaxDots != "" {
		if val, err := strconv.ParseUint(canonicalizeMaxDots, 10, 16); err != nil {
			args.warning("CanonicalizeMaxDots [%s] invalid: %v", canonicalizeMaxDots, err)
		} else {
			maxDots = int(val)
		}
	}
	if dotCount := strings.Count(host, "."); dotCount >= maxDots {
		return host, nil
	}

	domains := args.settings().getConfigSplits(host, "CanonicalDomains")
	if len(domains) == 0 {
		return host, nil
	}

	timeout := getConnectTimeout(args)
	for _, domain := range domains {
		candidate := fmt.Sprintf("%s.%s", host, domain)
		if _, err := lookupHostWithTimeout(candidate, timeout); err == nil {
			return candidate, nil
		}
	}

	if strings.ToLower(args.settings().getConfig(host, "CanonicalizeFallbackLocal")) == "no" {
		return "", fmt.Errorf("could not resolve canonical hostname for [%s]", host)
	}

	return host, nil
}

func localLoginName() (string, error) {
	current, err := user.Current()
	if err != nil {
		return "", fmt.Errorf("get current user failed: %v", err)
	}
	return current.Username[strings.LastIndexByte(current.Username, '\\')+1:], nil
}

func getSshParam(args *sshArgs, proxy bool) (*sshParam, error) {
	param := &sshParam{args: args}

	// login dest
	destUser, destHost, destPort := parseDestination(args.Destination)
	if args.selectedAlias {
		destUser, destHost, destPort = "", args.Destination, ""
	}
	if destHost == "" {
		return nil, fmt.Errorf("invalid destination (empty host): %s", args.Destination)
	}

	args.originalDest = args.Destination
	args.Destination = destHost

	// login host
	param.host = destHost
	if hostName := getOptionConfig(args, "HostName"); hostName != "" {
		expandedHostName, err := expandTokens(hostName, param, "%h")
		if err != nil {
			return nil, fmt.Errorf("expand HostName [%s] failed: %v", hostName, err)
		}
		param.host = expandedHostName
	} else if canonicalize := strings.ToLower(args.settings().getConfig(destHost, "CanonicalizeHostname")); canonicalize != "" {
		if canonicalize == "always" || (!proxy && canonicalize == "yes") {
			host, err := canonicalizeHost(args, destHost)
			if err != nil {
				return nil, err
			}
			param.host, destHost = host, host
		}
	}

	// login user
	if args.LoginName != "" {
		param.user = args.LoginName
	} else if optionUser := args.Option.get("User"); optionUser != "" {
		param.user = optionUser
	} else if destUser != "" {
		param.user = destUser
	} else {
		userName := args.settings().getConfig(destHost, "User")
		if userName != "" {
			param.user = userName
		} else {
			name, err := localLoginName()
			if err != nil {
				return nil, err
			}
			param.user = name
		}
	}

	// login port
	if args.Port > 0 {
		param.port = strconv.Itoa(args.Port)
	} else if optionPort := args.Option.get("Port"); optionPort != "" {
		param.port = optionPort
	} else if destPort != "" {
		param.port = destPort
	} else {
		port := args.settings().getConfig(destHost, "Port")
		if port != "" {
			param.port = port
		} else {
			param.port = "22"
		}
	}

	// dns srv
	if dnsSrvName := getOptionConfig(args, "DnsSrvName"); dnsSrvName != "" {
		host, port, err := lookupDnsSrv(dnsSrvName)
		if err != nil {
			args.warning("lookup dns srv [%s] failed: %v", dnsSrvName, err)
		} else {
			args.debug("dns srv [%s] resolves to [%s:%s]", dnsSrvName, host, port)
			param.host = host
			param.port = port
		}
	}

	// login addr
	param.addr = joinHostPort(param.host, param.port)

	// login proxy
	getProxyParam(param)

	// expand proxy
	if param.command != "" {
		expandedCommand, err := expandTokens(param.command, param, "%hnpr")
		if err != nil {
			return nil, fmt.Errorf("expand ProxyCommand [%s] failed: %v", param.command, err)
		}
		param.command = expandedCommand
	}
	for i := 0; i < len(param.proxies); i++ {
		proxy := strings.TrimSpace(param.proxies[i])
		expandedProxy, err := expandTokens(proxy, param, "%hnpr")
		if err != nil {
			return nil, fmt.Errorf("expand ProxyJump [%s] failed: %v", proxy, err)
		}
		param.proxies[i] = expandedProxy
	}

	return param, nil
}

func getProxyParam(param *sshParam) {
	args := param.args
	proxyJump := args.ProxyJump // -J
	if proxyJump == "" {
		proxyJump = args.Option.get("ProxyJump")
	}
	if strings.ToLower(proxyJump) == "none" {
		return
	}
	if proxyJump != "" {
		param.proxies = strings.Split(proxyJump, ",")
		return
	}

	proxyCommand := args.Option.get("ProxyCommand")
	if strings.ToLower(proxyCommand) == "none" {
		return
	}
	if proxyCommand != "" {
		param.command = proxyCommand
		return
	}

	proxyJump = args.settings().getConfig(args.Destination, "ProxyJump")
	if strings.EqualFold(proxyJump, "none") {
		return
	}
	if proxyJump != "" {
		param.proxies = strings.Split(proxyJump, ",")
		return
	}

	proxyCommand = args.settings().getConfig(args.Destination, "ProxyCommand")
	if strings.EqualFold(proxyCommand, "none") {
		return
	}
	if proxyCommand != "" {
		param.command = proxyCommand
		return
	}
}

type cmdAddr struct {
	addr string
}

func (*cmdAddr) Network() string {
	return "cmd"
}

func (a *cmdAddr) String() string {
	return a.addr
}

type cmdPipe struct {
	stdin    io.WriteCloser
	stdout   io.ReadCloser
	cmd      *exec.Cmd
	addr     string
	once     sync.Once
	closeErr error
}

func (p *cmdPipe) LocalAddr() net.Addr {
	return &cmdAddr{"127.0.0.1:22"}
}

func (p *cmdPipe) RemoteAddr() net.Addr {
	return &cmdAddr{p.addr}
}

func (p *cmdPipe) Read(b []byte) (int, error) {
	return p.stdout.Read(b)
}

func (p *cmdPipe) Write(b []byte) (int, error) {
	return p.stdin.Write(b)
}

func (p *cmdPipe) SetDeadline(t time.Time) error {
	if err := p.SetReadDeadline(t); err != nil {
		return err
	}
	return p.SetWriteDeadline(t)
}

func (p *cmdPipe) SetReadDeadline(t time.Time) error {
	if pipe, ok := p.stdout.(interface{ SetReadDeadline(time.Time) error }); ok {
		return pipe.SetReadDeadline(t)
	}
	return fmt.Errorf("proxy command stdout does not support deadlines")
}

func (p *cmdPipe) SetWriteDeadline(t time.Time) error {
	if pipe, ok := p.stdin.(interface{ SetWriteDeadline(time.Time) error }); ok {
		return pipe.SetWriteDeadline(t)
	}
	return fmt.Errorf("proxy command stdin does not support deadlines")
}

func (p *cmdPipe) Close() error {
	p.once.Do(func() {
		p.closeErr = p.stdin.Close()
		if err := p.stdout.Close(); p.closeErr == nil {
			p.closeErr = err
		}
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
			_ = p.cmd.Wait()
		}
	})
	return p.closeErr
}

func execProxyCommand(param *sshParam) (net.Conn, string, error) {
	command := param.args.settings().resolveHomeDir(param.command)
	debug("exec proxy command: %s", command)

	argv, err := splitCommandLine(command)
	if err != nil || len(argv) == 0 {
		return nil, command, fmt.Errorf("split proxy command failed: %v", err)
	}
	if enableDebugLogging {
		for i, arg := range argv {
			debug("proxy command argv[%d] = %s", i, arg)
		}
	}
	cmd := exec.Command(argv[0], argv[1:]...)

	cmdIn, err := cmd.StdinPipe()
	if err != nil {
		return nil, command, err
	}
	cmdOut, err := cmd.StdoutPipe()
	if err != nil {
		return nil, command, err
	}
	if err := startLoginCommand(cmd); err != nil {
		return nil, command, err
	}

	return &cmdPipe{stdin: cmdIn, stdout: cmdOut, cmd: cmd, addr: param.addr}, command, nil
}

func parseRemoteCommand(param *sshParam) (string, error) {
	args := param.args
	command := args.Option.get("RemoteCommand")
	if args.Command != "" && command != "" && strings.ToLower(command) != "none" {
		return "", fmt.Errorf("cannot execute command-line and remote command")
	}
	if args.Command != "" {
		if len(args.Argument) == 0 {
			return args.Command, nil
		}
		return shellescape.QuoteCommand(append([]string{args.Command}, args.Argument...)), nil
	}
	if strings.ToLower(command) == "none" {
		return "", nil
	}
	if command == "" {
		command = args.settings().getConfig(args.Destination, "RemoteCommand")
	}
	expandedCmd, err := expandTokens(command, param, "%CdhijkLlnpru")
	if err != nil {
		return "", fmt.Errorf("expand RemoteCommand [%s] failed: %v", command, err)
	}
	return expandedCmd, nil
}

func parseCmdAndTTY(param *sshParam) (string, bool, error) {
	cmd, err := parseRemoteCommand(param)
	if err != nil {
		return "", false, err
	}
	tty, err := requestTerminal(param.args, cmd != "")
	return cmd, tty, err
}

func requestTerminal(args *sshArgs, hasCommand bool) (bool, error) {
	if args.DisableTTY && args.ForceTTY {
		return false, fmt.Errorf("cannot specify -t with -T")
	}
	if args.DisableTTY {
		return false, nil
	}
	if args.ForceTTY {
		return true, nil
	}

	requestTTY := getOptionConfig(args, "RequestTTY")
	switch strings.ToLower(requestTTY) {
	case "", "auto":
		return isTerminal && !hasCommand, nil
	case "no", "false":
		return false, nil
	case "force":
		return true, nil
	case "yes", "true":
		return isTerminal, nil
	default:
		return false, fmt.Errorf("unknown RequestTTY option: %s", requestTTY)
	}
}

func setupLogLevel(args *sshArgs) func() {
	if args.library != nil {
		if !args.Debug {
			switch strings.ToLower(getOptionConfig(args, "LogLevel")) {
			case "quiet", "fatal":
				args.quiet = true
			case "verbose", "debug", "debug1", "debug2", "debug3":
				args.Debug = true
			}
		}
		return func() {}
	}
	previousDebug, previousWarning := enableDebugLogging, enableWarningLogging
	reset := func() {
		if enableDebugLogging != previousDebug {
			enableDebugLogging = previousDebug
		}
		if enableWarningLogging != previousWarning {
			enableWarningLogging = previousWarning
		}
	}
	if args.Debug {
		enableDebugLogging, enableWarningLogging = true, true
		return reset
	}
	switch strings.ToLower(getOptionConfig(args, "LogLevel")) {
	case "quiet", "fatal":
		enableDebugLogging, enableWarningLogging = false, false
	case "error", "info":
		enableDebugLogging, enableWarningLogging = false, true
	case "verbose", "debug", "debug1", "debug2", "debug3":
		enableDebugLogging, enableWarningLogging = true, true
		if !previousDebug {
			debug("tssh version: %s", getTsshVersion())
		}
	}
	return reset
}

func getNetworkAddressFamily(args *sshArgs) string {
	if args.IPv4Only {
		if args.IPv6Only {
			return "tcp"
		}
		return "tcp4"
	}
	if args.IPv6Only {
		return "tcp6"
	}
	switch strings.ToLower(getOptionConfig(args, "AddressFamily")) {
	case "inet":
		return "tcp4"
	case "inet6":
		return "tcp6"
	default:
		return "tcp"
	}
}

func getConnectTimeout(args *sshArgs) time.Duration {
	connectTimeout := getOptionConfig(args, "ConnectTimeout")
	if connectTimeout == "" {
		return kDefaultConnectTimeout
	}
	value, err := strconv.ParseUint(connectTimeout, 10, 32)
	if err != nil {
		if strings.ToLower(connectTimeout) != "none" {
			args.warning("ConnectTimeout [%s] invalid: %v", connectTimeout, err)
		}
		return kDefaultConnectTimeout
	}
	if value <= 0 { // set a long time to avoid issue with 0
		return 1000 * time.Hour
	}
	return time.Duration(value) * time.Second
}

func getClientConfig(param *sshParam) (*ssh.ClientConfig, error) {
	authMethods := getAuthMethods(param)
	hostKeyCallback, hostKeyAlgorithms, err := getHostKeyCallback(param)
	if err != nil {
		return nil, err
	}
	return &ssh.ClientConfig{
		User:              param.user,
		Auth:              authMethods,
		Timeout:           getConnectTimeout(param.args),
		HostKeyCallback:   hostKeyCallback,
		HostKeyAlgorithms: hostKeyAlgorithms,
		BannerCallback: func(banner string) error {
			return loginOutput(strings.ReplaceAll(banner, "\n", "\r\n"))
		},
	}, nil
}

func connectViaProxyJump(param *sshParam, config *ssh.ClientConfig) (*sshClientWrapper, error) {
	param.args.debug("login to [%s] via proxy jump [%s] addr: %s", param.args.Destination, param.proxy.name, param.addr)
	network := getNetworkAddressFamily(param.args)
	conn, err := param.proxy.client.DialTimeout(network, param.addr, config.Timeout)
	if err != nil {
		return nil, fmt.Errorf("proxy jump [%s] dial [%s] [%s] failed: %v", param.proxy.name, network, param.addr, err)
	}
	param.setNetworkAddressFamily(conn)
	ncc, chans, reqs, err := newClientConnWithTimeout(conn, param.addr, config, &param.lastRead)
	if err != nil {
		return nil, fmt.Errorf("proxy jump [%s] new conn [%s] failed: %v", param.proxy.name, param.addr, err)
	}
	param.args.debug("login to [%s] via proxy jump [%s] success", param.args.Destination, param.proxy.name)
	return sshNewClient(ncc, chans, reqs), nil
}

func connectViaProxyCommand(param *sshParam, config *ssh.ClientConfig) (*sshClientWrapper, error) {
	conn, cmd, err := execProxyCommand(param)
	param.args.debug("login to [%s] via proxy command [%s] addr: %s", param.args.Destination, cmd, param.addr)
	if err != nil {
		return nil, fmt.Errorf("proxy command [%s] exec failed: %v", cmd, err)
	}
	ncc, chans, reqs, err := newClientConnWithTimeout(conn, param.addr, config, &param.lastRead)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("proxy command [%s] new conn [%s] failed: %v", cmd, param.addr, err)
	}
	param.args.debug("login to [%s] via proxy command [%s] success", param.args.Destination, cmd)
	return sshNewClient(ncc, chans, reqs), nil
}

func connectDirectly(param *sshParam, config *ssh.ClientConfig) (*sshClientWrapper, error) {
	param.args.debug("login to [%s] addr: %s", param.args.Destination, param.addr)
	var dialer net.Dialer
	if config.Timeout > 0 {
		dialer.Timeout = config.Timeout
	}
	network := getNetworkAddressFamily(param.args)
	conn, err := dialer.Dial(network, param.addr)
	if err != nil {
		return nil, fmt.Errorf("login to [%s] dial [%s] [%s] failed: %v", param.args.Destination, network, param.addr, err)
	}
	param.setNetworkAddressFamily(conn)
	ncc, chans, reqs, err := newClientConnWithTimeout(conn, param.addr, config, &param.lastRead)
	if err != nil {
		return nil, fmt.Errorf("login to [%s] new conn [%s] failed: %v", param.args.Destination, param.addr, err)
	}
	param.args.debug("login to [%s] success", param.args.Destination)
	return sshNewClient(ncc, chans, reqs), nil
}

func checkProxyJump(path []string, next string) error {
	const maxHops = 32
	if slices.Contains(path, next) || len(path) > maxHops {
		return fmt.Errorf("ProxyJump cycle or too many hops: %s", strings.Join(append(path, next), " -> "))
	}
	return nil
}

func tcpLogin(param *sshParam, proxy *proxyJump) (*sshClientWrapper, error) {
	// Capturing questions requires a fresh native authentication exchange.
	if !param.args.captureLogin {
		if client := connectViaControl(param); client != nil {
			param.control = true
			return client, nil
		}
	}

	if isConfigYes(getOptionConfig(param.args, "Compression")) {
		param.args.warning("Compression is only supported by an OpenSSH control master. Continuing without compression.")
	}

	// init config
	config, err := getClientConfig(param)
	if err != nil {
		return nil, err
	}
	if err := setupCiphersConfig(param.args, config); err != nil {
		return nil, err
	}

	// connect via proxy jump
	if proxy != nil {
		param.proxy = proxy
		client, err := connectViaProxyJump(param, config)
		return client, err
	}

	// connect via proxy command
	if param.command != "" {
		client, err := connectViaProxyCommand(param, config)
		return client, err
	}

	// no proxy
	if len(param.proxies) == 0 {
		client, err := connectDirectly(param, config)
		return client, err
	}

	path := append(param.jumpPath, param.args.originalDest)
	for _, proxyName := range param.proxies {
		if err := checkProxyJump(path, proxyName); err != nil {
			return nil, err
		}
		proxyParam, err := getSshParam(&sshArgs{Destination: proxyName, library: param.args.library}, true)
		if err != nil {
			return nil, err
		}
		proxyParam.jumpPath = path
		proxyClient, err := sshLogin(proxyParam, proxy)
		if err != nil {
			return nil, err
		}
		param.args.onDisconnect(func() { _ = proxyClient.Close() })
		path = append(path, proxyName)
		proxy = &proxyJump{client: proxyClient, name: proxyName}
	}
	param.proxy = proxy
	client, err := connectViaProxyJump(param, config)
	return client, err
}

func sshLogin(param *sshParam, proxy *proxyJump) (*sshClientWrapper, error) {
	// setup log level
	resetLogLevel := setupLogLevel(param.args)
	defer resetLogLevel()

	client, err := tcpLogin(param, proxy)
	if err == nil {
		param.loginComplete.Store(true)
	}
	return client, err
}

func keepAlive(sshConn *sshConnection, client *sshClientWrapper) {
	serverAliveInterval := uint32(0)
	if c := getOptionConfig(sshConn.param.args, "ServerAliveInterval"); c != "" {
		v, err := strconv.ParseUint(c, 10, 32)
		if err != nil {
			sshConn.param.args.warning("ServerAliveInterval [%s] is invalid: %v", c, err)
		} else {
			serverAliveInterval = uint32(v)
		}
	}
	if serverAliveInterval == 0 {
		sshConn.param.args.debug("no keep alive for [%s]", sshConn.param.args.Destination)
		return
	}

	serverAliveCountMax := uint32(3)
	if c := getOptionConfig(sshConn.param.args, "ServerAliveCountMax"); c != "" {
		v, err := strconv.ParseUint(c, 10, 32)
		if err != nil {
			sshConn.param.args.warning("ServerAliveCountMax [%s] is invalid: %v", c, err)
		} else {
			serverAliveCountMax = uint32(v)
		}
	}

	interval := time.Duration(serverAliveInterval) * time.Second
	var timeout time.Duration
	if serverAliveCountMax != 0 {
		timeout = time.Duration(1<<63 - 1)
		if interval <= timeout/time.Duration(serverAliveCountMax) {
			timeout = interval * time.Duration(serverAliveCountMax)
		}
	}
	last := &sshConn.param.lastRead
	last.Store(time.Now().UnixMilli())
	go func() {
		// At most one unanswered request. The watchdog must remain responsive
		// even when the server never acknowledges the probe.
		pending := make(chan struct{}, 1)
		tick := interval - 300*time.Millisecond
		timer := time.NewTimer(tick)
		defer timer.Stop()
		for {
			select {
			case <-client.done:
				return
			case <-timer.C:
			}
			idle := time.Since(time.UnixMilli(last.Load()))
			if idle < tick {
				timer.Reset(tick - idle)
				continue
			}
			if timeout > 0 && idle >= timeout {
				if sshConn.param.args.library != nil {
					client.stop(true)
					_ = client.Close()
				} else {
					sshConn.forceExit(kExitCodeKeepAlive, fmt.Sprintf("Exit due to keep alive timeout [%s]", timeout))
				}
				return
			}
			select {
			case pending <- struct{}{}:
				go func() {
					defer func() { <-pending }()
					_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
					if err != nil && !isClosedError(err) {
						sshConn.param.args.debug("keep alive failed: %v", err)
					}
				}()
			default:
			}
			next := tick
			if timeout > 0 {
				next = min(next, timeout-idle)
			}
			timer.Reset(next)
		}
	}()
}

func sshConnect(args *sshArgs) (*sshConnection, error) {
	if r := args.library; r != nil {
		defer func() {
			runCleanup(r.afterLogin)
			r.afterLogin = nil
		}()
	} else {
		defer cleanupAfterLogin()
	}
	// init ssh param
	param, err := getSshParam(args, false)
	if err != nil {
		return nil, err
	}

	if childTerminal != nil {
		childTerminal.target(param)
		// Only the final host is initialized here. Jump hosts use their own
		// sshParam and never share this collector.
		if args.selectedAlias {
			param.questions = &loginQuestions{Path: args.settings().configPath, Alias: args.Destination, User: param.user, Addr: param.addr}
			if args.captureLogin && !param.questions.matches(args.settings()) {
				return nil, fmt.Errorf("实际登录目标与表单不一致，请检查用户、地址、端口和命令行参数")
			}
		}
	}

	// init log level
	_ = setupLogLevel(args)

	// parse cmd and tty
	var cmd string
	var tty bool
	if !args.captureLogin {
		cmd, tty, err = parseCmdAndTTY(param)
		if err != nil {
			return nil, err
		}
	}

	// ssh login
	client, err := sshLogin(param, nil)
	if err != nil {
		return nil, err
	}

	sshConn := &sshConnection{
		exitChan: make(chan int, 1),
		client:   client,
		param:    param,
		cmd:      cmd,
		tty:      tty,
	}

	if args.library != nil {
		if callbacks := args.library.onClose; len(callbacks) > 0 {
			client.onClose = sync.OnceFunc(func() { runCleanup(callbacks) })
		}
		// The peer can close before the caller invokes either Wait or Close.
		go func() { _ = client.Wait() }()
	}
	if !param.control && !args.captureLogin {
		keepAlive(sshConn, client)
	}

	return sshConn, nil
}

var afterLoginFuncs []func()
var afterLoginMutex sync.Mutex

func cleanupAfterLogin() {
	afterLoginMutex.Lock()
	defer afterLoginMutex.Unlock()
	for i := len(afterLoginFuncs) - 1; i >= 0; i-- {
		afterLoginFuncs[i]()
	}
	afterLoginFuncs = nil
}

func addAfterLoginFunc(f func()) {
	afterLoginMutex.Lock()
	defer afterLoginMutex.Unlock()
	afterLoginFuncs = append(afterLoginFuncs, f)
}
