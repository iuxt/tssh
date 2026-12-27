package tssh

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// One display rune per source rune keeps the input caret aligned. Never
// interpret terminal controls embedded in a question from the config file.
func visibleQuestion(s string) string {
	return strings.Map(func(c rune) rune {
		switch c {
		case ' ':
			return '␠'
		case '\n':
			return '␊'
		case '\r':
			return '␍'
		case '\t':
			return '␉'
		}
		if !unicode.IsPrint(c) {
			return '�'
		}
		return c
	}, s)
}

func (r answerRule) matchLabel(index int) string {
	if !r.byText {
		return fmt.Sprintf("第 %d 题", index+1)
	}
	if r.Question == "" {
		return "待填提示"
	}
	return "「" + visibleQuestion(r.Question) + "」"
}

func (a *answerRulesEditor) fieldRow(field, width int) string {
	if len(a.rules) == 0 {
		return "已禁用自动应答"
	}
	r := a.rules[a.selected]
	method := answerMethods[r.method]
	var label, value, placeholder string
	switch field {
	case answerMatch:
		label, value = "匹配方式", r.matchLabel(a.selected)
		if width >= 30 {
			value = "按题号 · " + value
		}
		if r.byText {
			value = "提示原文"
		}
	case answerQuestion:
		label, value, placeholder = "提示原文", visibleQuestion(r.Question), "如 code:␠"
	case answerMethod:
		label, value = "应答方式", method.name
	case answerValue:
		label, placeholder = method.label, "必填"
		value = strings.Repeat("•", len([]rune(*r.values()[r.method])))
	}
	focused := a.focus == field
	prefix := "  " + fitPromptText(label, 10) + "  "
	if focused {
		prefix = "› " + prefix[2:]
	}
	if width <= ansi.StringWidth(prefix) {
		prefix = ""
	}
	w := width - ansi.StringWidth(prefix)
	if field == answerValue || field == answerQuestion {
		value = renderEditorText(value, placeholder, a.caret, focused, w)
	} else {
		value = fitPromptText(value, w)
	}
	if focused {
		return promptColor(promptActive, prefix+value)
	}
	return prefix + value
}

func (a *answerRulesEditor) hint() string {
	switch {
	case a.deleting:
		msg := fmt.Sprintf("删除第 %d 条？", a.selected+1)
		if len(a.rules) == 1 {
			return msg + "将禁用本机自动应答。"
		}
		if slices.ContainsFunc(a.rules[a.selected+1:], func(r answerRule) bool { return !r.byText }) {
			return msg + "后续按题号匹配的规则将提前一题。"
		}
		return msg
	case a.err != "":
		return a.err
	case a.notice != "":
		return a.notice
	case len(a.rules) == 0:
		return "将写入 answers: []。恢复继承请回到认证页按 Ctrl+U。"
	}
	r := a.rules[a.selected]
	switch a.focus {
	case answerMatch:
		if a.inherited {
			return "正在查看继承规则，修改后整组复制到本机。空格切换匹配方式。"
		}
		return "空格切换。提示原文优先匹配，所有规则都占用题号。"
	case answerQuestion:
		return "精确匹配，␠ 表示空格。请保留末尾空格。"
	case answerValue:
		return "明文保存，Ctrl+U 清空再输入。" + answerMethods[r.method].hint
	}
	return answerMethods[r.method].hint
}

func (a *answerRulesEditor) counter() string {
	if len(a.rules) == 0 {
		return "0 条"
	}
	return fmt.Sprintf("%d / %d", a.selected+1, len(a.rules))
}

