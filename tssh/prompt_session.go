package tssh

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Only foreground sessions selected in the TUI have a pair of private pipes.
// The SSH child must wait for an acknowledgement before touching the terminal:
// the prompt still owns the alternate screen, raw mode and stdin reader.
const promptSessionArg = "--tssh-prompt-session"

type sessionEvent struct {
	Target    string          `json:",omitempty"`
	Terminal  bool            `json:",omitempty"`
	Failure   string          `json:",omitempty"`
	Questions *loginQuestions `json:",omitempty"`
}

type promptSession struct {
	cmd         *exec.Cmd
	status, ack *os.File
	decoder     *json.Decoder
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
	if _, err := s.ack.Write([]byte{1}); err != nil {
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
	code, interrupted, err := waitSessionProcess(s.cmd)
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
	granted  chan struct{}
	helperMu sync.Mutex
	helpers  []*os.Process
}

var childTerminal *sessionTerminal

func newSessionTerminal(report, ready *os.File) *sessionTerminal {
	t := &sessionTerminal{report: report, granted: make(chan struct{})}
	go func() {
		var ack [1]byte
		_, err := io.ReadFull(ready, ack[:])
		_ = ready.Close()
		if err == nil && ack[0] == 1 {
			close(t.granted)
			return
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
	<-t.granted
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
