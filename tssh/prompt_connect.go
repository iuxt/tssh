package tssh

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type connectionDialog struct {
	session         *promptSession
	hostKey         *hostKeyDialog
	frame           int
	target, failure string
	handoff         bool
}

type connectionTick struct{ dialog *connectionDialog }
type connectionUpdate struct {
	dialog *connectionDialog
	sessionEvent
}

func (d *connectionDialog) tick() tea.Cmd {
	return tea.Tick(90*time.Millisecond, func(time.Time) tea.Msg { return connectionTick{d} })
}

func (d *connectionDialog) next() tea.Msg {
	return connectionUpdate{d, d.session.read()}
}

func (p *sshPrompt) connect() (tea.Model, tea.Cmd) {
	p.selected = p.currentHost()
	if p.startSession == nil { // -f launches a detached process after selection.
		return p, tea.Quit
	}
	return p.beginConnection(p.startSession(p.selected.Alias))
}

func (p *sshPrompt) beginConnection(session *promptSession, err error) (tea.Model, tea.Cmd) {
	p.notice = ""
	if err != nil {
		p.connection = &connectionDialog{failure: err.Error()}
		return p, nil
	}
	d := &connectionDialog{session: session}
	p.connection = d
	return p, tea.Batch(d.tick(), d.next)
}

func (p *sshPrompt) finishConnection(dest string, code int, final sessionEvent) {
	p.connection, p.selected, p.notice = nil, nil, ""
	if p.editor != nil && code == kExitCodeSignalKill {
		p.editor.answerEditor.notice = "已取消试登录。"
	} else if final.Failure != "" {
		p.connection = &connectionDialog{failure: final.Failure}
	} else if p.editor != nil {
		p.finishCapture(code, final.Questions)
	} else if code != 0 {
		p.notice = fmt.Sprintf("%s 连接已结束（退出码 %d）", dest, code)
	}
}

func (p *sshPrompt) cancelConnection() {
	if d := p.connection; d != nil && d.session != nil {
		d.session.cancel()
	}
	p.connection, p.selected = nil, nil
}

func (p *sshPrompt) updateConnection(msg tea.Msg) (tea.Model, tea.Cmd) {
	d := p.connection
	if d.handoff {
		return p, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = max(1, msg.Width), max(1, msg.Height)
		if d.hostKey != nil {
			d.hostKey.resize(p.width, p.height)
		}
	case connectionTick:
		if msg.dialog == d && d.failure == "" {
			d.frame++
			return p, d.tick()
		}
	case connectionUpdate:
		if msg.dialog != d {
			break
		}
		switch {
		case msg.HostKey != nil:
			d.hostKey = msg.HostKey.dialog(p.width, p.height)
			return p, d.next
		case msg.Terminal:
			d.handoff = true
			return p, tea.Quit
		case msg.Failure != "":
			_ = d.session.cmd.Wait()
			d.session.close()
			d.session = nil
			d.hostKey = nil
			d.failure = msg.Failure
		default:
			d.target = msg.Target
			return p, d.next
		}
	case tea.KeyPressMsg:
		key := msg.String()
		if h := d.hostKey; h != nil && key != "ctrl+c" && key != "ctrl+q" {
			if h.decide(key) {
				if !h.accepted {
					p.cancelConnection()
				} else if _, err := d.session.ack.Write([]byte{approveHostKey}); err != nil {
					p.cancelConnection()
					p.connection = &connectionDialog{failure: "无法确认主机密钥：" + err.Error()}
				} else {
					d.hostKey = nil
				}
			}
			return p, nil
		}
		switch key {
		case "esc":
			p.cancelConnection()
		case "enter":
			if d.failure != "" {
				p.cancelConnection()
			}
		case "ctrl+c", "ctrl+q":
			p.cancelConnection()
			if p.editor != nil && key == "ctrl+c" {
				p.editor.answerEditor.notice = "已取消试登录。"
				break
			}
			p.quit = true
			return p, tea.Quit
		}
	}
	return p, nil
}

