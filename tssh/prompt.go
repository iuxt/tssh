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
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

var promptCursorIcon = "›"
var promptSelectedIcon = "✓"

const (
	defaultPromptPageSize = 10
	defaultPromptWidth    = 80
	promptPanelTop        = 2
	promptBodyTop         = promptPanelTop + 2
	promptChromeRows      = promptBodyTop + 3
)

// sshPrompt owns selection and search state; rendering lives in prompt_style.go.
type sshPrompt struct {
	hosts                 []*sshHost
	visible               []*sshHost
	cursor                int
	helpOffset            int
	detailOffset          int
	detailFocus           bool
	showAllConfig         bool
	config                *tsshConfig
	detailCache           map[*sshHost][]promptConfigEntry
	width, height         int
	keywords, query       string
	search, showShortcuts bool
	selected              *sshHost
	startSession          func(string) (*promptSession, error)
	startCapture          func(string, []byte) (*promptSession, error)
	connection            *connectionDialog
	questions             *loginQuestions
	picker                *questionPicker
	quit                  bool
	editor                *hostConfigEditor
	deleteDialog          *hostDeleteDialog
	notice                string
}

func newSSHPrompt(hosts []*sshHost, keywords string) *sshPrompt {
	p := &sshPrompt{hosts: hosts, keywords: keywords, width: defaultPromptWidth,
		height: defaultPromptPageSize + promptChromeRows}
	p.filterHosts()
	return p
}

func (p *sshPrompt) Init() tea.Cmd { return nil }

func calculatePromptPageSize(height int) int {
	if height <= 0 {
		return defaultPromptPageSize
	}
	return max(1, height-promptChromeRows)
}

func (p *sshPrompt) pageSize() int { return calculatePromptPageSize(p.height) }

func (p *sshPrompt) currentHost() *sshHost {
	if p.cursor < 0 || p.cursor >= len(p.visible) {
		return nil
	}
	return p.visible[p.cursor]
}

func matchHost(h *sshHost, keywords []string) bool {
	host, alias, labels := strings.ToLower(h.Host), strings.ToLower(h.Alias), strings.ToLower(h.GroupLabels)
	for _, keyword := range keywords {
		if !strings.Contains(host, keyword) && !strings.Contains(alias, keyword) && !strings.Contains(labels, keyword) {
			return false
		}
	}
	return true
}

func (p *sshPrompt) filterHosts() {
	selected := p.currentHost()
	keywords := strings.Fields(strings.ToLower(p.keywords + " " + p.query))
	p.visible = nil
	p.cursor, p.detailOffset = 0, 0
	for _, host := range p.hosts {
		if matchHost(host, keywords) {
			if host == selected {
				p.cursor = len(p.visible)
			}
			p.visible = append(p.visible, host)
		}
	}
}

func (p *sshPrompt) move(offset int) {
	if p.showShortcuts {
		p.helpOffset = max(0, min(p.helpOffset+offset, len(promptHelp(p.bodyWidth()))-p.pageSize()))
		return
	}
	if p.detailFocus {
		p.detailOffset = max(0, min(p.detailOffset+offset, len(p.detailLines())-p.pageSize()))
		return
	}
	previous := p.cursor
	p.cursor = max(0, min(p.cursor+offset, len(p.visible)-1))
	if previous != p.cursor {
		p.detailOffset = 0
	}
}

func (p *sshPrompt) jump(end bool) {
	if p.showShortcuts {
		p.helpOffset = 0
		if end {
			p.helpOffset = max(0, len(promptHelp(p.bodyWidth()))-p.pageSize())
		}
	} else if p.detailFocus {
		p.detailOffset = 0
		if end {
			p.detailOffset = max(0, len(p.detailLines())-p.pageSize())
		}
	} else {
		p.cursor, p.detailOffset = 0, 0
		if end {
			p.cursor = max(0, len(p.visible)-1)
		}
	}
}

func (p *sshPrompt) clearSearch() {
	p.search, p.keywords, p.query = false, "", ""
	p.filterHosts()
}

func (p *sshPrompt) toggleSearch() {
	p.detailFocus = false
	p.search = !p.search
	p.query = ""
	p.filterHosts()
}

func (p *sshPrompt) appendQuery(text string) {
	// Pasted newlines are search separators, never actions or terminal controls.
	p.query += strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	p.filterHosts()
}

