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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"golang.org/x/crypto/ssh"
)

func promptEntryMap(entries []promptConfigEntry) map[string]promptConfigEntry {
	result := make(map[string]promptConfigEntry)
	for _, entry := range entries {
		result[strings.ToLower(entry.key)] = entry
	}
	return result
}

func TestPromptConfigDefaults(t *testing.T) {
	entries := promptEntryMap(getPromptConfigEntries(&sshHost{Alias: "example"}, nil))
	for key := range configDefaults {
		assert.Contains(t, entries, key)
	}
	assert.Equal(t, "example", entries["hostname"].value)
	assert.Equal(t, "22", entries["port"].value)
	assert.Equal(t, "默认", entries["port"].source)
	assert.NotEmpty(t, entries["user"].value)
	assert.Equal(t, "10", entries["connecttimeout"].value)
	assert.Equal(t, "yes", entries["enablezmodem"].value)
	assert.Equal(t, "no", entries["enableosc52"].value)
	assert.Equal(t, "no", entries["enablesessionlog"].value)
	assert.Equal(t, "no", entries["enableterminalkeepalive"].value)
	assert.Equal(t, "60", entries["terminalkeepaliveinterval"].value)
	assert.Equal(t, `\x20`, entries["terminalkeepalivechars"].value)
	assert.Equal(t, "1", entries["consoleescapetime"].value)
	assert.Equal(t, "30", entries["expecttimeout"].value)
	assert.Equal(t, "未设置", entries["proxycommand"].value)
	assert.Contains(t, entries["identityfile"].value, "~/.ssh/id_ed25519")
	crypto := ssh.Config{}
	crypto.SetDefaults()
	assert.Equal(t, strings.Join(crypto.Ciphers, ","), entries["ciphers"].value)
}

func TestPromptConfigInheritance(t *testing.T) {
	p, _ := editorTestPrompt(t, "version: 1\ndefaults: {user: deploy, port: 22, session: {log: true}}\nprofiles: {prod: {port: 2200, identity_files: [first, second]}}\nhosts: [{name: target, profile: prod, session: {log: false}, set_env: [A=1, B=2], password: hidden}]")
	entries := promptEntryMap(getPromptConfigEntries(p.currentHost(), p.config))
	assert.Equal(t, "2200", entries["port"].value)
	assert.Equal(t, "模板 prod", entries["port"].source)
	assert.Equal(t, "deploy", entries["user"].value)
	assert.Equal(t, "first\nsecond", entries["identityfile"].value)
	assert.Equal(t, "A=1\nB=2", entries["setenv"].value)
	assert.Equal(t, "no", entries["enablesessionlog"].value)
	assert.Equal(t, "••••••（已设置）", entries["password"].value)
}

func TestPromptSecretFields(t *testing.T) {
	for _, key := range []string{"Password", "encPassword", "Passphrase", "QuestionAnswer1", "TotpSecret1", "ExpectSendText1", "CtrlExpectSendTotp1", "6e616d653a20", "totp636f64653a20"} {
		assert.True(t, promptSecretKey(key), key)
	}
	for _, key := range []string{"PasswordAuthentication", "NumberOfPasswordPrompts", "ExpectPassSleep", "IdentityFile", "User"} {
		assert.False(t, promptSecretKey(key), key)
	}
}
