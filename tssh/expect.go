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
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	kDefaultExpectTimeout = 30
	kDefaultExpectSleepMS = 100
)

type sshExpect struct {
	param           *sshParam
	pre             string
	ctx             context.Context
	out             chan []byte
	err             chan []byte
	captureQuestion bool
}

type expectSender struct {
	expect *sshExpect
	passwd bool
	input  string
}

type caseSend struct {
	pattern string
	sender  *expectSender
	matcher *expectMatcher
}

type caseSendList struct {
	expect *sshExpect
	writer io.Writer
	list   []*caseSend
}

func newPassSender(expect *sshExpect, input string) *expectSender {
	if input == "" {
		return nil
	}
	return &expectSender{expect, true, input}
}

func newTextSender(expect *sshExpect, input string) *expectSender {
	if input == "" {
		return nil
	}
	return &expectSender{expect, false, input}
}

func (s *expectSender) expandSendText(text string) string {
	expanded, err := expandTokens(text, s.expect.param, "%hprnLlj")
	if err != nil {
		warning("expand expect send text failed")
		return text
	}
	return expanded
}

func (s *expectSender) decodeText(text string) []string {
	var texts []string
	var buf strings.Builder
	state := byte(0)
	for _, c := range text {
		if state == 0 {
			switch c {
			case '\\':
				state = '\\'
			default:
				buf.WriteRune(c)
			}
			continue
		}
		state = 0
		switch c {
		case '\\':
			buf.WriteRune('\\')
		case 'r':
			buf.WriteRune('\r')
		case 'n':
			buf.WriteRune('\n')
		case 't':
			buf.WriteRune('\t')
		case '|':
			texts = append(texts, s.expandSendText(buf.String()))
			buf.Reset()
		default:
			warning("unsupported escape in expect send text")
			buf.WriteRune('\\')
			buf.WriteRune(c)
		}
	}
	if state != 0 {
		warning("incomplete escape in expect send text")
		buf.WriteRune('\\')
	}
	texts = append(texts, s.expandSendText(buf.String()))
	return texts
}

func (s *expectSender) getExpectPsssSleep() (bool, bool) {
	passSleep := getOptionConfig(s.expect.param.args, fmt.Sprintf("%sExpectPassSleep", s.expect.pre))
	switch strings.ToLower(passSleep) {
	case "each":
		return true, false
	case "enter":
		return false, true
	default:
		return false, false
	}
}

func (s *expectSender) getExpectSleepTime() time.Duration {
	expectSleepMS := getOptionConfig(s.expect.param.args, fmt.Sprintf("%sExpectSleepMS", s.expect.pre))
	if expectSleepMS == "" {
		return kDefaultExpectSleepMS * time.Millisecond
	}
	sleepMS, err := strconv.ParseUint(expectSleepMS, 10, 32)
	if err != nil {
		warning("Invalid %sExpectSleepMS [%s]: %v", s.expect.pre, expectSleepMS, err)
		return kDefaultExpectSleepMS * time.Millisecond
	}
	return time.Duration(sleepMS) * time.Millisecond
}

func (s *expectSender) sendInput(writer io.Writer, id string) bool {
	if s == nil {
		warning("expect %s send nothing", id)
		return true
	}
	var sleepTime time.Duration
	if s.passwd {
		eachSleep, enterSleep := s.getExpectPsssSleep()
		if eachSleep || enterSleep {
			sleepTime = s.getExpectSleepTime()
		}
		debug("expect %s sending input", id)
		for _, input := range []byte(s.input) {
			if err := writeAll(writer, []byte{input}); err != nil {
				warning("expect %s send input failed: %v", id, err)
				return false
			}
			if eachSleep {
				time.Sleep(sleepTime)
			}
		}
		if enterSleep {
			debug("expect %s sleep: %v", id, sleepTime)
			time.Sleep(sleepTime)
		}
		if err := writeAll(writer, []byte("\r")); err != nil {
			warning("expect %s send input failed: %v", id, err)
			return false
		}
		return true
	}
	for i, text := range s.decodeText(s.input) {
		if i > 0 {
			if i == 1 {
				sleepTime = s.getExpectSleepTime()
			}
			debug("expect %s sleep: %v", id, sleepTime)
			time.Sleep(sleepTime)
		}
		if text == "" {
			continue
		}
		debug("expect %s sending input", id)
		if err := writeAll(writer, []byte(text)); err != nil {
			warning("expect %s send input failed: %v", id, err)
			return false
		}
	}
	return true
}

