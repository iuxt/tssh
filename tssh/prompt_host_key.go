package tssh

import (
	"errors"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-isatty"
)

// Only public key identification data crosses the session pipe.
type hostKeyPrompt struct {
	Host, Algorithm, Fingerprint string
	Changed                      bool
}

// The same dialog runs over the host list or editor, and as a standalone
// program for direct logins and jump hosts after terminal handoff.
type hostKeyDialog struct {
	confirmationDialog
	description          string
	width, height        int
	fits, done, accepted bool
}

func (h *hostKeyPrompt) dialog(width, height int) *hostKeyDialog {
	d := &hostKeyDialog{}
	d.title, d.action = "信任此主机密钥？", "信任"
	warning := "首次连接，请核对指纹。确认后将保存密钥并继续连接。"
	if h.Changed {
		d.title, d.action = "主机密钥已变更！", "替换"
		warning = "可能存在中间人攻击！请向管理员核对指纹。确认后将替换旧密钥并继续连接。"
	}
	d.description = strings.Join([]string{
		"主机：" + visibleQuestion(h.Host),
		"密钥类型：" + visibleQuestion(h.Algorithm),
		h.Fingerprint, warning,
	}, "\n")
	d.resize(width, height)
	return d
}

func (d *hostKeyDialog) resize(width, height int) {
	d.width, d.height = max(1, width), max(1, height)
	inner, available := confirmationSize(d.width, d.height)
	// Never offer to trust a truncated host identity or fingerprint.
	d.details = strings.Split(ansi.Hardwrap(d.description, inner, true), "\n")
	d.fits = inner >= ansi.StringWidth(d.title) && len(d.details)+3 <= available
	if !d.fits {
		d.confirm = false
	}
}

func (d *hostKeyDialog) content(background string) string {
	if d.fits {
		return d.view(background, d.width, d.height)
	}
	panel := []string{fitPromptText("请放大终端核对主机指纹", d.width)}
	if d.height > 1 {
		panel = append(panel, fitPromptText("Esc 取消", d.width))
	}
	return promptOverlay(background, panel, d.width, d.height, d.width)
}

func (d *hostKeyDialog) decide(key string) bool {
	done, accept := d.choose(key)
	if !d.fits {
		d.confirm = false
		return done && !accept
	}
	d.accepted = accept
	return done
}

func (d *hostKeyDialog) Init() tea.Cmd { return nil }

func (d *hostKeyDialog) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if d.done {
		return d, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		d.resize(msg.Width, msg.Height)
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" || key == "ctrl+q" || d.decide(key) {
			d.done = true
			return d, tea.Quit
		}
	}
	return d, nil
}

func (d *hostKeyDialog) View() tea.View {
	v := tea.NewView(d.content(strings.Repeat(" ", d.width)))
	v.AltScreen = true
	return v
}

func (h *hostKeyPrompt) ask() (handled bool, err error) {
	if childTerminal != nil && childTerminal.askHostKey(h) {
		return true, nil
	}
	isTTY := func(f *os.File) bool {
		return isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd())
	}
	if !isTerminal || !isTTY(os.Stdin) || !isTTY(os.Stderr) {
		return false, nil
	}
	width, height, err := getTerminalSize()
	if err != nil {
		return false, nil
	}
	d := h.dialog(width, height)
	state, err := makeStdinRaw()
	if err != nil {
		return true, err
	}
	defer resetStdin(state)
	opts, cancelReader := newTeaOptions(nil)
	defer cancelReader()
	program := tea.NewProgram(d, append(opts, tea.WithOutput(os.Stderr))...)
	if _, err := program.Run(); err != nil {
		return true, err
	}
	if !d.accepted {
		return true, errors.New("host key not trusted")
	}
	return true, nil
}
