package tssh

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Validate a copy so errors in a different field do not move the user away
// from the answers page. Unfinished answer rules stay in the editor.
func (e hostConfigEditor) loginDraft() (*tsshConfig, error) {
	content, err := e.content()
	if err != nil {
		return nil, err
	}
	index, err := parseConfig(content)
	if err != nil {
		return nil, err
	}
	return &tsshConfig{configPath: e.document.configPath, config: index, original: content}, nil
}

func (e *hostConfigEditor) matchesCapture(q *loginQuestions) bool {
	if q.Alias != strings.TrimSpace(e.values[0]) {
		return false
	}
	draft, err := e.loginDraft()
	return err == nil && q.matches(draft)
}

func (p *sshPrompt) captureQuestions() (tea.Model, tea.Cmd) {
	e := p.editor
	a := e.answerEditor
	if p.startCapture == nil {
		a.err = "试登录需要前台运行，请去掉 -f 后重试。"
		return p, nil
	}
	draft, err := e.loginDraft()
	if err != nil {
		a.err = "请先检查主机表单：" + connectionText(err.Error())
		return p, nil
	}
	p.picker, p.questions, e.captured = nil, nil, nil
	// A new or renamed host need not be present in the filtered list.
	p.selected = &sshHost{Alias: strings.TrimSpace(e.values[0])}
	return p.beginConnection(p.startCapture(p.selected.Alias, draft.original))
}

func (p *sshPrompt) finishCapture(code int, q *loginQuestions) {
	e := p.editor
	a := e.answerEditor
	switch {
	case code != 0:
		a.err = fmt.Sprintf("试登录未完成（退出码 %d）。", code)
	case q == nil || len(q.Items) == 0 && q.Skipped == 0:
		a.notice = "登录成功，服务器未发来键盘交互提示。普通密码或公钥认证不会产生提示。"
	case !e.matchesCapture(q):
		a.err = "试登录目标与主机表单不一致，已丢弃提示。"
	default:
		e.captured = q
		p.pickCapturedQuestions()
	}
}

func (p *sshPrompt) pickCapturedQuestions() {
	a := p.editor.answerEditor
	d := newQuestionPicker(p.editor.captured, a.rules, true)
	for i, m := range d.matches {
		if m.rule == 0 {
			d.selected = i
			break
		}
	}
	p.picker = d
}
