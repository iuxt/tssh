package tssh

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// Only protocol questions cross the private session pipe, never replies or
// text scraped from the terminal. Index refers to the first occurrence.
type loginQuestion struct {
	Text         string
	Index, Count int
}

type loginQuestions struct {
	Path, Alias, User, Addr string
	Items                   []loginQuestion
	Skipped                 int
}

// Retain the binding for each imported rule, even after clearing the picker
// or trying another login. Do not keep the other questions alive.
type questionSource struct {
	text   string
	target loginQuestions
}

const (
	maxLoginQuestions = 16
	maxQuestionBytes  = 1024
)

func unsafeQuestionRune(r rune) bool {
	return r != '\t' && r != '\r' && r != '\n' && !unicode.IsPrint(r)
}

func terminalQuestion(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.Map(func(r rune) rune {
		if unsafeQuestionRune(r) || r == '\r' {
			return '�'
		}
		return r
	}, text)
	return strings.ReplaceAll(text, "\n", "\r\n")
}

func (q *loginQuestions) record(index int, text string, seen bool) {
	if seen {
		for i := range q.Items {
			if q.Items[i].Text == text {
				q.Items[i].Count++
				return
			}
		}
		return // Already counted as skipped.
	}
	if len(q.Items) >= maxLoginQuestions || len(text) > maxQuestionBytes || text == "" ||
		!utf8.ValidString(text) || strings.IndexFunc(text, unsafeQuestionRune) >= 0 {
		q.Skipped++
		return
	}
	q.Items = append(q.Items, loginQuestion{Text: text, Index: index, Count: 1})
}

// Do not save a prompt from a command-line override to a different target.
// Resolve only static configuration here: browsing must never re-run DNS,
// credential helpers or other login-time behavior.
func (q *loginQuestions) matches(c *tsshConfig) bool {
	if c == nil || c.configPath != q.Path || c.config == nil || c.config.byName[q.Alias] == nil {
		return false
	}
	host := c.getConfig(q.Alias, "HostName")
	if host == "" {
		host = q.Alias
	} else {
		var err error
		host, err = expandTokens(host, &sshParam{host: q.Alias}, "%h")
		if err != nil {
			return false
		}
	}
	user := c.getConfig(q.Alias, "User")
	if user == "" {
		var err error
		user, err = localLoginName()
		if err != nil {
			return false
		}
	}
	return q.User == user && q.Addr == joinHostPort(host, c.getConfig(q.Alias, "Port"))
}

func (p *sshPrompt) rememberQuestions(q *loginQuestions) {
	p.questions = nil
	if q != nil && p.currentHost() != nil && p.currentHost().Alias == q.Alias && q.matches(p.config) {
		p.questions = q
	}
}

func (p *sshPrompt) hasQuestions() bool {
	h := p.currentHost()
	return p.questions != nil && h != nil && h.Alias == p.questions.Alias && p.questions.matches(p.config)
}

func (p *sshPrompt) questionStatus() string {
	q := p.questions
	label := fmt.Sprintf("%s · 上次登录有 %d 个提示", q.Alias, len(q.Items))
	if q.Skipped > 0 {
		label += fmt.Sprintf("，跳过 %d 个", q.Skipped)
	}
	if p.notice != "" {
		label = p.notice
	}
	return promptShortcut("F7", "查看") + "  " + label
}

type questionMatch struct {
	rule        int // zero if no exact match, -1 for conflicting rules
	positional  bool
	otherTarget bool
	method      string
}

func (q *loginQuestions) matchQuestion(item loginQuestion, rules []answerRule) questionMatch {
	var m questionMatch
	for i, r := range rules {
		if r.byText && r.Question == item.Text {
			if m.rule != 0 {
				return questionMatch{rule: -1}
			}
			m.rule = i + 1
			m.method = answerMethods[r.method].name
			if src := r.result().source; src != nil {
				old := src.target
				m.otherTarget = old.Path != q.Path || old.Alias != q.Alias || old.User != q.User || old.Addr != q.Addr
			}
		} else if i+1 == item.Index && !r.byText && r.result().yamlAnswer != (yamlAnswer{}) {
			m.positional = true
		}
	}
	return m
}

type questionPicker struct {
	questions            *loginQuestions
	fromEditor           bool
	selected, offset     int
	matches              []questionMatch
	clearing, confirming bool
	err                  string
}

