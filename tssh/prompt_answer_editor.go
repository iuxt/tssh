package tssh

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"gopkg.in/yaml.v3"

	"trzsz-ssh/internal/configfile"
)

// Keep the original YAML node associated with its rule after deletions.
type hostAnswer struct {
	yamlAnswer
	original int // 1-based, zero for new or copied rules
	source   *questionSource
}

func hostAnswers(src []yamlAnswer) []hostAnswer {
	if src == nil {
		return nil
	}
	out := make([]hostAnswer, len(src))
	for i, r := range src {
		out[i] = hostAnswer{yamlAnswer: r, original: i + 1}
	}
	return out
}

func (e *hostConfigEditor) answersChanged() bool {
	return (e.answers == nil) != (e.initialAnswers == nil) || !slices.Equal(e.answers, e.initialAnswers)
}

func (e *hostConfigEditor) effectiveAnswers() ([]hostAnswer, string) {
	profile, _ := e.value("Profile")
	return effectiveHostAnswers(e.answers, e.profileAnswers, profile)
}

func effectiveHostAnswers(local []hostAnswer, profiles map[string][]yamlAnswer, profile string) ([]hostAnswer, string) {
	if local != nil {
		return local, "本机"
	}
	if name := strings.TrimSpace(profile); name != "" {
		if rules, ok := profiles[name]; ok {
			return hostAnswers(rules), "模板"
		}
	}
	return hostAnswers(profiles[""]), "全局"
}

func (e *hostConfigEditor) answerSummary() string {
	rules, source := e.effectiveAnswers()
	if rules == nil {
		return "添加规则"
	}
	if len(rules) == 0 {
		return source + " · 已禁用"
	}
	return fmt.Sprintf("%s · %d 条", source, len(rules))
}

func (e *hostConfigEditor) writeAnswers(host *yaml.Node) error {
	if e.answers == nil {
		return configfile.Set(host, "answers", nil)
	}
	seq := configfile.Child(host, "answers")
	if seq == nil {
		if err := configfile.Set(host, "answers", []yamlAnswer{}); err != nil {
			return err
		}
		seq = configfile.Child(host, "answers")
	}
	if len(seq.Content) == 0 {
		seq.Style = 0
	}
	old := seq.Content
	seq.Content = nil
	for _, r := range e.answers {
		node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		var prev yamlAnswer
		if r.original > 0 {
			node = old[r.original-1]
			prev = e.initialAnswers[r.original-1].yamlAnswer
		}
		for _, f := range []struct{ key, before, after string }{
			{"question", prev.Question, r.Question}, {"answer", prev.Answer, r.Answer},
			{"command", prev.Command, r.Command}, {"totp", prev.TOTP, r.TOTP}, {"otp", prev.OTP, r.OTP},
		} {
			if f.before == f.after {
				continue
			}
			var value any
			if f.after != "" {
				value = f.after
			}
			if err := configfile.Set(node, f.key, value); err != nil {
				return err
			}
			if f.key == "question" && strings.ContainsAny(f.after, "\r\n\t") {
				// Keep control whitespace literal across flow mappings and CRLF files.
				question := configfile.Child(node, "question")
				question.Value, question.Style = f.after, yaml.DoubleQuotedStyle
			}
		}
		seq.Content = append(seq.Content, node)
	}
	return nil
}

const (
	answerFixed = iota
	answerCommand
	answerTOTP
	answerOTP
	answerManual
	answerMultiple
)

var answerMethods = [...]struct{ name, label, hint string }{
	answerFixed:    {"固定回答", "回答内容", "answer  原样发送，包括首尾空格。"},
	answerCommand:  {"命令输出", "取值命令", "command  登录时取命令输出，支持 %n、%h、%r、%p。"},
	answerTOTP:     {"TOTP 动态码", "TOTP 密钥", "totp  填写 Base32 密钥，无需填写当前验证码。"},
	answerOTP:      {"OTP 命令", "OTP 命令", "otp  登录时运行命令，独立参数 %q 代表提示原文。"},
	answerManual:   {"手动输入", "", "仅占用题号。提示原文匹配优先。"},
	answerMultiple: {"多种方式", "", "保留已有组合。请在 YAML 中编辑此规则。"},
}

