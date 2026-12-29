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
	"os/signal"
	"strings"

	"github.com/trzsz/go-arg"
)

const (
	kExitCodeArgsInvalid          = 11
	kExitCodeUserConfig           = 12
	kExitCodeSetupWinVT           = 13
	kExitCodeNoDestHost           = 14
	kExitCodeBackground           = 15
	kExitCodeLoginFailed          = 16
	kExitCodeIoFwFailed           = 17
	kExitCodeSubFwFailed          = 18
	kExitCodeStartFailed          = 19
	kExitCodeShellFailed          = 20
	kExitCodeStdinFailed          = 21
	kExitCodeTransferFilterFailed = 22
	kExitCodeOpenSession          = 23
	kExitCodeForwardFailed        = 24
	kExitCodeToolsError           = 101
	kExitCodeConsoleKill          = 203
	kExitCodeForceExit            = 204
	kExitCodeKeepAlive            = 205
	kExitCodeSignalKill           = 206
	kExitCodeTmuxDetach           = 207
)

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

// TsshMain runs the command-line client and returns its exit status.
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