func (a *answerRulesEditor) formRows(width, height, side int) []string {
	left, pad := "", "  "
	if side > 0 {
		width -= side + promptPanelGap
		left = promptColor(promptMuted, "   应答规则")
	}
	if width < 36 {
		pad = ""
	}
	width -= 2 * len(pad)
	title := promptLineWithStatus(promptColor(promptAccent, "登录应答"), a.counter(), width)
	lines := []string{editorRow(left, pad+title, side)}
	rows := make([]string, height)
	if len(a.rules) == 0 {
		rows[0] = "已禁用自动应答"
	} else {
		r := a.rules[a.selected]
		fields := r.fields()
		start := max(0, slices.Index(fields, a.focus)-height+1)
		top, step := 0, 1
		if height >= len(fields)+4 {
			top = 1
		}
		if height >= 2*len(fields)+4 {
			step = 2
		}
		for i, field := range fields[start:] {
			if y := top + i*step; y < height {
				rows[y] = a.fieldRow(field, width)
			}
		}
		if height >= len(fields)+3 {
			rows[height-3] = editorSection("匹配预览", width)
			suffix := " → " + answerMethods[r.method].name
			rows[height-2] = truncatePromptMiddle(r.matchLabel(a.selected), width-ansi.StringWidth(suffix)) + suffix
			rows[height-1] = promptColor(promptMuted, "试登录时手动回答，认证后自动返回。应答内容以明文保存。")
		}
	}
	start := max(0, min(a.selected-height/2, len(a.rules)-height))
	for i, line := range rows {
		left = ""
		if j := start + i; side > 0 && j < len(a.rules) {
			label := fmt.Sprintf("%02d  %s", j+1, truncatePromptMiddle(a.rules[j].matchLabel(j), side-7))
			left = "   " + label
			if j == a.selected {
				left = promptColor(promptAccent, " › "+label)
			}
		}
		lines = append(lines, editorRow(left, pad+fitPromptText(line, width), side))
	}
	return lines
}

func (a *answerRulesEditor) actions(width int) string {
	if a.deleting {
		return fitPromptActions(width, promptShortcut("Esc", "取消"), promptShortcut("Y", "确认删除"))
	}
	keys := []string{promptShortcut("Ctrl+S", "应用"), promptShortcut("Esc", "取消")}
	if len(a.rules) != 0 {
		if a.focus == answerMatch || a.focus == answerMethod && a.rules[a.selected].method != answerMultiple {
			keys = append(keys, promptShortcut("空格", "切换"))
		}
		keys = append(keys, promptShortcut("Tab", "下一项"))
	}
	return fitPromptActions(width, keys...)
}

func (e *hostConfigEditor) captureAction() string {
	if e.captured != nil {
		return promptShortcut("F7", "选提示")
	}
	return promptShortcut("F7", "试登录")
}

func (a *answerRulesEditor) footer(width int, capture string) []string {
	lines := make([]string, editorFooterRows-1)
	color := promptMuted
	if a.err != "" || a.deleting {
		color = "1;31"
	}
	for i, s := range strings.Split(ansi.Hardwrap(a.hint(), width, true), "\n") {
		if i >= 2 {
			break
		}
		lines[i] = promptColor(color, s)
	}
	if !a.deleting {
		keys := []string{capture, promptShortcut("Ctrl+N", "新增")}
		if len(a.rules) > 0 {
			keys = append(keys, promptShortcut("Ctrl+D", "删除"))
		}
		if len(a.rules) > 1 {
			keys = append(keys, promptShortcut("PgUp/PgDn", "切换"))
		}
		lines[2] = fitPromptActions(width, keys...)
	}
	lines[3] = a.actions(width)
	return lines
}

func (a *answerRulesEditor) compactRows(width, height int, capture string) []string {
	if a.deleting {
		return []string{a.hint(), a.actions(width)}
	}
	lines := []string{a.fieldRow(a.focus, width)}
	if height >= 4 {
		lines = slices.Insert(lines, 0, promptLineWithStatus("登录应答", a.counter(), width))
	}
	return append(lines, a.hint(), fitPromptActions(width, capture, a.actions(width-ansi.StringWidth(capture)-2)))
}
