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
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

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
