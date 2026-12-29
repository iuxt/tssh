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
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"trzsz-ssh/internal/forward"
)

func parseForwardCfg(param *sshParam, str string) (*forward.Rule, error) {
	expandedStr, err := expandTokens(str, param, "%CdhijkLlnpru")
	if err != nil {
		return nil, fmt.Errorf("expand forwarding config [%s] failed: %v", str, err)
	}
	return forward.ParseEndpoints(str, expandedStr)
}

func isGatewayPorts(args *sshArgs) bool {
	return args.Gateway || strings.EqualFold(getOptionConfig(args, "GatewayPorts"), "yes")
}

func isClosedError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) {
		return true
	}
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	if errors.Is(err, io.ErrClosedPipe) {
		return true
	}
	if strings.Contains(err.Error(), "io: read/write on closed pipe") {
		return true
	}
	return false
}

func forwardDeniedReason(err error, network string) string {
	buildDeniedMsg := func() string {
		option := "AllowTcpForwarding"
		if network == "unix" {
			option += ", AllowStreamLocalForwarding"
		}
		return fmt.Sprintf("Check [%s, DisableForwarding] in [/etc/ssh/sshd_config] on the server.", option)
	}

	if e, ok := err.(*ssh.OpenChannelError); ok && e.Reason == ssh.Prohibited {
		return buildDeniedMsg()
	}

	const kDeniedError = "request denied by peer"
	if err != nil && strings.Contains(err.Error(), kDeniedError) {
		return buildDeniedMsg() + " And check if the bind address is already in use."
	}

	return ""
}

func stdioForward(args *sshArgs, client SshClient, addr string) error {
	conn, err := client.DialTimeout("tcp", addr, getConnectTimeout(args))
	if err != nil {
		return fmt.Errorf("stdio forwarding [%s] failed: %v", addr, err)
	}

	stdin, stdout := os.Stdin, os.Stdout
	// A terminal read may remain blocked after the remote end closes.
	go func() {
		_, _ = io.Copy(conn, stdin)

		if cw, ok := conn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()

	_, _ = io.Copy(stdout, conn)

	_ = conn.Close()
	return nil
}

func localForward(sshConn *sshConnection, f *forward.Rule, gateway bool, timeout time.Duration, unlinkUnix bool, bindMask int) error {
	return localForwardTCP(sshConn, f, gateway, timeout, unlinkUnix, bindMask)
}

func remoteForward(sshConn *sshConnection, f *forward.Rule, gateway bool, timeout time.Duration) error {
	return remoteForwardTCP(sshConn, f, gateway, timeout)
}

func sshPortForward(sshConn *sshConnection) error {
	args := sshConn.param.args
	// clear all forwardings
	if strings.ToLower(getOptionConfig(args, "ClearAllForwardings")) == "yes" {
		debug("clear all forwardings")
		return nil
	}
	exitOnFailure := strings.EqualFold(getOptionConfig(args, "ExitOnForwardFailure"), "yes")
	handleFailure := func(err error) error {
		if exitOnFailure {
			return err
		}
		return nil
	}

	gateway := isGatewayPorts(sshConn.param.args)
	timeout := getConnectTimeout(sshConn.param.args)
	unlinkUnix := strings.ToLower(getOptionConfig(sshConn.param.args, "StreamLocalBindUnlink")) == "yes"
	bindMask := streamLocalBindMask(sshConn.param.args)

	// dynamic forward
	for _, b := range args.DynamicForward.binds {
		if err := handleFailure(dynamicForward(sshConn, b, gateway, timeout, unlinkUnix, bindMask)); err != nil {
			return err
		}
	}
	for _, s := range getAllOptionConfig(args, "DynamicForward") {
		b, err := forward.ParseBind(s)
		if err != nil {
			warning("parse dynamic forwarding failed: %v", err)
			if exitOnFailure {
				return err
			}
			continue
		}
		if err := handleFailure(dynamicForward(sshConn, b, gateway, timeout, unlinkUnix, bindMask)); err != nil {
			return err
		}
	}

	// local forward
	for _, f := range args.LocalForward.cfgs {
		if err := handleFailure(localForward(sshConn, f, gateway, timeout, unlinkUnix, bindMask)); err != nil {
			return err
		}
	}
	for _, s := range getAllOptionConfig(args, "LocalForward") {
		f, err := parseForwardCfg(sshConn.param, s)
		if err != nil {
			warning("parse local forwarding failed: %v", err)
			if exitOnFailure {
				return err
			}
			continue
		}
		if err := handleFailure(localForward(sshConn, f, gateway, timeout, unlinkUnix, bindMask)); err != nil {
			return err
		}
	}

	// remote forward
	for _, f := range args.RemoteForward.cfgs {
		if err := handleFailure(remoteForward(sshConn, f, gateway, timeout)); err != nil {
			return err
		}
	}
	for _, s := range getAllOptionConfig(args, "RemoteForward") {
		f, err := parseForwardCfg(sshConn.param, s)
		if err != nil {
			warning("parse remote forwarding failed: %v", err)
			if exitOnFailure {
				return err
			}
			continue
		}
		if err := handleFailure(remoteForward(sshConn, f, gateway, timeout)); err != nil {
			return err
		}
	}
	return nil
}

func forwardChannel(channel ssh.Channel, conn net.Conn) {
	tcpForward(conn, channel)
}

func subsystemForward(client SshClient, name string) (int, error) {
	opener, ok := client.(interface {
		OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error)
	})
	if !ok {
		return 0, fmt.Errorf("client does not support subsystem channels")
	}
	channel, requests, err := opener.OpenChannel("session", nil)
	if err != nil {
		return 0, fmt.Errorf("open channel for subsystem [%s] failed: %w", name, err)
	}
	defer func() { _ = channel.Close() }()
	requested, err := channel.SendRequest("subsystem", true, ssh.Marshal(struct{ Subsystem string }{name}))
	if err != nil {
		return 0, fmt.Errorf("request subsystem [%s] failed: %w", name, err)
	}
	if !requested {
		return 0, fmt.Errorf("request subsystem [%s] was rejected", name)
	}

	// A terminal may never send EOF. The remote exit must not wait for stdin.
	stdin, stdout, stderr := os.Stdin, os.Stdout, os.Stderr
	go func() {
		_, _ = io.Copy(channel, stdin)
		_ = channel.CloseWrite()
	}()
	var outputWG sync.WaitGroup
	outputWG.Go(func() {
		_, _ = io.Copy(stdout, channel)
	})
	outputWG.Go(func() {
		_, _ = io.Copy(stderr, channel.Stderr())
	})
	status := -1
	for request := range requests {
		if request.Type == "exit-status" && len(request.Payload) >= 4 {
			status = int(binary.BigEndian.Uint32(request.Payload[:4]))
		}
		if request.WantReply {
			_ = request.Reply(false, nil)
		}
	}
	outputWG.Wait()
	if status < 0 {
		return 0, fmt.Errorf("subsystem [%s] exited without a status", name)
	}
	return status, nil
}
