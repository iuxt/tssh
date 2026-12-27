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
	"strings"
	"time"

	"github.com/trzsz/trzsz-go/trzsz"
)

type transferOptions struct {
	enableTrzsz    bool
	enableZmodem   bool
	enableDragFile bool
	enableOSC52    bool
	disableFilter  bool
}

func isConfigNo(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "0", "false", "no", "off":
		return true
	default:
		return false
	}
}

func isConfigYes(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func getTransferOptions(args *sshArgs) transferOptions {
	enableTrzsz := !isConfigNo(getOptionConfig(args, "EnableTrzsz"))
	enableZmodem := !isConfigNo(getOptionConfig(args, "EnableZmodem"))
	enableDragFile := args.DragFile || isConfigYes(getOptionConfig(args, "EnableDragFile"))
	enableOSC52 := isConfigYes(getOptionConfig(args, "EnableOSC52"))
	return transferOptions{
		enableTrzsz:    enableTrzsz,
		enableZmodem:   enableZmodem,
		enableDragFile: enableDragFile,
		enableOSC52:    enableOSC52,
		disableFilter:  !enableTrzsz && !enableZmodem && !enableDragFile && !enableOSC52,
	}
}

func getDragFileUploadCommand(args *sshArgs) string {
	if dragFileUploadCommand := getOptionConfig(args, "DragFileUploadCommand"); dragFileUploadCommand != "" {
		return dragFileUploadCommand
	}
	return "rz"
}

func setupTransferFilter(sshConn *sshConnection) error {
	// not terminal or not tty
	if !isTerminal || !sshConn.tty {
		return nil
	}

	args := sshConn.param.args
	options := getTransferOptions(args)

	if options.disableFilter {
		onTerminalResize(func(width, height int) {
			currentTerminalWidth.Store(int32(width))
			_ = sshConn.session.WindowChange(height, width)
		})
		return nil
	}

	width, _, err := getTerminalSize()
	if err != nil {
		return fmt.Errorf("get terminal size failed: %v", err)
	}

	clientIn, writerIn := io.Pipe()
	readerOut, clientOut := io.Pipe()
	trzszFilter := newTransferFilter(sshConn, clientIn, clientOut, width, options)
	sshConn.isTransferringFiles = trzszFilter.IsTransferringFiles
	sshConn.serverIn, sshConn.serverOut = writerIn, readerOut

	// reset terminal and close on exit
	addOnExitFunc(func() {
		trzszFilter.ResetTerminal()
		trzszFilter.Close()
		// The local terminal reader can outlive the SSH session.
		_ = writerIn.Close()
	})

	// reset terminal size on resize
	onTerminalResize(func(width, height int) {
		currentTerminalWidth.Store(int32(width))
		trzszFilter.SetTerminalColumns(int32(width))
		_ = sshConn.session.WindowChange(height, width)
	})

	return nil
}

func newTransferFilter(sshConn *sshConnection, clientIn io.Reader, clientOut io.WriteCloser,
	width int, options transferOptions) *trzsz.TrzszFilter {
	trzsz.SetAffectedByWindows(false)
	args := sshConn.param.args
	// custom configuration
	defaultUploadPath := getOptionConfig(args, "DefaultUploadPath")
	defaultDownloadPath := getOptionConfig(args, "DefaultDownloadPath")
	progressColorPair := getOptionConfig(args, "ProgressColorPair")
	dragFileUploadCommand := getDragFileUploadCommand(args)

	// create a transfer filter for trzsz, zmodem, drag upload, and OSC52
	//
	//   os.Stdin  ┌────────┐   os.Stdin   ┌─────────────┐   ServerIn   ┌────────┐
	// ───────────►│        ├─────────────►│             ├─────────────►│        │
	//             │        │              │ TrzszFilter │              │        │
	// ◄───────────│ Client │◄─────────────┤             │◄─────────────┤ Server │
	//   os.Stdout │        │   os.Stdout  └─────────────┘   ServerOut  │        │
	// ◄───────────│        │◄──────────────────────────────────────────┤        │
	//   os.Stderr └────────┘                  stderr                   └────────┘
	trzszFilter := trzsz.NewTrzszFilter(clientIn, clientOut, sshConn.serverIn, sshConn.serverOut, trzsz.TrzszOptions{
		TerminalColumns: int32(width),
		DetectDragFile:  options.enableDragFile,
		DetectTraceLog:  args.TraceLog,
		EnableZmodem:    options.enableZmodem,
		EnableOSC52:     options.enableOSC52,
		DisableTrzsz:    !options.enableTrzsz,
	})

	// setup transfer config
	trzszFilter.SetDefaultUploadPath(defaultUploadPath)
	trzszFilter.SetDefaultDownloadPath(defaultDownloadPath)
	trzszFilter.SetDragFileUploadCommand(dragFileUploadCommand)
	trzszFilter.SetProgressColorPair(progressColorPair)

	// setup redraw screen
	trzszFilter.SetRedrawScreenFunc(sshConn.session.RedrawScreen)

	// setup tunnel connect for trzsz ( trz / tsz )
	trzszFilter.SetTunnelConnector(func(port int) net.Conn {
		conn, _ := sshConn.client.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
		return conn
	})

	return trzszFilter
}
