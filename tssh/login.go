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
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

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
		// Collect questions only for a trial login to the final host.
		// Jump hosts use their own sshParam without a collector.
		if args.captureLogin {
			param.questions = &loginQuestions{Path: args.settings().configPath, Alias: args.Destination, User: param.user, Addr: param.addr}
			if !param.questions.matches(args.settings()) {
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
