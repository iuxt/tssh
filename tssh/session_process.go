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
	"syscall"
	"time"
)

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