func (c *caseSendList) splitConfig(config string) (string, string, error) {
	index := strings.IndexFunc(config, unicode.IsSpace)
	if index <= 0 {
		return "", "", fmt.Errorf("invalid expect case send")
	}
	pattern := strings.TrimSpace(config[:index])
	send := strings.TrimSpace(config[index:])
	if pattern == "" || send == "" {
		return "", "", fmt.Errorf("invalid expect case send")
	}
	return pattern, send, nil
}

func (c *caseSendList) addCaseSendText(config string) error {
	pattern, text, err := c.splitConfig(config)
	if err != nil {
		return err
	}
	matcher, err := newExpectMatcher(pattern)
	if err != nil {
		return fmt.Errorf("compile expect pattern [%s] failed: %v", pattern, err)
	}
	c.list = append(c.list, &caseSend{pattern, newTextSender(c.expect, text), matcher})
	return nil
}

func (c *caseSendList) handleOutput(output []byte) {
	for _, cs := range c.list {
		if cs.matcher.match(output) {
			debug("expect case match: %s", cs.pattern)
			cs.sender.sendInput(c.writer, "case")
		} else {
			debug("expect case not match: %s", cs.pattern)
		}
	}
}

func (e *sshExpect) captureOutput(reader io.Reader, ch chan<- []byte) ([]byte, error) {
	defer close(ch)
	for e.ctx.Err() == nil {
		buffer := make([]byte, 32*1024)
		n, err := reader.Read(buffer)
		if n > 0 {
			buf := buffer[:n]
			select {
			case <-e.ctx.Done():
				return buf, nil
			case ch <- buf:
				if enableDebugLogging {
					debug("expect captured %d bytes", len(buf))
				}
			}
		}
		if err == io.EOF {
			return nil, err
		}
		if err != nil {
			if e.ctx.Err() == nil {
				warning("expect read output failed: %v", err)
			}
			return nil, err
		}
	}
	return nil, nil
}

func (e *sshExpect) wrapOutput(reader io.Reader, writer io.WriteCloser, ch chan []byte) {
	if writer != nil {
		defer func() { _ = writer.Close() }()
	}
	if reader == nil {
		close(ch)
		return
	}
	buf, err := e.captureOutput(reader, ch)
	if writer == nil {
		return
	}
	for data := range ch {
		if err := writeAll(writer, data); err != nil {
			warning("expect write output failed: %v", err)
			return
		}
	}
	if buf != nil {
		if err := writeAll(writer, buf); err != nil {
			warning("expect write output failed: %v", err)
			return
		}
	}
	if err != nil {
		return
	}
	if _, err := io.Copy(writer, reader); err != nil && err != io.EOF {
		warning("expect copy output failed: %v", err)
	}
}

