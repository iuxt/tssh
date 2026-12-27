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
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExpectStopsWhenOutputCloses(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out := make(chan []byte)
	errOut := make(chan []byte)
	close(out)
	close(errOut)
	expect := &sshExpect{ctx: ctx, out: out, err: errOut}
	_, err := expect.waitForPattern("ready", &caseSendList{})
	require.Error(t, err)
	assert.ErrorIs(t, err, io.EOF)
}

type expectBufferCloser struct{ bytes.Buffer }

func (w *expectBufferCloser) Close() error { return nil }

func TestExpectForwardsUnconsumedOutputOnReadError(t *testing.T) {
	for _, readError := range []error{io.EOF, errors.New("connection lost")} {
		t.Run(readError.Error(), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			expect := &sshExpect{ctx: ctx}
			ch := make(chan []byte, 10)
			writer := &expectBufferCloser{}
			reader := io.MultiReader(strings.NewReader("final output"), expectErrorReader{readError})
			expect.wrapOutput(reader, writer, ch)
			assert.Equal(t, "final output", writer.String())
		})
	}
}

type expectErrorReader struct{ err error }

func (r expectErrorReader) Read([]byte) (int, error) { return 0, r.err }

func TestExpectMatchesAcrossUTF8Chunks(t *testing.T) {
	for _, tc := range []struct {
		pattern, output string
		matches         bool
	}{
		{"操作完成", "开始操作完成", true},
		{"操作?成", "操作完毕成", false},
		{"操作?成", "操作🙂成", true},
		{`*\x1b[32m*\r\n$ `, "\x1b[32m中文\r\n$ ", true},
		{`\u4e2d\u6587`, "中文", true},
		{"A?*B**C", "A\nBC", true},
		{"ab*bc", "abc", false},
		{"ab*bc", "ababc", true},
		{"a.b[0]", "a-b0", false},
		{"a.b[0]", "a.b[0]", true},
		{"*", "a", true},
		{"", "a", false},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			for _, size := range []int{1, 2, 3, 4, 32} {
				out := make(chan []byte, len(tc.output))
				for data := []byte(tc.output); len(data) > 0; {
					n := min(len(data), size)
					out <- data[:n]
					data = data[n:]
				}
				close(out)
				e := &sshExpect{ctx: t.Context(), out: out}
				_, err := e.waitForPattern(tc.pattern, &caseSendList{})
				if tc.matches {
					require.NoError(t, err, "size=%d", size)
				} else {
					require.ErrorIs(t, err, io.EOF, "size=%d", size)
				}
			}
		})
	}
}

func TestExpectCaseAndQuestion(t *testing.T) {
	out := make(chan []byte, 4)
	out <- []byte("提")
	out <- []byte("示")
	out <- []byte("提示")
	out <- []byte("\r\nready")
	close(out)
	e := &sshExpect{ctx: t.Context(), out: out, captureQuestion: true}
	var sent bytes.Buffer
	cases := &caseSendList{expect: e, writer: &sent}
	require.NoError(t, cases.addCaseSendText("提?　ok\\r"))
	got, err := e.waitForPattern("*ready", cases)
	require.NoError(t, err)
	require.Equal(t, "ok\rok\r", sent.String())
	require.Equal(t, `\u63d0\u793a\u63d0\u793a\r\nready`, got)
}

func TestExpectLongGapKeepsBoundedSuffix(t *testing.T) {
	m, err := newExpectMatcher("start*操作?成")
	require.NoError(t, err)
	require.False(t, m.match([]byte("start")))
	chunk := bytes.Repeat([]byte("x"), 32*1024)
	for range 128 {
		require.False(t, m.match(chunk))
		require.LessOrEqual(t, len(m.tail), 3)
	}
	require.False(t, m.match([]byte("操作完")))
	require.True(t, m.match([]byte("成")))
	require.False(t, m.match([]byte("操作完成")), "next occurrence needs a new start")
}

func TestExpectMatchesFinalOutput(t *testing.T) {
	args := &sshArgs{
		library: &loginResources{config: &tsshConfig{}},
		Option: sshOption{options: map[string][]string{
			"expectcount": {"1"}, "expectpattern1": {"操作?成"},
			"expectsendtext1": {"done"}, "expecttimeout": {"2"},
		}},
	}
	var sent expectBufferCloser
	c := &sshConnection{
		param: &sshParam{args: args}, serverIn: &sent,
		serverOut: strings.NewReader("操作完成"), serverErr: strings.NewReader(""),
	}
	execExpectInteractions(c)
	_, err := io.Copy(io.Discard, c.serverOut)
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, c.serverErr)
	require.NoError(t, err)
	require.Equal(t, "done", sent.String())
}
