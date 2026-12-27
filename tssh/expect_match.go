package tssh

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A wildcard search is unanchored. Between two '*'s the width is fixed,
// so the first match always leaves the most input for subsequent parts.
// Keep only the suffix that could still match across a read boundary.
type expectMatcher struct {
	parts []expectPart
	next  int
	tail  []byte
}

type expectPart struct {
	re    *regexp.Regexp
	width int
}

func newExpectMatcher(pattern string) (*expectMatcher, error) {
	m := &expectMatcher{}
	for part := range strings.SplitSeq(pattern, "*") {
		if part == "" {
			continue
		}
		// Existing configs may spell control characters as \r, \n, \x1b
		// or use Unicode escapes. Interpret escapes only in literal text.
		literals := strings.Split(part, "?")
		width := len(literals) - 1
		for i, text := range literals {
			if strings.Contains(text, `\`) {
				if decoded, err := strconv.Unquote(`"` + text + `"`); err == nil {
					text = decoded
				}
			}
			width += utf8.RuneCountInString(text)
			literals[i] = regexp.QuoteMeta(text)
		}
		re, err := regexp.Compile("(?s)" + strings.Join(literals, "."))
		if err != nil {
			return nil, err
		}
		m.parts = append(m.parts, expectPart{re, width})
	}
	return m, nil
}

func (m *expectMatcher) match(data []byte) bool {
	if len(m.tail) > 0 {
		m.tail = append(m.tail, data...)
		data = m.tail
	}
	m.tail = m.tail[:0]
	for m.next < len(m.parts) {
		part := m.parts[m.next]
		pos := part.re.FindIndex(data)
		if pos == nil {
			start := len(data)
			for n := 1; n < part.width && start > 0; n++ {
				_, size := utf8.DecodeLastRune(data[:start])
				start -= size
			}
			m.tail = append(m.tail, data[start:]...)
			return false
		}
		m.next++
		data = data[pos[1]:]
	}
	m.next = 0 // optional case rules may fire more than once
	return true
}

// Keep partial UTF-8 sequences separate for stdout and stderr. A '?' must
// consume a single character even if a read ends in the middle of it.
type expectStream []byte

func (s *expectStream) read(buf []byte, eof bool) []byte {
	if len(*s) > 0 {
		buf = append(*s, buf...)
		*s = nil
	}
	if !eof {
		for i := len(buf) - 1; i >= 0 && len(buf)-i < utf8.UTFMax; i-- {
			if utf8.RuneStart(buf[i]) {
				if !utf8.FullRune(buf[i:]) {
					*s = bytes.Clone(buf[i:])
					buf = buf[:i]
				}
				break
			}
		}
	}
	return buf
}
