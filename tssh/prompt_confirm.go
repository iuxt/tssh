package tssh

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type confirmationDialog struct {
	title, action string
	details       []string
	message       string
	onConfirm     func() error
	confirm       bool
	err           string
}

func (p *sshPrompt) updateConfirmation(msg tea.Msg) (tea.Model, tea.Cmd) {
	d := p.confirmDialog
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return p, nil
	}
	k := key.String()
	if k == "ctrl+c" || k == "ctrl+q" {
		p.confirmDialog, p.quit = nil, true
		return p, tea.Quit
	}
	if done, accept := d.choose(k); done {
		if accept {
			if err := d.onConfirm(); err != nil {
				d.err, d.confirm = err.Error(), false
				return p, nil
			}
		}
		p.confirmDialog = nil
	}
	return p, nil
}

func (d *confirmationDialog) choose(key string) (done, accept bool) {
	switch key {
	case "esc", "n", "N", "q", "Q":
		return true, false
	case "tab", "shift+tab", "left", "right", "up", "down":
		d.confirm = !d.confirm
	case "enter":
		return true, d.confirm
	case "y", "Y":
		return true, true
	}
	return false, false
}

func (d *confirmationDialog) rows(inner, available int) []string {
	cancel, confirm := " 取消 ", " "+d.action+" "
	if d.confirm {
		confirm = promptColor("1;37;41", confirm)
	} else {
		cancel = promptColor(promptActive, cancel)
	}
	buttons := cancel + "    " + confirm
	keys := "Tab/←→ 选择 · Enter 确认 · y " + d.action + " · Esc/n 取消"
	if inner < ansi.StringWidth(keys) {
		keys = "Tab切换 Enter确认 y" + d.action + " Esc取消"
	}
	if inner < ansi.StringWidth(keys) {
		keys = "y " + d.action + "  Esc/n 取消"
	}

	// Reserve room for the buttons and shortcut hint before adding detail.
	rows := []string{promptColor("1;31", d.title)}
	limit := available - 2
	if d.err != "" {
		limit--
	}
	// Keep the target visible when there is only room for a heading.
	if limit <= 1 && len(d.details) > 0 {
		rows[0] = promptColor("1;31", truncatePromptMiddle(d.action+" "+connectionText(d.details[0]), inner))
	}
	for _, detail := range d.details {
		if len(rows) >= limit {
			break
		}
		rows = append(rows, truncatePromptMiddle(connectionText(detail), inner))
	}
	if d.message != "" && len(rows) < limit {
		lines := strings.Split(ansi.Hardwrap(d.message, inner, true), "\n")
		rows = append(rows, lines[:min(len(lines), limit-len(rows))]...)
	}
	if d.err != "" && available >= 4 {
		rows = append(rows, promptColor("1;31", connectionText(d.err)))
	}
	if len(rows)+2 < available {
		rows = append(rows, "")
	}
	rows = append(rows, buttons, keys)
	return rows[:min(len(rows), available)]
}

func confirmationSize(width, height int) (inner, available int) {
	if width >= 22 && height >= 6 {
		return min(76, width) - 4, height - 2
	}
	return width, height
}

func (d *confirmationDialog) view(background string, width, height int) string {
	inner, available := confirmationSize(width, height)
	panelWidth := width
	var panel []string
	if available < height {
		panelWidth = inner + 4
		border := strings.Repeat("─", panelWidth-2)
		panel = append(panel, "╭"+border+"╮")
		for _, row := range d.rows(inner, available) {
			panel = append(panel, "│ "+fitPromptText(row, inner)+" │")
		}
		panel = append(panel, "╰"+border+"╯")
	} else {
		for _, row := range d.rows(width, height) {
			panel = append(panel, fitPromptText(row, width))
		}
	}
	return promptOverlay(background, panel, width, height, panelWidth)
}
