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
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"github.com/trzsz/shellescape"
	"golang.org/x/crypto/ssh"
)

func sshStart(args *sshArgs) (int, error) {
	// ssh login
	sshConn, err := sshConnect(args)
	if err != nil {
		return kExitCodeLoginFailed, err
	}
	defer func() {
		cleanupOnClose()
		sshConn.Close()
	}()

	takeSessionTerminal()
	if childTerminal != nil {
		childTerminal.loggedIn = true
		if q := sshConn.param.questions; q != nil && !sshConn.param.control && (len(q.Items) > 0 || q.Skipped > 0) {
			childTerminal.send(sessionEvent{Questions: q})
			sshConn.param.questions = nil
		}
		_ = childTerminal.report.Close()
	}
	if args.captureLogin {
		return 0, nil
	}

	// execute local command if necessary
	execLocalCommand(sshConn.param)

	// handle signals
	handleExitSignals(sshConn)

	// stdio forward
	if args.StdioForward != "" {
		if err = stdioForward(args, sshConn.client, args.StdioForward); err != nil {
			return kExitCodeIoFwFailed, err
		}
		return 0, nil
	}

	// request subsystem
	if args.Subsystem {
		code, err := subsystemForward(sshConn.client, sshConn.cmd)
		if err != nil {
			return kExitCodeSubFwFailed, err
		}
		return code, nil
	}

	// ssh port forwarding
	if !sshConn.param.control {
		if err := sshPortForward(sshConn); err != nil {
			return kExitCodeForwardFailed, err
		}
	}

	// not executing remote command
	if args.NoCommand {
		_ = sshConn.client.Wait()
		return 0, nil
	}

	// open ssh session
	if err = openSession(sshConn); err != nil {
		return kExitCodeOpenSession, err
	}

	// ssh agent forward
	if !sshConn.param.control {
		sshAgentForward(sshConn)
	}

	// x11 forward
	sshX11Forward(sshConn)

	// set terminal title
	switch strings.ToLower(getOptionConfig(args, "SetTerminalTitle")) {
	case "yes", "true":
		setTerminalTitle(args.Destination)
	}

	// enable waypipe
	if err := enableWaypipe(sshConn); err != nil {
		warning("waypipe may not be working properly: %v", err)
	}

	// run command or start shell
	if sshConn.cmd != "" {
		if err := sshConn.session.Start(sshConn.cmd); err != nil {
			return kExitCodeStartFailed, fmt.Errorf("start command [%s] failed: %v", sshConn.cmd, err)
		}
	} else {
		if err := sshConn.session.Shell(); err != nil {
			return kExitCodeShellFailed, fmt.Errorf("start shell failed: %v", err)
		}
	}

	// execute expect interactions if necessary
	execExpectInteractions(sshConn)

	// make stdin raw
	if isTerminal && sshConn.tty {
		state, err := makeStdinRaw()
		if err != nil {
			return kExitCodeStdinFailed, err
		}
		addOnExitFunc(func() { resetStdin(state) })
		defer resetStdin(state)
	}

	// setup transfer filter if necessary
	if err := setupTransferFilter(sshConn); err != nil {
		return kExitCodeTransferFilterFailed, err
	}

	// forward standard input output
	stopTerminalKeepAlive := setupTerminalKeepAlive(sshConn)
	defer stopTerminalKeepAlive()
	closeSessionLog := setupSessionLogging(sshConn)
	defer closeSessionLog()
	forwardStdio(sshConn)

	// cleanup and wait for exit
	code := sshConn.waitUntilExit()
	stopTerminalKeepAlive()
	if args.Background {
		_ = sshConn.client.Wait()
	}

	// wait for the output
	outputWaitGroup.Wait()
	debug("ssh session output wait completed")
	return code, nil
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

func execLocalCommand(param *sshParam) {
	if strings.ToLower(getOptionConfig(param.args, "PermitLocalCommand")) != "yes" {
		return
	}
	localCmd := getOptionConfig(param.args, "LocalCommand")
	if localCmd == "" {
		return
	}
	expandedCmd, err := expandTokens(localCmd, param, "%CdfHhIijKkLlnprTtu")
	if err != nil {
		warning("expand LocalCommand [%s] failed: %v", localCmd, err)
		return
	}
	resolvedCmd := param.args.settings().resolveHomeDir(expandedCmd)
	debug("exec local command: %s", resolvedCmd)

	argv, err := splitCommandLine(resolvedCmd)
	if err != nil || len(argv) == 0 {
		warning("split local command [%s] failed: %v", resolvedCmd, err)
		return
	}
	if enableDebugLogging {
		for i, arg := range argv {
			debug("local command argv[%d] = %s", i, arg)
		}
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		warning("exec local command [%s] failed: %v", resolvedCmd, err)
	}
}

func openSession(sshConn *sshConnection) (err error) {
	// new session
	sshConn.session, err = sshConn.client.NewSession()
	if err != nil {
		return fmt.Errorf("new session for [%s] failed: %v", sshConn.param.args.Destination, err)
	}

	// session input and output
	sshConn.serverIn, err = sshConn.session.StdinPipe()
	if err != nil {
		return fmt.Errorf("stdin pipe for [%s] failed: %v", sshConn.param.args.Destination, err)
	}
	sshConn.serverOut, err = sshConn.session.StdoutPipe()
	if err != nil {
		return fmt.Errorf("stdout pipe for [%s] failed: %v", sshConn.param.args.Destination, err)
	}
	sshConn.serverErr, err = sshConn.session.StderrPipe()
	if err != nil {
		return fmt.Errorf("stderr pipe for [%s] failed: %v", sshConn.param.args.Destination, err)
	}

	// send and set env
	term, err := sendAndSetEnv(sshConn.param.args, sshConn.session)
	if err != nil {
		return err
	}

	if !sshConn.tty {
		return nil
	}

	// Forced PTYs also work with redirected stdin, which has no window size.
	width, height := 80, 24
	if isTerminal {
		width, height, err = getTerminalSize()
		if err != nil {
			return fmt.Errorf("get terminal size for [%s] failed: %v", sshConn.param.args.Destination, err)
		}
	}
	if err := sshConn.session.RequestPty(term, height, width, ssh.TerminalModes{}); err != nil {
		return fmt.Errorf("request pty for [%s] failed: %v", sshConn.param.args.Destination, err)
	}

	return nil
}

func handleExitSignals(sshConn *sshConnection) {
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan,
		syscall.SIGTERM, // Default signal for the kill command
		syscall.SIGHUP,  // Terminal closed (System reboot/shutdown)
		os.Interrupt,    // Ctrl+C signal
	)
	go func() {
		for sig := range sigChan {
			if enableDebugLogging && debugCleanuped.Load() {
				_, _ = os.Stderr.WriteString("\r\n")
				os.Exit(kExitCodeSignalKill)
			}
			if isRunningOnOldWindows.Load() && sig.String() == "interrupt" {
				continue
			}
			sshConn.forceExit(kExitCodeSignalKill, fmt.Sprintf("Exit due to signal [%v] from the operating system", sig))
			break
		}
	}()
}