const (
	answerMatch = iota
	answerQuestion
	answerMethod
	answerValue
)

type answerRule struct {
	hostAnswer
	byText bool
	method int
}

func (r *answerRule) values() [4]*string {
	return [4]*string{&r.Answer, &r.Command, &r.TOTP, &r.OTP}
}

func newAnswerRule(h hostAnswer) answerRule {
	r := answerRule{hostAnswer: h, byText: h.Question != "", method: answerManual}
	for i, v := range r.values() {
		if *v != "" {
			if r.method != answerManual {
				r.method = answerMultiple
				break
			}
			r.method = i
		}
	}
	// A question with no value, like a multi-method rule, can originate in handwritten YAML.
	if r.byText && r.method == answerManual {
		r.method = answerFixed
	}
	return r
}

func newAnswerRules(src []hostAnswer) []answerRule {
	rules := make([]answerRule, len(src))
	for i, h := range src {
		rules[i] = newAnswerRule(h)
	}
	return rules
}

func (r answerRule) result() hostAnswer {
	if !r.byText {
		r.Question = ""
	}
	if r.source != nil && r.Question != r.source.text {
		r.source = nil
	}
	if r.method != answerMultiple {
		for i, v := range r.values() {
			if i != r.method {
				*v = ""
			}
		}
	}
	return r.hostAnswer
}

func (r answerRule) fields() []int {
	fields := []int{answerMatch}
	if r.byText {
		fields = append(fields, answerQuestion)
	}
	fields = append(fields, answerMethod)
	if r.method < answerManual {
		fields = append(fields, answerValue)
	}
	return fields
}

type answerRulesEditor struct {
	rules                  []answerRule
	selected, focus, caret int
	inherited              bool
	err                    string
	notice                 string
}

func (e *hostConfigEditor) openAnswerEditor(add bool) {
	if e.captured != nil && !e.matchesCapture(e.captured) {
		e.captured = nil
	}
	src, _ := e.effectiveAnswers()
	a := &answerRulesEditor{rules: newAnswerRules(src), inherited: e.answers == nil && src != nil}
	if a.inherited {
		for i := range a.rules {
			a.rules[i].original = 0
		}
	}
	if len(src) == 0 || add {
		a.add()
	}
	e.answerEditor = a
}

func (a *answerRulesEditor) add() {
	a.rules = append(a.rules, answerRule{})
	a.selectField(len(a.rules)-1, answerMatch)
}

func (a *answerRulesEditor) input() *string {
	if len(a.rules) == 0 {
		return nil
	}
	r := &a.rules[a.selected]
	switch a.focus {
	case answerQuestion:
		return &r.Question
	case answerValue:
		return r.values()[r.method]
	}
	return nil
}

func (a *answerRulesEditor) selectField(index, field int) {
	a.selected, a.focus, a.caret = max(0, min(index, len(a.rules)-1)), field, 0
	if s := a.input(); s != nil {
		a.caret = len([]rune(*s))
	}
}

func (a *answerRulesEditor) insert(text string) {
	s := a.input()
	if s == nil {
		return
	}
	if strings.IndexFunc(text, unicode.IsControl) >= 0 {
		a.err = "输入含换行或控制字符，未插入。"
		return
	}
	insertEditorText(s, &a.caret, text, false)
}

func (e *hostConfigEditor) applyAnswers() {
	a := e.answerEditor
	out := make([]hostAnswer, len(a.rules))
	seen := map[string]int{}
	for i, r := range a.rules {
		h := r.result()
		switch {
		case r.byText && h.Question == "":
			a.selectField(i, answerQuestion)
			a.err = "请填写提示原文。"
			return
		case r.byText && seen[h.Question] != 0:
			a.selectField(i, answerQuestion)
			a.err = fmt.Sprintf("与第 %d 条的提示原文重复。", seen[h.Question])
			return
		case r.method < answerManual:
			v := *r.values()[r.method]
			if v == "" || (r.method != answerFixed && strings.TrimSpace(v) == "") {
				a.selectField(i, answerValue)
				a.err = "请填写" + answerMethods[r.method].label + "。"
				return
			}
		}
		seen[h.Question] = i + 1
		out[i] = h
	}
	// Browsing inherited rules must not pin a snapshot to this host.
	if a.inherited {
		src, _ := e.effectiveAnswers()
		if slices.EqualFunc(src, out, func(x, y hostAnswer) bool { return x.yamlAnswer == y.yamlAnswer }) {
			e.answerEditor = nil
			return
		}
	}
	e.answers, e.answerEditor = out, nil
}

