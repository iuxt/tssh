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
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const (
	promptAccent   = "1;38;2;166;209;137"
	promptMuted    = "38;2;170;178;206"
	promptActive   = "1;38;2;48;52;70;48;2;166;209;137"
	promptSurface  = "38;2;212;219;245;48;2;41;44;60"
	promptBar      = "38;2;170;178;206;48;2;35;38;52"
	promptRule     = "38;2;143;155;188"
	promptPanelGap = 3
)

func promptColor(code, value string) string {
	if value == "" {
		return ""
	}
	if isRunningOnOldWindows.Load() {
		switch code {
		case promptActive:
			code = "1;30;42"
		case promptAccent:
			code = "1;32"
		case promptMuted:
			code = "2"
		case promptRule:
			code = "37"
		}
	}
	return "\033[" + code + "m" + value + "\033[0m"
}

// Reapply the row's base colors after inline styles without changing the
// terminal's palette or its background outside the alternate screen.
func promptSurfaceLine(text string, width int, bar bool) string {
	code := promptSurface
	if bar {
		code = promptBar
	}
	line := fitPromptText(text, width)
	if isRunningOnOldWindows.Load() {
		return line
	}
	return promptColor(code, strings.ReplaceAll(line, "\033[0m", "\033[0;"+code+"m"))
}

func (p *sshPrompt) displayPath(path string) string {
	if p.config != nil && p.config.home != "" {
		if rel, ok := strings.CutPrefix(path, p.config.home+string(filepath.Separator)); ok {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return path
}

func promptShortcut(key, label string) string {
	return promptColor(promptAccent, key) + promptColor(promptMuted, " "+label)
}

func fitPromptText(value string, width int) string {
	if width <= 0 {
		return ""
	}
	value = ansi.Truncate(value, width, "…")
	return value + strings.Repeat(" ", max(0, width-ansi.StringWidth(value)))
}

func promptLineWithStatus(label, status string, width int) string {
	gap := width - ansi.StringWidth(label) - ansi.StringWidth(status)
	if status == "" || gap < 2 {
		return label
	}
	return label + strings.Repeat(" ", gap) + promptColor(promptMuted, status)
}

func truncatePromptMiddle(value string, width int) string {
	if ansi.StringWidth(value) <= width {
		return value
	}
	if width < 4 {
		return ansi.Truncate(value, max(0, width), "…")
	}
	firstWidth := width / 2
	first := ansi.Truncate(value, firstWidth, "")
	return first + "…" + promptTextTail(value, width-ansi.StringWidth(first)-1)
}

func promptTextTail(value string, width int) string {
	if width <= 0 {
		return ""
	}
	tail := ansi.TruncateLeft(value, ansi.StringWidth(value)-width, "")
	if ansi.StringWidth(tail) > width {
		// A wide grapheme can straddle the cut. Leave room for the search caret.
		cluster, _ := ansi.FirstGraphemeCluster(tail, ansi.GraphemeWidth)
		tail = tail[len(cluster):]
	}
	return tail
}

// The header and shortcut bar sit outside the frame. Split is the content
// width to the left of " │ ", or zero for a single pane.
func promptFrame(body []string, width, split int) []string {
	inner := width - 2
	edge := func(left, joint, right string) string {
		if split == 0 {
			return promptColor(promptRule, left+strings.Repeat("─", inner)+right)
		}
		line := strings.Repeat("─", split+1) + joint + strings.Repeat("─", inner-split-2)
		return promptColor(promptRule, left+line+right)
	}
	side := promptColor(promptRule, "│")
	return promptFrameRows(body, inner, edge("┌", "┬", "┐"), edge("└", "┴", "┘"), side, side)
}

func promptFrameRows(body []string, inner int, top, base, left, right string) []string {
	lines := make([]string, 0, len(body)+2)
	lines = append(lines, top)
	for _, row := range body {
		lines = append(lines, left+fitPromptText(row, inner)+right)
	}
	return append(lines, base)
}

var promptVersion = "v" + kTsshVersion

func promptHeader(label, path string, width int) string {
	status := promptVersion + " "
	// Leave two columns between the label, optional path and version.
	if space := width - ansi.StringWidth(label) - len(status) - 4; space >= 14 && path != "" {
		status = truncatePromptMiddle(path, space) + "  " + status
	}
	return promptLineWithStatus(label, status, width)
}

func promptStatusLine(actions, status string, width int) string {
	if status == "" {
		return actions
	}
	status = ansi.Truncate(status, width, "…")
	return fitPromptText(actions, width-ansi.StringWidth(status)) + status
}

func fitPromptActions(width int, actions ...string) string {
	var line string
	for _, action := range actions {
		if action == "" {
			continue
		}
		space := ""
		if line != "" {
			space = "  "
		}
		if ansi.StringWidth(line)+len(space)+ansi.StringWidth(action) <= width {
			line += space + action
		}
	}
	return line
}

func promptOverlay(background string, panel []string, width, height, panelWidth int) string {
	lines := strings.Split(background, "\n")
	for len(lines) < height {
		lines = append(lines, strings.Repeat(" ", width))
	}
	top, left := (height-len(panel))/2, (width-panelWidth)/2
	for i, row := range panel {
		line := fitPromptText(lines[top+i], width)
		before := fitPromptText(ansi.Cut(line, 0, left), left)
		right := width - left - panelWidth
		after := ansi.Cut(line, width-right, width)
		// A wide glyph straddling the right edge belongs to neither side.
		if ansi.StringWidth(after) > right {
			after = ansi.Cut(line, width-right+1, width)
		}
		lines[top+i] = before + row + strings.Repeat(" ", max(0, right-ansi.StringWidth(after))) + after
	}
	return strings.Join(lines[:height], "\n")
}
