package tssh

import (
	"fmt"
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
	questions        *loginQuestions
	selected, offset int
	matches          []questionMatch
	err              string
}

func newQuestionPicker(q *loginQuestions, rules []answerRule) *questionPicker {
	d := &questionPicker{questions: q}
	for _, item := range q.Items {
		d.matches = append(d.matches, q.matchQuestion(item, rules))
	}
	return d
}

func (p *sshPrompt) selectQuestion() {
	d := p.picker
	item, m := d.questions.Items[d.selected], d.matches[d.selected]
	switch {
	case m.rule < 0:
		d.err = "提示原文匹配多条规则，请先处理重复规则。"
	case m.rule == 0 && m.positional:
		p.confirmDialog = &confirmationDialog{
			title: "导入登录提示？", action: "导入",
			details: []string{"提示原文：「" + visibleQuestion(item.Text) + "」"},
			message: fmt.Sprintf("新规则将优先于第 %d 题，已有规则会保留。", item.Index),
			onConfirm: func() error {
				p.importQuestion()
				return nil
			},
		}
	default:
		p.importQuestion()
	}
}

func (p *sshPrompt) importQuestion() {
	d := p.picker
	item, m := d.questions.Items[d.selected], d.matches[d.selected]
	p.picker = nil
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
		switch key {
		case "esc":
			p.picker = nil
		case "ctrl+u":
			p.confirmDialog = &confirmationDialog{
				title: "清除临时登录提示？", action: "清除",
				details: []string{"主机：" + d.questions.Alias},
				message: "已保存的规则和正在编辑的规则不会改变。",
				onConfirm: func() error {
					p.picker = nil
					p.editor.captured = nil
					p.editor.answerEditor.notice = "已清除临时登录提示"
					return nil
				},
			}
		case "ctrl+r":
			return p.captureQuestions()
		case "enter":
			if n != 0 {
				p.selectQuestion()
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
