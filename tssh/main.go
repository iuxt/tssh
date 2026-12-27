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
	"sync"
	"syscall"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/trzsz/go-arg"
	"golang.org/x/crypto/ssh"
)

func setTerminalTitle(title string) {
	fmt.Fprintf(os.Stderr, "\033]0;%s\007", title)
}

func background(args *sshArgs, dest string) (bool, error) {
	if v := os.Getenv("TRZSZ-SSH-BACKGROUND"); v == "TRUE" {
		return false, nil
	}

	var newArgs []string
	if args.selectedAlias {
		// Carry the selection separately, just like foreground prompt sessions.
		newArgs = append([]string{os.Args[0], sessionProcessArg, dest}, os.Args[1:]...)
	} else {
		var err error
		newArgs, err = replaceOrAppendDest(os.Args, args.Destination, dest)
		if err != nil {
			return true, err
		}
	}
	exePath := getExePath(newArgs[0])

	cmd := exec.Command(exePath, newArgs[1:]...)
	cmd.Args = newArgs
	cmd.Env = append(os.Environ(), "TRZSZ-SSH-BACKGROUND=TRUE")
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return true, fmt.Errorf("run in background failed: %v", err)
	}
	return true, nil
}

func getExePath(defaultPath string) string {
	if path, err := os.Executable(); err == nil {
		return path
	}
	return defaultPath
}

// replaceOrAppendDest returns a new args slice where the destination is replaced or appended.
// Returns an error if it cannot safely replace the existing destination.
func replaceOrAppendDest(args []string, oldDest, newDest string) ([]string, error) {
	newArgs := make([]string, len(args))
	copy(newArgs, args)

	if oldDest == "" {
		// No existing destination, append the new one
		newArgs = append(newArgs, newDest)
	} else if oldDest != newDest {
		// Replace old destination
		idx := -1
		count := 0
		for i, arg := range newArgs {
			if arg == oldDest {
				idx = i
				count++
			}
		}
		if count != 1 {
			return nil, fmt.Errorf("don't know how to replace the destination: %s => %s", oldDest, newDest)
		}
		newArgs[idx] = newDest
	}

	return newArgs, nil
}

var onExitFuncs []func()
var onExitMutex sync.Mutex

func cleanupOnExit() {
	onExitMutex.Lock()
	defer onExitMutex.Unlock()
	for i := len(onExitFuncs) - 1; i >= 0; i-- { // close proxy clients in order
		onExitFuncs[i]()
	}
	onExitFuncs = nil
}

func addOnExitFunc(f func()) {
	onExitMutex.Lock()
	defer onExitMutex.Unlock()
	onExitFuncs = append(onExitFuncs, f)
}

var onCloseFuncs []func()
var onCloseMutex sync.Mutex

func cleanupOnClose() {
	onCloseMutex.Lock()
	defer onCloseMutex.Unlock()
	for i := len(onCloseFuncs) - 1; i >= 0; i-- {
		onCloseFuncs[i]()
	}
	onCloseFuncs = nil
}

func addOnCloseFunc(f func()) {
	onCloseMutex.Lock()
	defer onCloseMutex.Unlock()
	onCloseFuncs = append(onCloseFuncs, f)
}

var isTerminal bool = isatty.IsTerminal(os.Stdin.Fd()) || isatty.IsCygwinTerminal(os.Stdin.Fd())

const sessionProcessArg = "--tssh-session-process"

// Run the session in a separate process so even a blocked SSH stdin reader or
// a forced session exit releases the terminal before the host prompt resumes.
func sessionCommand(argv []string, mode, selectedDest string) *exec.Cmd {
	cmd := exec.Command(getExePath(os.Args[0]), append([]string{mode, selectedDest}, argv...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd
}

func sessionSignals() chan os.Signal {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGHUP, os.Interrupt)
	return signals
}

func waitSessionProcess(cmd *exec.Cmd, signals <-chan os.Signal, capture bool) (code int, interrupted bool, err error) {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		select {
		case err := <-done:
			if err == nil {
				return 0, false, nil
			}
			if exit, ok := err.(*exec.ExitError); ok {
				if code := exit.ExitCode(); code >= 0 {
					return code, false, nil
				}
				return kExitCodeSignalKill, false, nil
			}
			return kExitCodeLoginFailed, false, err
		case sig := <-signals:
			if isRunningOnOldWindows.Load() && sig == os.Interrupt {
				continue
			}
			_ = cmd.Process.Signal(sig)
			if capture {
				// A jump host's control master or a key helper may consume
				// the interrupt and fall back to another login method.
				timer := time.AfterFunc(time.Second, func() { _ = cmd.Process.Kill() })
				defer timer.Stop()
			}
			<-done
			return kExitCodeSignalKill, !(capture && sig == os.Interrupt), nil
		}
	}
}

func runSSH(args *sshArgs, dest string) (int, error) {
	if args.Background {
		parent, err := background(args, dest)
		if err != nil {
			return kExitCodeBackground, err
		}
		if parent {
			return 0, nil
		}
	}
	args.Destination = dest
	return sshStart(args)
}