func (a *answerRulesEditor) edit(key, text string) {
	if len(a.rules) == 0 {
		return
	}
	r := &a.rules[a.selected]
	switch key {
	case "pgup":
		a.selectField(a.selected-1, answerMatch)
	case "pgdown":
		a.selectField(a.selected+1, answerMatch)
	case "tab", "enter", "down", "shift+tab", "up":
		fields := r.fields()
		delta := 1
		if key == "up" || key == "shift+tab" {
			delta = -1
		}
		a.selectField(a.selected, fields[(slices.Index(fields, a.focus)+delta+len(fields))%len(fields)])
	case "left", "right", "home", "end", "backspace", "delete", "ctrl+u":
		if s := a.input(); s != nil {
			editEditorText(s, &a.caret, key)
		}
	default:
		switch {
		case text == " " && a.focus == answerMatch:
			r.byText = !r.byText
			if r.byText && r.method == answerManual {
				r.method = answerFixed
			}
		case text == " " && a.focus == answerMethod && r.method != answerMultiple:
			count := answerManual + 1
			if r.byText {
				count--
			}
			r.method = (r.method + 1) % count
		case text != "":
			a.insert(text)
		}
	}
}

func (p *sshPrompt) updateAnswerEditor(msg tea.Msg) (tea.Model, tea.Cmd) {
	e, a := p.editor, p.editor.answerEditor
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = max(1, msg.Width), max(1, msg.Height)
	case tea.MouseWheelMsg:
		if msg.Mod != 0 || !p.mouseInView(msg.X, msg.Y) || promptMouseMode() == tea.MouseModeNone {
			break
		}
		a.err, a.notice = "", ""
		switch msg.Button {
		case tea.MouseWheelUp:
			a.edit("pgup", "")
		case tea.MouseWheelDown:
			a.edit("pgdown", "")
		}
	case tea.PasteMsg:
		a.err, a.notice = "", ""
		a.insert(msg.Content)
	case tea.KeyPressMsg:
		a.err, a.notice = "", ""
		key := msg.String()
		if key == "ctrl+c" || key == "ctrl+q" {
			p.quit = true
			return p, tea.Quit
		}
		switch key {
		case "ctrl+d":
			if len(a.rules) > 0 {
				p.confirmDialog = a.deleteDialog()
			}
		case "esc":
			e.answerEditor = nil
		case "ctrl+s":
			e.applyAnswers()
		case "ctrl+n":
			a.add()
		case "f7":
			if e.captured == nil {
				return p.captureQuestions()
			}
			p.pickCapturedQuestions()
		default:
			a.edit(key, msg.Text)
		}
	}
	return p, nil
}

func (a *answerRulesEditor) deleteDialog() *confirmationDialog {
	var message string
	if len(a.rules) == 1 {
		message = "删除最后一条规则将禁用本机自动应答。"
	} else if slices.ContainsFunc(a.rules[a.selected+1:], func(r answerRule) bool { return !r.byText }) {
		message = "后续按题号匹配的规则将提前一题。"
	}
	return &confirmationDialog{
		title: "删除登录应答规则？", action: "删除",
		details: []string{fmt.Sprintf("第 %d 条 · %s", a.selected+1, a.rules[a.selected].matchLabel(a.selected))},
		message: message,
		onConfirm: func() error {
			a.rules = slices.Delete(a.rules, a.selected, a.selected+1)
			a.selectField(a.selected, answerMatch)
			return nil
		},
	}
}
