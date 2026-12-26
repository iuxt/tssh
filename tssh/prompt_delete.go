package tssh

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"gopkg.in/yaml.v3"
)

type hostDeleteDialog struct {
	alias    string
	document *hostConfigDocument
	index    int
	confirm  bool
	err      string
}

func (p *sshPrompt) openDeleteDialog() {
	p.notice = ""
	if p.currentHost() == nil {
		p.notice = "请先选择要删除的主机"
		return
	}
	if p.config == nil || p.config.configPath == "" {
		p.notice = "没有可写的主配置路径"
		return
	}
	doc, err := p.config.document()
	if err != nil {
		p.notice = "打开配置失败：" + err.Error()
		return
	}
	alias := p.currentHost().Alias
	index := doc.index(alias)
	if index < 0 {
		p.notice = "主机不存在"
		return
	}
	p.deleteDialog = &hostDeleteDialog{alias: alias, document: doc, index: index}
}

func (p *sshPrompt) updateDeleteDialog(msg tea.Msg) (tea.Model, tea.Cmd) {
	dialog := p.deleteDialog
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = max(1, msg.Width), max(1, msg.Height)
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "ctrl+q":
			p.deleteDialog, p.quit = nil, true
			return p, tea.Quit
		case "esc", "n", "N", "q", "Q":
			p.deleteDialog = nil
		case "tab", "shift+tab", "left", "right", "up", "down":
			dialog.confirm = !dialog.confirm
		case "y", "Y":
			p.deleteHost()
		case "enter":
			if dialog.confirm {
				p.deleteHost()
			} else {
				p.deleteDialog = nil
			}
		}
	}
	return p, nil
}

func (p *sshPrompt) deleteHost() {
	dialog := p.deleteDialog
	content, err := dialog.document.change(func(hosts *yaml.Node) error {
		hosts.Content = slices.Delete(hosts.Content, dialog.index, dialog.index+1)
		return nil
	})
	var refreshed *tsshConfig
	if err == nil {
		refreshed, err = dialog.document.save(content, p.config.home)
	}
	if err != nil {
		dialog.err, dialog.confirm = "删除失败："+err.Error(), false
		return
	}
	cursor := p.cursor
	userConfig, p.config = refreshed, refreshed
	if p.questions != nil && p.questions.Alias == dialog.alias {
		p.questions = nil
	}
	p.hosts = getAllHosts()
	p.detailCache = nil
	p.filterHosts()
	p.cursor = max(0, min(cursor, len(p.visible)-1))
	p.detailFocus = false
	p.deleteDialog = nil
	p.notice = "已删除：" + dialog.alias
}

func (p *sshPrompt) deleteDialogView(background string) string {
	dialog := p.deleteDialog
	width, height := max(1, p.width), max(1, p.height)
	panelWidth := min(76, width)
	innerWidth := max(1, panelWidth-4)
	cancel, confirm := " 取消 ", " 删除 "
	if dialog.confirm {
		confirm = promptColor("1;37;41", confirm)
	} else {
		cancel = promptColor(promptActive, cancel)
	}
	buttons := cancel + "    " + confirm
	rows := []string{promptColor("1;31", "删除主机？"), "主机：" + dialog.alias}
	rows = append(rows, "文件："+truncatePromptMiddle(dialog.document.path, max(1, innerWidth-6)))
	rows = append(rows, "将删除此主机及其保存的密码，保留模板。此操作不可撤销。")
	if dialog.err != "" {
		rows = append(rows, promptColor("1;31", dialog.err))
	}
	keys := "Tab/←→ 选择 · Enter 确认 · y 删除 · Esc/n 取消"
	if innerWidth < 60 {
		keys = "Tab切换 Enter确认 y删除 Esc取消"
	}
	rows = append(rows, "", buttons, keys)
	if width < 32 || height < len(rows)+2 {
		// Keep the target, choices and cancellation visible on small terminals.
		rows = []string{"删除：" + dialog.alias, buttons, "y 删除  Esc 取消"}
		if dialog.err != "" {
			rows = append(rows, promptColor("1;31", dialog.err))
		}
	}
	var panel []string
	if width >= 32 && height >= len(rows)+2 {
		border := strings.Repeat("─", panelWidth-2)
		panel = append(panel, "╭"+border+"╮")
		for _, row := range rows {
			panel = append(panel, "│ "+fitPromptText(row, innerWidth)+" │")
		}
		panel = append(panel, "╰"+border+"╯")
	} else {
		panelWidth = width
		for _, row := range rows[:min(len(rows), height)] {
			panel = append(panel, fitPromptText(row, width))
		}
	}
	return promptOverlay(background, panel, width, height, panelWidth)
}
