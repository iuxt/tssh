package tssh

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

// Only foreground sessions selected in the TUI have a pair of private pipes.
// The SSH child must wait for an acknowledgement before touching the terminal:
// the prompt still owns the alternate screen, raw mode and stdin reader.
const promptSessionArg = "--tssh-prompt-session"
const promptCaptureArg = "--tssh-prompt-capture"

// A host key approval authorizes just the pending key, never terminal input.
const (
	grantTerminal  byte = 1
	approveHostKey byte = 2
)

type sessionEvent struct {
	HostKey   *hostKeyPrompt  `json:",omitempty"`
	Target    string          `json:",omitempty"`
	Terminal  bool            `json:",omitempty"`
	Failure   string          `json:",omitempty"`
	Questions *loginQuestions `json:",omitempty"`
}

type promptSession struct {
	cmd         *exec.Cmd
	status, ack *os.File
	decoder     *json.Decoder
	capture     bool
}

func startPromptSession(cmd *exec.Cmd) (*promptSession, error) {
	status, report, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer report.Close()
	ready, ack, err := os.Pipe()
	if err != nil {
		status.Close()
		return nil, err
	}
	defer ready.Close()
	s := &promptSession{cmd: cmd, status: status, ack: ack, decoder: json.NewDecoder(status)}
	if err := startWithSessionPipes(cmd, report, ready); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

// The draft can contain secrets. Send it only over the private parent-to-child
// pipe, before the child can request the terminal or start any helpers.
func startCaptureSession(cmd *exec.Cmd, content []byte) (*promptSession, error) {
	s, err := startPromptSession(cmd)
	if err != nil {
		return nil, err
	}
	s.capture = true
	if err := writeMessage(s.ack, content); err != nil {
		s.cancel()
		return nil, err
	}
	return s, nil
}

func (s *promptSession) close() {
	_ = s.status.Close()
	_ = s.ack.Close()
}

func (s *promptSession) cancel() {
	// Give the child a chance to terminate ProxyCommand and credential
	// helpers. It may still be starting or blocked in a system call.
	_ = s.ack.Close()
	timer := time.AfterFunc(500*time.Millisecond, func() { _ = s.cmd.Process.Kill() })
	_ = s.cmd.Wait()
	timer.Stop()
	_ = s.status.Close()
}

func (s *promptSession) read() sessionEvent {
	var event sessionEvent
	if err := s.decoder.Decode(&event); err != nil {
		return sessionEvent{Failure: "SSH 进程在连接完成前退出"}
	}
	return event
}

// resume runs only after Bubble Tea has restored the terminal. A password
// prompt can precede a login failure, so keep listening for a final error.
func (s *promptSession) resume() (int, bool, sessionEvent, error) {
	defer s.close()
	// Register before granting terminal access so even the first prompt
	// can be interrupted without losing the editor.
	signals := sessionSignals()
	defer signal.Stop(signals)
	if s.capture && isTerminal {
		// Ctrl+C can kill a child inside ReadPassword before it restores echo.
		fd := int(os.Stdin.Fd())
		if state, err := term.GetState(fd); err == nil {
			defer term.Restore(fd, state)
		}
	}
	if _, err := s.ack.Write([]byte{grantTerminal}); err != nil {
		_ = s.cmd.Wait()
		return kExitCodeLoginFailed, false, sessionEvent{Failure: "SSH 进程未能接管终端"}, nil
	}
	final := make(chan sessionEvent, 1)
	go func() {
		var event sessionEvent
		if err := s.decoder.Decode(&event); err != nil {
			event = sessionEvent{} // EOF is normal for a session without questions.
		}
		final <- event
	}()
	code, interrupted, err := waitSessionProcess(s.cmd, signals, s.capture)
	return code, interrupted, <-final, err
}

// In the session process only. Never send terminal input, passwords or
// command output through the status pipe.
type sessionTerminal struct {
	report   *os.File
	mu       sync.Mutex
	pending  strings.Builder
	acquired bool
	loggedIn bool
	granted  chan byte
	helperMu sync.Mutex
	helpers  []*os.Process
}

var childTerminal *sessionTerminal

func openSessionPipes(capture bool) (*sessionTerminal, []byte, error) {
	report, ready, err := openSessionFiles()
	if err != nil {
		return nil, nil, err
	}
	var draft []byte
	if capture {
		draft, err = readMessage(ready)
		if err != nil {
			report.Close()
			ready.Close()
			return nil, nil, err
		}
	}
	return newSessionTerminal(report, ready), draft, nil
}

func newSessionTerminal(report, ready *os.File) *sessionTerminal {
	t := &sessionTerminal{report: report, granted: make(chan byte)}
	go func() {
		defer ready.Close()
		var ack [1]byte
		for {
			if _, err := io.ReadFull(ready, ack[:]); err != nil {
				break
			}
			t.granted <- ack[0]
			if ack[0] == grantTerminal {
				return
			}
		}
		// The prompt closed its pipe before handing over the terminal.
		// Do not leave an external helper running after Esc.
		t.helperMu.Lock()
		for _, p := range t.helpers {
			_ = p.Kill()
		}
		os.Exit(kExitCodeLoginFailed)
	}()
	return t
}

func startLoginCommand(cmd *exec.Cmd) error {
	t := childTerminal
	if t == nil {
		return cmd.Start()
	}
	t.helperMu.Lock()
	defer t.helperMu.Unlock()
	if err := cmd.Start(); err != nil {
		return err
	}
	t.helpers = append(t.helpers, cmd.Process)
	return nil
}

func (t *sessionTerminal) target(param *sshParam) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.acquired {
		t.send(sessionEvent{Target: param.user + "@" + param.addr})
	}
}

func (t *sessionTerminal) send(event sessionEvent) {
	if err := json.NewEncoder(t.report).Encode(event); err != nil {
		os.Exit(kExitCodeLoginFailed)
	}
}

// Keep warnings and server banners off the alternate screen until the
// terminal is ours. Bound the amount queued by a chatty peer.
func loginOutput(text string) error {
	if t := childTerminal; t != nil {
		t.mu.Lock()
		if !t.acquired && t.pending.Len()+len(text) <= 64*1024 {
			t.pending.WriteString(text)
			t.mu.Unlock()
			return nil
		}
		t.mu.Unlock()
		takeSessionTerminal()
	}
	_, err := os.Stderr.WriteString(text)
	return err
}

// The mutex serializes host key requests (including jump hosts) with the
// terminal handoff. After handoff the child owns the interactive prompt.
func (t *sessionTerminal) askHostKey(prompt *hostKeyPrompt) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.acquired {
		return false
	}
	t.send(sessionEvent{HostKey: prompt})
	if <-t.granted != approveHostKey {
		os.Exit(kExitCodeLoginFailed)
	}
	return true
}

func takeSessionTerminal() {
	t := childTerminal
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.acquired {
		return
	}
	t.send(sessionEvent{Terminal: true})
	if <-t.granted != grantTerminal {
		os.Exit(kExitCodeLoginFailed)
	}
	if isTerminal {
		if err := setupVirtualTerminal(); err != nil {
			t.send(sessionEvent{Failure: err.Error()})
			os.Exit(kExitCodeSetupWinVT)
		}
	}
	t.acquired = true
	_, _ = os.Stderr.WriteString(t.pending.String())
	t.pending.Reset()
}