func drainOrClosed[T any](ch <-chan T) {
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

func (e *sshExpect) waitForPattern(pattern string, caseSends *caseSendList) (string, error) {
	matcher, err := newExpectMatcher(pattern)
	if err != nil {
		warning("compile expect pattern [%s] failed: %v", pattern, err)
		return "", err
	}
	var question strings.Builder
	var stdout, stderr expectStream
	out, errOut := e.out, e.err
	for out != nil || errOut != nil {
		var buf []byte
		var ok bool
		select {
		case <-e.ctx.Done():
			return "", e.ctx.Err()
		case buf, ok = <-out:
			buf = stdout.read(buf, !ok)
			if !ok {
				out = nil
			}
		case buf, ok = <-errOut:
			buf = stderr.read(buf, !ok)
			if !ok {
				errOut = nil
			}
		}
		if len(buf) == 0 {
			continue
		}
		caseSends.handleOutput(buf)
		if e.captureQuestion {
			question.Write(buf)
		}
		if pattern != "" && matcher.match(buf) {
			debug("expect match: %s", pattern)
			// cleanup for next expect
			drainOrClosed(e.out)
			drainOrClosed(e.err)
			// Preserve the escaped %q argument expected by existing helpers.
			text := strconv.QuoteToASCII(question.String())
			return text[1 : len(text)-1], nil
		} else {
			debug("expect not match: %s", pattern)
		}
	}
	return "", io.EOF
}

func (e *sshExpect) getExpectSender(idx int, question string) *expectSender {
	if text := getOptionConfig(e.param.args, fmt.Sprintf("%sExpectSendText%d", e.pre, idx)); text != "" {
		return newTextSender(e, text)
	}

	if secret := getOptionConfig(e.param.args, fmt.Sprintf("%sExpectSendTotp%d", e.pre, idx)); secret != "" {
		return newPassSender(e, getTotpCode(secret))
	}

	if command := getOptionConfig(e.param.args, fmt.Sprintf("%sExpectSendOtp%d", e.pre, idx)); command != "" {
		return newPassSender(e, getOtpCommandOutput(command, question))
	}

	return nil
}

func (e *sshExpect) execInteractions(writer io.Writer, expectCount int) {
	for idx := 1; idx <= expectCount; idx++ {
		pattern := getOptionConfig(e.param.args, fmt.Sprintf("%sExpectPattern%d", e.pre, idx))
		if pattern != "" {
			debug("expect %d pattern: %s", idx, pattern)
		} else {
			warning("expect %d pattern is empty, no output will be matched", idx)
		}
		caseSends := &caseSendList{e, writer, nil}
		for _, cfg := range getAllOptionConfig(e.param.args, fmt.Sprintf("%sExpectCaseSendText%d", e.pre, idx)) {
			if err := caseSends.addCaseSendText(cfg); err != nil {
				warning("Invalid ExpectCaseSendText%d: %v", idx, err)
			}
		}
		// Only commands taking %q require the complete output of the step.
		command := getOptionConfig(e.param.args, fmt.Sprintf("%sExpectSendOtp%d", e.pre, idx))
		e.captureQuestion = strings.Contains(command, "%q")
		question, err := e.waitForPattern(pattern, caseSends)
		if err != nil {
			return
		}
		if e.ctx.Err() != nil {
			return
		}
		sender := e.getExpectSender(idx, question)
		if !sender.sendInput(writer, strconv.Itoa(idx)) {
			return
		}
	}
}

func getExpectCount(args *sshArgs, prefix string) int {
	expectCount := getOptionConfig(args, prefix+"ExpectCount")
	if expectCount == "" {
		return 0
	}
	count, err := strconv.ParseUint(expectCount, 10, 32)
	if err != nil {
		warning("Invalid ExpectCount [%s]: %v", expectCount, err)
		return 0
	}
	return int(count)
}

func getExpectTimeout(args *sshArgs, prefix string) int {
	expectCount := getOptionConfig(args, prefix+"ExpectTimeout")
	if expectCount == "" {
		return kDefaultExpectTimeout
	}
	count, err := strconv.ParseUint(expectCount, 10, 32)
	if err != nil {
		warning("Invalid ExpectTimeout [%s]: %v", expectCount, err)
		return kDefaultExpectTimeout
	}
	return int(count)
}

func execExpectInteractions(sshConn *sshConnection) {
	expectCount := getExpectCount(sshConn.param.args, "")
	if expectCount <= 0 {
		return
	}

	outReader, outWriter := io.Pipe()
	errReader, errWriter := io.Pipe()

	var ctx context.Context
	var cancel context.CancelFunc
	expectTimeout := getExpectTimeout(sshConn.param.args, "")
	if expectTimeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), time.Duration(expectTimeout)*time.Second)
	} else {
		ctx, cancel = context.WithCancel(context.Background())
	}
	defer cancel()

	expect := &sshExpect{
		param: sshConn.param,
		ctx:   ctx,
		// Deliver directly to the matcher. At EOF, wrapOutput must not
		// race it for the last prompt left in a buffered channel.
		out: make(chan []byte),
		err: make(chan []byte),
	}
	go expect.wrapOutput(sshConn.serverOut, outWriter, expect.out)
	go expect.wrapOutput(sshConn.serverErr, errWriter, expect.err)

	expect.execInteractions(sshConn.serverIn, expectCount)

	if ctx.Err() == context.DeadlineExceeded {
		warning("expect timeout after %d seconds", expectTimeout)
		sshConn.session.RedrawScreen()
	}

	sshConn.serverOut = outReader
	sshConn.serverErr = errReader
}