func promptAfterDirectSession(args sshArgs) bool {
	if !isTerminal || args.Background || args.NoCommand || args.Subsystem || args.StdioForward != "" || args.Command != "" {
		return false
	}
	remoteCommand := args.Option.get("RemoteCommand")
	if remoteCommand != "" && !strings.EqualFold(remoteCommand, "none") {
		return false
	}
	_, args.Destination, _ = parseDestination(args.Destination)
	hasCommand := remoteCommand == "" && getConfig(args.Destination, "RemoteCommand") != ""
	tty, _ := requestTerminal(&args, hasCommand)
	return tty
}

// TrzMain is the main function of tssh program.
func TsshMain(argv []string) int {
	var selectedDest string
	capture := len(argv) >= 2 && argv[0] == promptCaptureArg
	fromPrompt := capture || len(argv) >= 2 && argv[0] == promptSessionArg
	var draft []byte
	if fromPrompt {
		var err error
		childTerminal, draft, err = openSessionPipes(capture)
		if err != nil {
			return kExitCodeLoginFailed
		}
		defer childTerminal.report.Close()
	}
	sessionProcess := fromPrompt || len(argv) >= 2 && argv[0] == sessionProcessArg
	if sessionProcess {
		selectedDest, argv = argv[1], argv[2:]
	}

	// parse ssh args
	var args sshArgs
	parser, err := arg.NewParser(arg.Config{HideLongOptions: true, Out: os.Stderr, Exit: os.Exit}, &args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "new arg parser failed: %v\r\n", err)
		return kExitCodeArgsInvalid
	}

	if err := parser.Parse(argv); err != nil {
		if err == arg.ErrHelp {
			parser.WriteHelp(os.Stdout)
			return 0
		}
		if err == arg.ErrVersion {
			return printVersionShort()
		}
		parser.WriteUsage(os.Stderr)
		fmt.Fprintf(os.Stderr, "error: %v\r\n", err)
		return kExitCodeArgsInvalid
	}

	if args.VerDetailed {
		return printVersionDetailed()
	}

	// debug log
	if args.Debug {
		enableDebugLogging = true
		debug("tssh version: %s", getTsshVersion())
	}

	// cleanup on exit
	defer cleanupOnExit()

	// print message after stdin reset
	defer func() {
		if err != nil {
			if fromPrompt && !childTerminal.loggedIn {
				childTerminal.send(sessionEvent{Failure: err.Error()})
			} else {
				fmt.Fprintf(os.Stderr, "%v\r\n", err)
			}
		}
	}()

	// init user config
	if capture {
		args.captureLogin = true
		userConfig, err = configLocation(args.ConfigFile)
		if err == nil {
			userHomeDir = userConfig.home
			userConfig.config, err = parseConfig(draft)
		}
	} else {
		err = initUserConfig(args.ConfigFile)
	}
	if err != nil {
		return kExitCodeUserConfig
	}

	// setup virtual terminal on Windows
	if isTerminal && !fromPrompt {
		if err = setupVirtualTerminal(); err != nil {
			return kExitCodeSetupWinVT
		}
	}

	// execute local tools if necessary
	if code, quit := execLocalTools(&args); quit {
		return code
	}

	if sessionProcess {
		args.sessionProcess = true
		args.selectedAlias = selectedDest != ""
		dest := selectedDest
		if dest == "" {
			dest = args.Destination
		}
		var code int
		code, err = runSSH(&args, dest)
		if selectedDest == "" && err == nil {
			// A directly launched interactive session completed and can open the prompt.
			return 0
		}
		return code
	}

	var prompt *sshPrompt
	if args.Destination == "" || args.Destination == "FAKE_DEST_IN_WARP" {
		if !isTerminal {
			fmt.Fprintln(os.Stderr, "destination is required when running tssh in non-interactive mode")
			return kExitCodeNoDestHost
		}
		prompt = newHostPrompt("")
	} else {
		prompt = promptForDestination(args.Destination)
	}
	if prompt == nil {
		var code int
		if !promptAfterDirectSession(args) {
			code, err = runSSH(&args, args.Destination)
			return code
		}
		cmd := sessionCommand(argv, sessionProcessArg, "")
		if err = cmd.Start(); err != nil {
			return kExitCodeLoginFailed
		}
		signals := sessionSignals()
		code, _, err = waitSessionProcess(cmd, signals, false)
		signal.Stop(signals)
		if err != nil || (code != 0 && code != kExitCodeForceExit) {
			return code
		}
		prompt = newHostPrompt("")
	}

	if !args.Background {
		prompt.startSession = func(alias string) (*promptSession, error) {
			return startPromptSession(sessionCommand(argv, promptSessionArg, alias))
		}
		prompt.startCapture = func(alias string, content []byte) (*promptSession, error) {
			return startCaptureSession(sessionCommand(argv, promptCaptureArg, alias), content)
		}
	}
	for {
		var dest string
		var quit bool
		dest, quit, err = prompt.chooseAlias()
		if err != nil {
			return kExitCodeNoDestHost
		}
		if quit {
			return 0
		}
		var code int
		if args.Background {
			args.selectedAlias = true
			code, err = runSSH(&args, dest)
			return code
		}
		var interrupted bool
		var final sessionEvent
		code, interrupted, final, err = prompt.connection.session.resume()
		if err != nil || interrupted {
			return code
		}
		prompt.finishConnection(dest, code, final)
	}
}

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