// Errors may include server-supplied text. Keep control sequences out of
// both the layout calculations and the terminal.
func connectionText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(s))
}

// Match only full SGR sequences, never ordinary text in the host list.
var dimConnectionBackground = strings.NewReplacer(
	"\033["+promptAccent+"m", "\033[1;38;2;112;142;101m",
	"\033["+promptActive+"m", "\033[1;38;2;48;52;70;48;2;112;142;101m",
	"\033["+promptSurface+"m", "\033[38;2;146;152;177;48;2;36;39;54m",
	"\033[0;"+promptSurface+"m", "\033[0;38;2;146;152;177;48;2;36;39;54m",
	"\033["+promptMuted+"m", "\033[38;2;117;125;148m",
	"\033["+promptRule+"m", "\033[38;2;102;111;137m",
)

func (p *sshPrompt) connectionRows(inner, available int) []string {
	d := p.connection
	frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
	if isRunningOnOldWindows.Load() {
		frames = []rune("|/-\\")
	}
	title, action := "正在连接", promptShortcut("Esc", "取消连接")
	var name string
	if p.editor != nil {
		title = "正在试登录"
		name = strings.TrimSpace(p.editor.values[0])
	} else {
		name = p.currentHost().Alias
	}
	if inner >= 10 {
		title = promptColor(promptAccent, string(frames[d.frame%len(frames)])) + " " + promptColor("1", title)
	}
	alias := promptColor(promptAccent, truncatePromptMiddle(name, inner))
	if d.failure != "" {
		title, action = promptColor("1;31", "连接失败"), promptShortcut("Esc", "返回列表")
		if p.editor != nil {
			action = promptShortcut("Esc", "返回登录应答")
		}
	}
	switch available {
	case 1:
		return []string{title}
	case 2:
		return []string{title, action}
	}
	if d.failure != "" {
		lines := strings.Split(ansi.Hardwrap(connectionText(d.failure), inner, true), "\n")
		rows := []string{title}
		if available >= 4 {
			rows = append(rows, alias)
		}
		if available >= 6 {
			rows = append(rows, "")
		}
		n := available - len(rows) - 1
		if len(lines) > n {
			lines = lines[len(lines)-n:]
			lines[0] = "…" + promptTextTail(lines[0], inner-1)
		}
		return append(append(rows, lines...), action)
	}
	if available == 3 {
		return []string{title, alias, action}
	}
	target := ""
	if d.target != "" {
		target = truncatePromptMiddle(connectionText(d.target), inner)
	} else if p.editor == nil {
		target = p.promptTarget(inner)
	}
	if available < 7 {
		return []string{title, alias, target, action}
	}
	return []string{"", title, "", alias, target, "", action}
}

func (p *sshPrompt) connectionView(background string, width, height int) string {
	if h := p.connection.hostKey; h != nil {
		return h.content(background)
	}
	panelWidth := min(width, 44)
	border := width >= 18 && height >= 5
	inner, available := panelWidth, height
	if border {
		inner -= 4
		available -= 2
	}
	rows := p.connectionRows(inner, available)
	var panel []string
	if border {
		panel = append(panel, promptColor(promptAccent, "╭"+strings.Repeat("─", panelWidth-2)+"╮"))
	}
	for _, row := range rows {
		row = ansi.Truncate(row, inner, "")
		row = fitPromptText(strings.Repeat(" ", (inner-ansi.StringWidth(row))/2)+row, inner)
		if border {
			row = promptColor(promptAccent, "│") + " " + row + " " + promptColor(promptAccent, "│")
		}
		panel = append(panel, row)
	}
	if border {
		panel = append(panel, promptColor(promptAccent, "╰"+strings.Repeat("─", panelWidth-2)+"╯"))
	}
	for i, row := range panel {
		panel[i] = promptSurfaceLine(row, panelWidth, true)
	}
	return promptOverlay(dimConnectionBackground.Replace(background), panel, width, height, panelWidth)
}