func (p *sshPrompt) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if p.connection != nil {
		return p.updateConnection(msg)
	}
	if p.deleteDialog != nil {
		return p.updateDeleteDialog(msg)
	}
	if p.pickingQuestions() {
		return p.updateQuestionPicker(msg)
	}
	if p.editor != nil {
		return p.updateEditor(msg)
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = max(1, msg.Width), max(1, msg.Height)
	case tea.PasteMsg:
		if p.search {
			p.appendQuery(msg.Content)
		}
	case tea.MouseWheelMsg:
		p.wheelPrompt(msg)
	case tea.KeyPressMsg:
		key := msg.String()
		switch key {
		case "ctrl+c", "ctrl+q":
			p.quit = true
			return p, tea.Quit
		case "up", "shift+tab", "ctrl+k":
			p.move(-1)
		case "down", "tab", "ctrl+j":
			p.move(1)
		case "pgup", "pgdown":
			direction := -1
			if key == "pgdown" {
				direction = 1
			}
			if p.showShortcuts || p.detailFocus || p.search {
				p.move(direction * p.pageSize())
			} else {
				p.reorderHost(direction)
			}
		case "left", "ctrl+h", "ctrl+u", "ctrl+b":
			p.move(-p.pageSize())
		case "right", "ctrl+l", "ctrl+d", "ctrl+f":
			p.move(p.pageSize())
		case "home":
			p.jump(false)
		case "end":
			p.jump(true)
		case "f2":
			if !p.showShortcuts {
				p.detailFocus = !p.detailFocus
			}
		case "f3":
			if !p.showShortcuts {
				p.showAllConfig = !p.showAllConfig
				p.detailOffset = 0
			}
		case "f4", "f5":
			if !p.showShortcuts {
				p.openEditor(key == "f4")
			}
		case "f7":
			if !p.showShortcuts && !p.search && p.hasQuestions() {
				p.openQuestionPicker()
			}
		case "delete", "f6":
			if !p.search && !p.showShortcuts {
				p.openDeleteDialog()
			}
		case "ctrl+e":
			p.clearSearch()
		case "/":
			p.toggleSearch()
		case "?":
			p.showShortcuts = !p.showShortcuts
		case "esc":
			if p.showShortcuts {
				p.showShortcuts = false
			} else if p.detailFocus {
				p.detailFocus = false
			} else if p.search {
				p.toggleSearch()
			}
		case "enter":
			if p.showShortcuts {
				break
			}
			if p.currentHost() == nil {
				break
			}
			if p.search {
				p.keywords = strings.TrimSpace(p.keywords + " " + p.query)
				p.query, p.search = "", false
			} else {
				return p.connect()
			}
		default:
			if p.search {
				if key == "backspace" {
					chars := []rune(p.query)
					if len(chars) > 0 {
						p.query = string(chars[:len(chars)-1])
						p.filterHosts()
					}
				} else if msg.Text != "" {
					p.appendQuery(msg.Text)
				}
			} else {
				switch key {
				case "n", "N", "e", "E":
					if !p.showShortcuts {
						p.openEditor(key == "n" || key == "N")
					}
				case "v", "V":
					if !p.showShortcuts {
						p.detailFocus = !p.detailFocus
					}
				case "a", "A":
					if !p.showShortcuts {
						p.showAllConfig = !p.showAllConfig
						p.detailOffset = 0
					}
				case "q", "Q":
					p.quit = true
					return p, tea.Quit
				case "k", "K":
					p.move(-1)
				case "j", "J":
					p.move(1)
				case "h", "H", "u", "U", "b", "B":
					p.move(-p.pageSize())
				case "l", "L", "d", "D", "f", "F":
					p.move(p.pageSize())
				case "g":
					p.jump(false)
				case "G":
					p.jump(true)
				}
			}
		}
	}
	return p, nil
}

func (prompt *sshPrompt) chooseAlias() (string, bool, error) {
	// Keep the stty fallback for older Windows terminals, whose custom reader
	// cannot be detected as a TTY by Bubble Tea.
	if state, _ := makeStdinRaw(); state != nil {
		defer resetStdin(state)
	}
	prompt.selected = nil
	if enableDebugLogging && tmuxDebugPaneWriter == nil {
		enableDebugLogging = false
		defer func() { enableDebugLogging = true }()
	}
	opts, cancelReader := newTeaOptions(nil)
	defer cancelReader()
	program := tea.NewProgram(prompt, append(opts, tea.WithOutput(os.Stderr))...)
	_, err := program.Run()
	if prompt.connection != nil && (err != nil || !prompt.connection.handoff) {
		prompt.cancelConnection()
	}
	if err != nil {
		return "", false, fmt.Errorf("打开主机选择界面失败：%w", err)
	}
	if prompt.quit || prompt.selected == nil {
		return "", true, nil
	}

	return prompt.selected.Alias, false, nil
}

func newHostPrompt(keywords string) *sshPrompt {
	prompt := newSSHPrompt(getAllHosts(), keywords)
	prompt.config = userConfig
	return prompt
}

func promptForDestination(dest string) *sshPrompt {
	if !isTerminal || strings.ContainsAny(dest, ".:[]@") {
		return nil
	}

	hosts := getAllHosts()
	for _, host := range hosts {
		if host.Alias == dest {
			return nil
		}
	}

	keywords := strings.Fields(strings.ToLower(dest))
	for _, host := range hosts {
		if matchHost(host, keywords) {
			if _, err := lookupHostWithTimeout(dest, 200*time.Millisecond); err != nil {
				return newHostPrompt(dest)
			}
			return nil
		}
	}
	return nil
}