// A list import opens the editor above the picker. A trial login opens
// the picker above the existing editor, preserving its unfinished rules.
func (p *sshPrompt) pickingQuestions() bool {
	return p.picker != nil && (p.editor == nil || p.picker.fromEditor)
}

func (p *sshPrompt) openQuestionPicker() {
	q := p.questions
	idx := p.config.config
	i := slices.IndexFunc(idx.hosts, func(h yamlHost) bool { return h.Name == q.Alias })
	if i < 0 {
		return
	}
	host := idx.hosts[i]
	answers, _ := effectiveHostAnswers(hostAnswers(host.Options.Credentials.Answers), idx.profileAnswers, host.Profile)
	p.picker = newQuestionPicker(q, newAnswerRules(answers), false)
}

func newQuestionPicker(q *loginQuestions, rules []answerRule, fromEditor bool) *questionPicker {
	d := &questionPicker{questions: q, fromEditor: fromEditor}
	for _, item := range q.Items {
		d.matches = append(d.matches, q.matchQuestion(item, rules))
	}
	return d
}

func (p *sshPrompt) importQuestion() {
	d := p.picker
	item, m := d.questions.Items[d.selected], d.matches[d.selected]
	if m.rule < 0 {
		d.err = "提示原文匹配多条规则，请先处理重复规则。"
		return
	}
	if m.rule == 0 && m.positional && !d.confirming {
		d.confirming = true
		return
	}
	d.confirming = false
	if d.fromEditor {
		p.picker = nil
	} else {
		p.openEditor(false)
		if p.editor == nil {
			d.err = p.notice
			return
		}
		e := p.editor
		e.focusField(slices.IndexFunc(hostEditorFields, func(f hostEditorField) bool { return f.key == "Answers" }))
		e.openAnswerEditor(false)
	}
	a := p.editor.answerEditor
	if m.rule > 0 {
		a.selectField(m.rule-1, answerMethod)
		if m.otherTarget {
			a.notice = "该规则来自其他登录目标。按 Ctrl+D 删除，再按 F7 重新导入。"
		}
		return
	}
	// Reuse the blank row created on entry or by Ctrl+N. Never overwrite a
	// partial answer or shift an existing rule's question number.
	if len(a.rules) == 0 || a.rules[a.selected].hostAnswer != (hostAnswer{}) || a.rules[a.selected].method == answerManual {
		a.add()
	}
	r := &a.rules[a.selected]
	r.byText, r.Question = true, item.Text
	target := *d.questions
	target.Items = nil
	r.source = &questionSource{text: item.Text, target: target}
	a.selectField(a.selected, answerMethod)
}

func (p *sshPrompt) updateQuestionPicker(msg tea.Msg) (tea.Model, tea.Cmd) {
	d := p.picker
	if !d.fromEditor && !p.hasQuestions() {
		p.picker, p.questions = nil, nil
		return p, nil
	}
	n := len(d.questions.Items)
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = max(1, msg.Width), max(1, msg.Height)
		d.offset = 0
	case tea.KeyPressMsg:
		key := msg.String()
		d.err = ""
		if key == "ctrl+c" || key == "ctrl+q" {
			p.quit = true
			return p, tea.Quit
		}
		if d.clearing || d.confirming {
			switch key {
			case "esc", "n", "N", "enter":
				d.clearing, d.confirming = false, false
			case "y", "Y":
				if d.clearing {
					p.picker = nil
					if d.fromEditor {
						p.editor.captured = nil
						p.editor.answerEditor.notice = "已清除临时登录提示"
					} else {
						p.questions = nil
						p.notice = "已清除临时登录提示"
					}
				} else {
					p.importQuestion()
				}
			}
			return p, nil
		}
		switch key {
		case "esc", "f7":
			p.picker = nil
		case "ctrl+u":
			d.clearing = true
		case "ctrl+r":
			if d.fromEditor {
				return p.captureQuestions()
			}
		case "enter":
			if n != 0 {
				p.importQuestion()
			}
		case "up", "shift+tab", "down", "tab":
			if n != 0 {
				step := 1
				if key == "up" || key == "shift+tab" {
					step = -1
				}
				d.selected, d.offset = (d.selected+step+n)%n, 0
			}
		case "pgup", "pgdown":
			_, lines, size := p.questionPreview()
			if key == "pgdown" {
				d.offset = min(max(0, len(lines)-size), d.offset+size)
			} else {
				d.offset = max(0, d.offset-size)
			}
		}
	}
	return p, nil
}
