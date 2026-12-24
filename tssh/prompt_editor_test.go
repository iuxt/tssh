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
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/trzsz/ssh_config"
)

func editorTestPrompt(t *testing.T, content string) (*sshPrompt, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	previous := userConfig
	t.Cleanup(func() { userConfig = previous })
	userConfig = &tsshConfig{configPath: path}
	p := newSSHPrompt(getAllHosts(), "")
	p.config = userConfig
	return p, path
}

func setEditorField(t *testing.T, e *hostConfigEditor, key, value string) {
	t.Helper()
	for i, field := range hostEditorFields {
		if field.key == key {
			e.focus, e.caret = i, 0
			e.values[i] = ""
			if key == "Password" {
				e.passwordChanged = true
			}
			e.insert(value)
			return
		}
	}
	t.Fatalf("unknown field %s", key)
}

func TestPromptSessionLogSwitch(t *testing.T) {
	p, path := editorTestPrompt(t, "Host server\n HostName server.example\nHost *\n EnableSessionLog yes\n")
	p.openEditor(false)
	require.NotNil(t, p.editor)
	setEditorField(t, p.editor, "EnableSessionLog", "")
	assert.Contains(t, ansi.Strip(p.editorView().Content), "保存终端日志")
	pressPrompt(p, "space") // Turn off the inherited yes.
	assert.Equal(t, "no", p.editor.values[p.editor.focus])
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor, p.notice)
	assert.Equal(t, "no", getExConfig("server", "EnableSessionLog"))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "EnableSessionLog no")
	entries := promptEntryMap(getPromptConfigEntries(p.currentHost(), userConfig))
	assert.Equal(t, "no", entries["enablesessionlog"].value)
	assert.Equal(t, "配置", entries["enablesessionlog"].source)
	p.openEditor(false)
	setEditorField(t, p.editor, "EnableSessionLog", "no")
	pressPrompt(p, "space")
	assert.Equal(t, "yes", p.editor.values[p.editor.focus])
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor, p.notice)
	assert.Equal(t, "yes", getExConfig("server", "EnableSessionLog"))
	p.openEditor(false)
	setEditorField(t, p.editor, "EnableSessionLog", "invalid")
	pressPrompt(p, "ctrl+s")
	require.NotNil(t, p.editor)
	assert.Contains(t, p.editor.err, "yes 或 no")
	setEditorField(t, p.editor, "EnableSessionLog", "")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor, p.notice)
	assert.Equal(t, "yes", getExConfig("server", "EnableSessionLog"), "clearing restores inheritance")
}

func TestPromptBooleanSpaceSwitches(t *testing.T) {
	for _, field := range []struct{ key, fromDefault string }{
		{"IdentitiesOnly", "yes"}, {"PasswordAuthentication", "no"}, {"PubkeyAuthentication", "no"},
		{"ForwardAgent", "yes"}, {"ExitOnForwardFailure", "yes"}, {"Compression", "yes"},
		{"EnableTrzsz", "no"}, {"EnableZmodem", "no"}, {"EnableOSC52", "yes"}, {"EnableSessionLog", "yes"},
		{"EnableDragFile", "yes"}, {"EnableTerminalKeepAlive", "yes"},
	} {
		t.Run(field.key, func(t *testing.T) {
			p, _ := editorTestPrompt(t, "Host server\n HostName server.example\n")
			p.openEditor(false)
			setEditorField(t, p.editor, field.key, "")
			assert.Contains(t, ansi.Strip(p.editorView().Content), "空格切换")
			pressPrompt(p, "space")
			assert.Equal(t, field.fromDefault, p.editor.values[p.editor.focus], "toggle the runtime default")
			pressPrompt(p, "ctrl+s")
			require.Nil(t, p.editor, p.notice)
			assert.Equal(t, field.fromDefault, getConfig("server", field.key))
			p.openEditor(false)
			setEditorField(t, p.editor, field.key, "YES")
			pressPrompt(p, "space")
			assert.Equal(t, "no", p.editor.values[p.editor.focus])
			pressPrompt(p, "space")
			assert.Equal(t, "yes", p.editor.values[p.editor.focus])
			assert.Equal(t, 3, p.editor.caret)
		})
		t.Run(field.key+"/inherited", func(t *testing.T) {
			p, _ := editorTestPrompt(t, "Host server\n HostName server.example\nHost *\n "+strings.ToLower(field.key)+" yes\n")
			p.openEditor(false)
			setEditorField(t, p.editor, field.key, "")
			pressPrompt(p, "space")
			assert.Equal(t, "no", p.editor.values[p.editor.focus], "toggle the inherited value, including lowercase keys")
			pressPrompt(p, "ctrl+s")
			require.Nil(t, p.editor, p.notice)
			assert.Equal(t, "no", getConfig("server", field.key))
			p.openEditor(false)
			setEditorField(t, p.editor, field.key, "no")
			pressPrompt(p, "ctrl+u")
			pressPrompt(p, "ctrl+s")
			require.Nil(t, p.editor, p.notice)
			assert.Equal(t, "yes", getConfig("server", field.key), "clearing restores inheritance")
		})
	}
}

func TestPromptTerminalKeepAliveSettings(t *testing.T) {
	p, path := editorTestPrompt(t, "Host server\n HostName server.example\nHost *\n TerminalKeepAliveInterval 90\n")
	p.openEditor(false)
	setEditorField(t, p.editor, "EnableTerminalKeepAlive", "")
	assert.Contains(t, ansi.Strip(p.editorView().Content), "自动发送保活字符")
	pressPrompt(p, "space")
	assert.Equal(t, "yes", p.editor.values[p.editor.focus])
	setEditorField(t, p.editor, "TerminalKeepAliveInterval", "30")
	setEditorField(t, p.editor, "TerminalKeepAliveChars", `\x20\b`)
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor, p.notice)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), `TerminalKeepAliveChars \x20\b`)
	config, err := getTerminalKeepAliveConfig(&sshArgs{Destination: "server"})
	require.NoError(t, err)
	assert.Equal(t, 30*time.Second, config.interval)
	assert.Equal(t, []byte(" \b"), config.chars)
	p.openEditor(false)
	value, _ := p.editor.value("TerminalKeepAliveChars")
	assert.Equal(t, `\x20\b`, value)
	setEditorField(t, p.editor, "TerminalKeepAliveInterval", "")
	setEditorField(t, p.editor, "TerminalKeepAliveChars", "")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor, p.notice)
	config, err = getTerminalKeepAliveConfig(&sshArgs{Destination: "server"})
	require.NoError(t, err)
	assert.Equal(t, 90*time.Second, config.interval)
	assert.Equal(t, []byte(" "), config.chars)
}

func TestPromptTerminalKeepAliveRejectsInvalidSettings(t *testing.T) {
	for _, test := range []struct{ key, value string }{
		{"EnableTerminalKeepAlive", "invalid"},
		{"TerminalKeepAliveInterval", "0"},
		{"TerminalKeepAliveInterval", "-1"},
		{"TerminalKeepAliveInterval", "abc"},
		{"TerminalKeepAliveInterval", "4294967296"},
		{"TerminalKeepAliveChars", `\z`},
		{"TerminalKeepAliveChars", `\x2`},
	} {
		t.Run(test.key+"/"+test.value, func(t *testing.T) {
			original := "Host server\n HostName server.example\n"
			p, path := editorTestPrompt(t, original)
			p.openEditor(false)
			setEditorField(t, p.editor, test.key, test.value)
			pressPrompt(p, "ctrl+s")
			require.NotNil(t, p.editor)
			assert.NotEmpty(t, p.editor.err)
			assert.Equal(t, test.key, hostEditorFields[p.editor.focus].key)
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, original, string(data))
		})
	}
}

func TestPromptSpaceCyclesMultipleChoices(t *testing.T) {
	for _, field := range []struct {
		key    string
		values []string
	}{
		{"StrictHostKeyChecking", []string{"ASK", "accept-new", "no", "yes", "ask"}},
		{"RequestTTY", []string{"force", "auto", "yes", "no", "force"}},
		{"DragFileUploadCommand", []string{"", "trz", "rz", "trz"}},
	} {
		t.Run(field.key, func(t *testing.T) {
			p, _ := editorTestPrompt(t, "Host server\n HostName server.example\n")
			p.openEditor(false)
			setEditorField(t, p.editor, field.key, field.values[0])
			for _, value := range field.values[1:] {
				pressPrompt(p, "space")
				assert.Equal(t, value, p.editor.values[p.editor.focus])
			}
			pressPrompt(p, "ctrl+s")
			require.Nil(t, p.editor, p.notice)
			assert.Equal(t, field.values[len(field.values)-1], getConfig("server", field.key))
			p.openEditor(false)
			value, _ := p.editor.value(field.key)
			assert.Equal(t, field.values[len(field.values)-1], value)
		})
	}
}

func TestPromptChoiceUsesExtensionAndPreservesTextSpaces(t *testing.T) {
	p, _ := editorTestPrompt(t, "Host server\n EnableZmodem no\n")
	extra, err := ssh_config.Decode(strings.NewReader("Host server\n enablezmodem yes\n"))
	require.NoError(t, err)
	p.config.exConfig = extra
	p.openEditor(false)
	setEditorField(t, p.editor, "EnableZmodem", "")
	pressPrompt(p, "space")
	assert.Equal(t, "no", p.editor.values[p.editor.focus], "extension overrides the main file")
	setEditorField(t, p.editor, "ProxyCommand", "ssh")
	pressPrompt(p, "space")
	assert.Equal(t, "ssh ", p.editor.values[p.editor.focus])
	setEditorField(t, p.editor, "DefaultDownloadPath", "~/my")
	pressPrompt(p, "space")
	assert.Equal(t, "~/my ", p.editor.values[p.editor.focus])
}

func TestPromptCreateHostBeforeInheritedDefaults(t *testing.T) {
	p, path := editorTestPrompt(t, "# original\nUser default-user\nPort 2222\nHost existing\n    HostName old.example\n")
	p.openEditor(true)
	require.NotNil(t, p.editor)
	setEditorField(t, p.editor, "Host", "开发新主机")
	setEditorField(t, p.editor, "HostName", "new.example")
	setEditorField(t, p.editor, "User", "ubuntu")
	setEditorField(t, p.editor, "Port", "22")
	setEditorField(t, p.editor, "IdentityFile", "~/.ssh/key1\n\"~/keys/key two\"")
	setEditorField(t, p.editor, "LocalForward", "8080 localhost:80\n9090 localhost:90")
	setEditorField(t, p.editor, "EnableOSC52", "yes")
	p.saveEditor()
	require.Nil(t, p.editor, p.notice)
	require.NotNil(t, p.currentHost())
	assert.Equal(t, "开发新主机", p.currentHost().Alias)
	assert.Equal(t, "ubuntu", getConfig("开发新主机", "User"))
	assert.Equal(t, "22", getConfig("开发新主机", "Port"))
	assert.Equal(t, "default-user", getConfig("existing", "User"))
	assert.Equal(t, "2222", getConfig("existing", "Port"))
	assert.Equal(t, []string{"~/.ssh/key1", "~/keys/key two"}, getAllConfig("开发新主机", "IdentityFile"))
	assert.Equal(t, []string{"8080 localhost:80", "9090 localhost:90"}, getAllConfig("开发新主机", "LocalForward"))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "Host *\n# original\nUser default-user\n")
	assert.Contains(t, ansi.Strip(p.View().Content), "已保存")
}

func TestPromptCreateMissingConfigAndDuplicateAlias(t *testing.T) {
	p, path := editorTestPrompt(t, "")
	require.NoError(t, os.Remove(path))
	p.config.configPath = filepath.Join(filepath.Dir(path), "new-directory", "config")
	p.openEditor(true)
	require.NotNil(t, p.editor)
	setEditorField(t, p.editor, "Host", "new")
	p.saveEditor()
	require.Nil(t, p.editor)
	assert.Equal(t, "new", p.currentHost().Alias)
	info, err := os.Stat(p.config.configPath)
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(0600), info.Mode().Perm())
	}
	p.openEditor(true)
	setEditorField(t, p.editor, "Host", "new")
	p.saveEditor()
	require.NotNil(t, p.editor)
	assert.Contains(t, p.editor.err, "别名已存在")
}

func TestPromptEditPreservesOtherAliasesCommentsAndMatch(t *testing.T) {
	original := "# top\r\nHost one two # shared\r\n\tHostName=old.example\r\n\tUser root # user note\r\n\tCustomOption custom # custom note\r\n\tIdentityFile ~/.ssh/one\r\n\tIdentityFile ~/.ssh/two\r\n\r\nMatch exec \"false\"\r\n  UnknownKey keep-me\r\nHost *\r\n  ServerAliveInterval 15\r\n"
	p, path := editorTestPrompt(t, original)
	p.openEditor(false)
	require.NotNil(t, p.editor)
	assert.Equal(t, "~/.ssh/one\n~/.ssh/two", p.editor.values[5])
	setEditorField(t, p.editor, "User", "ubuntu")
	setEditorField(t, p.editor, "LocalForward", "8000 localhost:80\n9000 localhost:90")
	p.saveEditor()
	require.Nil(t, p.editor, p.notice)
	assert.Equal(t, "ubuntu", getConfig("one", "User"))
	assert.Equal(t, "root", getConfig("two", "User"))
	assert.Equal(t, []string{"8000 localhost:80", "9000 localhost:90"}, getAllConfig("one", "LocalForward"))
	assert.Empty(t, getAllConfig("two", "LocalForward"))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	text := string(data)
	assert.Contains(t, text, "# user note")
	assert.Contains(t, text, "\tCustomOption custom # custom note\r\n")
	assert.Contains(t, text, "Match exec \"false\"\r\n  UnknownKey keep-me\r\n")
	assert.NotContains(t, strings.ReplaceAll(text, "\r\n", ""), "\n")
}

func TestPromptEditIncludeSource(t *testing.T) {
	p, main := editorTestPrompt(t, "")
	included := filepath.Join(filepath.Dir(main), "included")
	original := "Host included-host\n  HostName inside.example\n  User root\n"
	require.NoError(t, os.WriteFile(included, []byte(original), 0600))
	mainText := "Include \"" + filepath.ToSlash(included) + "\"\nHost outside\n HostName outside.example\n"
	require.NoError(t, os.WriteFile(main, []byte(mainText), 0600))
	userConfig = &tsshConfig{configPath: main}
	p.config = userConfig
	p.hosts = getAllHosts()
	p.filterHosts()
	require.Equal(t, "included-host", p.currentHost().Alias)
	p.openEditor(false)
	require.NotNil(t, p.editor)
	resolved, err := filepath.EvalSymlinks(included)
	require.NoError(t, err)
	assert.Equal(t, resolved, p.editor.document.path)
	setEditorField(t, p.editor, "User", "ubuntu")
	p.saveEditor()
	require.Nil(t, p.editor)
	assert.Equal(t, "ubuntu", getConfig("included-host", "User"))
	data, err := os.ReadFile(main)
	require.NoError(t, err)
	assert.Equal(t, mainText, string(data))
}

func TestPromptEditSharedWildcardBlock(t *testing.T) {
	for _, alias := range []string{"prod", "prod-renamed"} {
		t.Run(alias, func(t *testing.T) {
			p, _ := editorTestPrompt(t, "Host prod prod* !prod-excluded\n"+
				" User root\n LocalForward 8080 localhost:80\n RemoteForward 9000 localhost:90\n"+
				" IdentityFile ~/.ssh/prod\n Password old-password\n")
			p.openEditor(false)
			require.NotNil(t, p.editor)
			setEditorField(t, p.editor, "Host", alias)
			setEditorField(t, p.editor, "User", "ubuntu")
			setEditorField(t, p.editor, "Password", "")
			p.saveEditor()
			require.Nil(t, p.editor)
			assert.Equal(t, "ubuntu", getConfig(alias, "User"))
			assert.Empty(t, getConfig(alias, "Password"))
			for key, value := range map[string]string{
				"LocalForward": "8080 localhost:80", "RemoteForward": "9000 localhost:90",
				"IdentityFile": "~/.ssh/prod",
			} {
				assert.Equal(t, []string{value}, getAllConfig(alias, key), key)
				assert.Equal(t, []string{value}, getAllConfig("prod-other", key), key)
			}
			assert.Equal(t, "root", getConfig("prod-other", "User"))
			assert.Equal(t, "old-password", getConfig("prod-other", "Password"))
			assert.Empty(t, getAllConfig("prod-excluded", "LocalForward"))
			require.Len(t, p.hosts, 1, "negative patterns must not appear as hosts")
			assert.Equal(t, alias, p.currentHost().Alias)
			p.openEditor(false)
			require.NotNil(t, p.editor)
			setEditorField(t, p.editor, "User", "")
			p.saveEditor()
			require.Nil(t, p.editor)
			assert.Empty(t, getConfig(alias, "User"), "cleared fields must not return from the split block")
		})
	}
}

func TestPromptEditDuplicateAliasUsesIncludeOrder(t *testing.T) {
	for _, scenario := range []string{"include-first", "main-first", "nested", "glob", "inactive", "repeated", "excluded-block", "match"} {
		t.Run(scenario, func(t *testing.T) {
			p, main := editorTestPrompt(t, "")
			dir := filepath.Dir(main)
			first, second, nested := filepath.Join(dir, "z.conf"), filepath.Join(dir, "a.conf"), filepath.Join(dir, "nested")
			quote := func(path string) string { return "\"" + filepath.ToSlash(path) + "\"" }
			include := "Include " + quote(first) + " " + quote(second) + "\n"
			files := map[string]string{
				main:   include + "Host prod\n User main-user\n",
				first:  "Host prod\n User first-user\n",
				second: "Host prod\n User second-user\n",
				nested: "Host prod\n User nested-user\n",
			}
			selected, initialUser := first, "first-user"
			switch scenario {
			case "main-first":
				files[main] = "Host prod\n User main-user\nHost *\n" + include
				selected, initialUser = main, "main-user"
			case "nested":
				files[first] = "Include " + quote(nested) + "\n" + files[first]
				selected, initialUser = nested, "nested-user"
			case "glob":
				files[main] = "Include " + quote(filepath.Join(dir, "*.conf")) + "\nHost prod\n User main-user\n"
				selected, initialUser = second, "second-user"
			case "inactive":
				files[main] = "Host other\n" + include + "Host prod\n User main-user\n"
				selected, initialUser = main, "main-user"
			case "repeated":
				files[main] = "Host other\n" + include + "Host *\n" + files[main]
			case "excluded-block":
				files[main] = "Host prod !prod\n User ignored-user\nHost *\n" + files[main]
			case "match":
				files[main] = "Match host prod\n" + files[main]
			}
			for path, content := range files {
				require.NoError(t, os.WriteFile(path, []byte(content), 0600))
			}
			userConfig = &tsshConfig{configPath: main}
			p.config = userConfig
			p.hosts = getAllHosts()
			p.keywords = "prod"
			p.filterHosts()
			require.Equal(t, initialUser, getConfig("prod", "User"))
			p.openEditor(false)
			require.NotNil(t, p.editor)
			resolved, err := filepath.EvalSymlinks(selected)
			require.NoError(t, err)
			assert.Equal(t, resolved, p.editor.document.path)
			value, _ := p.editor.value("User")
			assert.Equal(t, initialUser, value)
			setEditorField(t, p.editor, "User", "ubuntu")
			p.saveEditor()
			require.Nil(t, p.editor)
			assert.Equal(t, "ubuntu", getConfig("prod", "User"))
			for path, content := range files {
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				if path != selected {
					assert.Equal(t, content, string(data), "unselected source %s", path)
				}
			}
		})
	}
}

func TestPromptPasswordPreservedReplacedAndRemoved(t *testing.T) {
	encoded, err := encodeSecret([]byte("old-password"))
	require.NoError(t, err)
	p, path := editorTestPrompt(t, "Host secret-host\n  encPassword "+encoded+"\n  Password old-plain\n  PasswordCommand never-executed\n")
	p.openEditor(false)
	assert.NotContains(t, p.editorView().Content, encoded)
	assert.NotContains(t, p.editorView().Content, "old-plain")
	assert.NotContains(t, p.editorView().Content, "never-executed")
	setEditorField(t, p.editor, "User", "ubuntu")
	p.saveEditor()
	require.Nil(t, p.editor)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), encoded)
	p.openEditor(false)
	password := " pass#with'\"symbols "
	setEditorField(t, p.editor, "Password", password)
	assert.NotContains(t, p.editorView().Content, password)
	p.saveEditor()
	require.Nil(t, p.editor)
	config := userConfig.config
	raw, err := config.Get("secret-host", "encPassword")
	require.NoError(t, err)
	decoded, err := decodeSecret(raw)
	require.NoError(t, err)
	assert.Equal(t, password, decoded)
	plain, err := config.Get("secret-host", "Password")
	require.NoError(t, err)
	assert.Empty(t, plain)
	p.openEditor(false)
	setEditorField(t, p.editor, "Password", "")
	p.saveEditor()
	require.Nil(t, p.editor)
	assert.Empty(t, getConfig("secret-host", "encPassword"))
	assert.Equal(t, "never-executed", getConfig("secret-host", "PasswordCommand"))
}

func TestPromptEditorRejectsInvalidInputAndExternalChanges(t *testing.T) {
	for _, invalid := range []struct{ key, value string }{
		{"Host", "invalid alias"}, {"Host", "wild*"}, {"Port", "65536"}, {"Port", "0"},
		{"ConnectTimeout", "-1"}, {"ServerAliveInterval", "oops"}, {"ForwardAgent", "maybe"},
		{"RequestTTY", "sometimes"}, {"StrictHostKeyChecking", "trust"},
		{"EnableDragFile", "maybe"},
	} {
		t.Run(invalid.key+invalid.value, func(t *testing.T) {
			original := "Host server\n HostName example.com\n"
			p, path := editorTestPrompt(t, original)
			p.openEditor(false)
			setEditorField(t, p.editor, invalid.key, invalid.value)
			p.saveEditor()
			require.NotNil(t, p.editor)
			assert.NotEmpty(t, p.editor.err)
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, original, string(data))
		})
	}
	p, path := editorTestPrompt(t, "Host server\n User root\n")
	p.openEditor(false)
	setEditorField(t, p.editor, "User", "ubuntu")
	concurrent := "Host server\n User external\n"
	require.NoError(t, os.WriteFile(path, []byte(concurrent), 0600))
	p.saveEditor()
	require.NotNil(t, p.editor)
	assert.Contains(t, p.editor.err, "其他程序修改")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, concurrent, string(data))
}

func TestPromptEditorUnicodeKeysPasteCancelAndLayout(t *testing.T) {
	p, path := editorTestPrompt(t, "Host server\n User root\n")
	pressPrompt(p, "n")
	require.NotNil(t, p.editor)
	pressPrompt(p, "中文q/?")
	pressPrompt(p, "left")
	pressPrompt(p, "backspace")
	assert.Equal(t, "中文q?", p.editor.values[0])
	assert.False(t, p.search)
	assert.False(t, p.quit)
	assert.Nil(t, p.selected)
	setEditorField(t, p.editor, "IdentityFile", "first")
	pressPrompt(p, "ctrl+n")
	p.Update(tea.PasteMsg{Content: "second\r\nthird\x1b\x00"})
	assert.Equal(t, "first\nsecond\nthird", p.editor.values[p.editor.focus])
	for _, size := range [][2]int{{120, 30}, {80, 24}, {40, 12}, {8, 4}, {1, 1}} {
		p.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for i := range hostEditorFields {
			p.editor.focus, p.editor.caret = i, len([]rune(p.editor.values[i]))
			view := p.View()
			assert.True(t, view.AltScreen)
			lines := strings.Split(view.Content, "\n")
			assert.LessOrEqual(t, len(lines), size[1])
			for _, line := range lines {
				assert.Equal(t, size[0], ansi.StringWidth(line))
			}
			if size[0] >= 40 {
				assert.Contains(t, ansi.Strip(view.Content), hostEditorFields[i].label)
			}
		}
	}
	pressPrompt(p, "esc")
	assert.Nil(t, p.editor)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "Host server\n User root\n", string(data))
	pressPrompt(p, "e")
	require.NotNil(t, p.editor)
	setEditorField(t, p.editor, "User", "ubuntu")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor)
	assert.Equal(t, "ubuntu", getConfig("server", "User"))
}

func TestPromptEditorAlignedColumnsAndFocus(t *testing.T) {
	p, _ := editorTestPrompt(t, "Host 开发主机\n User root\n")
	for _, create := range []bool{false, true} {
		p.openEditor(create)
		require.NotNil(t, p.editor)
		for _, size := range [][2]int{{40, 12}, {80, 24}, {96, 24}, {120, 30}, {160, 50}} {
			p.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			for focus, field := range hostEditorFields {
				p.editor.focus, p.editor.caret = focus, len([]rune(p.editor.values[focus]))
				lines := strings.Split(ansi.Strip(p.editorView().Content), "\n")
				require.Len(t, lines, size[1])
				for _, line := range lines {
					assert.Equal(t, size[0], ansi.StringWidth(line))
				}
				form := lines[2 : len(lines)-editorFooterRows]
				valueCol := ansi.StringWidth(strings.SplitN(form[0], "当前值", 2)[0])
				require.Contains(t, form[0], "当前值")
				assert.Contains(t, strings.Join(form, "\n"), field.group)
				foundFocus := false
				for _, line := range form[1:] {
					if size[0] >= 72 {
						require.Contains(t, line, " │ ")
					}
					if strings.Contains(line, "› "+field.label) {
						foundFocus = true
						value := ansi.TruncateLeft(line, valueCol, "")
						if field.forward != 0 {
							assert.Contains(t, value, "↵", "forwarding fields open the rule editor")
						} else if p.editor.values[focus] == "" {
							assert.True(t, strings.HasPrefix(value, "▏"), "align value with heading for %s at %v", field.key, size)
						} else {
							assert.True(t, strings.HasPrefix(value, p.editor.values[focus]+"▏"))
						}
					}
				}
				require.True(t, foundFocus, "focused field %s must remain in the viewport at %v", field.key, size)
				assert.NotContains(t, strings.Join(form, "\n"), field.key)
				assert.Contains(t, strings.Join(lines[len(lines)-editorFooterRows:], "\n"), field.key+"  ")
				assert.Contains(t, lines[len(lines)-1], "Ctrl+S 保存")
				assert.Contains(t, lines[len(lines)-1], "Esc 取消")
			}
		}
		p.editor.err = "请输入有效的 SSH 端口"
		assert.Contains(t, ansi.Strip(p.editorView().Content), p.editor.err)
	}
}

func TestPromptEditorDirectiveFollowsFocus(t *testing.T) {
	p, _ := editorTestPrompt(t, "Host web\n HostName 10.0.0.1\n PasswordCommand secret-helper\n")
	pressPrompt(p, "e")
	pressPrompt(p, "tab")
	for _, size := range [][2]int{{120, 24}, {40, 12}, {60, 8}} {
		p.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := ansi.Strip(p.View().Content)
		require.Equal(t, 1, strings.Count(view, "HostName"))
		assert.NotContains(t, view, "SSH 指令")
		assert.Contains(t, view, "HostName  填写 IP 地址或域名")
		assert.Greater(t, strings.Index(view, "HostName"), strings.Index(view, "10.0.0.1"))
	}
	p.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	pressPrompt(p, "2")
	view := ansi.Strip(p.View().Content)
	assert.Contains(t, view, "*› 主机地址")
	assert.Contains(t, view, "原值  10.0.0.1")
	pressPrompt(p, "down")
	view = ansi.Strip(p.View().Content)
	assert.Contains(t, view, "User  例如")
	assert.NotContains(t, view, "HostName")
	pressPrompt(p, "pgdown")
	assert.Contains(t, ansi.Strip(p.View().Content), "IdentityFile  ")
	setEditorField(t, p.editor, "PasswordCommand", "replacement-helper")
	view = ansi.Strip(p.View().Content)
	assert.Contains(t, view, "PasswordCommand  ")
	assert.NotContains(t, view, "secret-helper")
	assert.NotContains(t, view, "replacement-helper")
	assert.NotContains(t, view, "原值")
	pressPrompt(p, "f5")
	assert.Contains(t, ansi.Strip(p.View().Content), "LocalForward  ")
}

func TestPromptEditorCaretVisibleWithLongUnicodeValues(t *testing.T) {
	p, _ := editorTestPrompt(t, "")
	p.openEditor(true)
	for _, key := range []string{"Host", "IdentityFile", "Password", "PasswordCommand"} {
		for _, value := range []string{"", "中文路径/" + strings.Repeat("长目录/", 20) + "🔑e\u0301", "first\n第二条\nlast"} {
			setEditorField(t, p.editor, key, value)
			for _, width := range []int{1, 2, 3, 8, 15, 40} {
				for caret := 0; caret <= len([]rune(p.editor.values[p.editor.focus])); caret++ {
					p.editor.caret = caret
					rendered := ansi.Strip(p.editor.displayValue(p.editor.focus, width))
					assert.Equal(t, width, ansi.StringWidth(rendered))
					assert.Contains(t, rendered, "▏", "caret %d at width %d for %s", caret, width, key)
					assert.NotContains(t, rendered, "\n")
					if hostEditorFields[p.editor.focus].secret {
						assert.NotContains(t, rendered, "中文")
						assert.NotContains(t, rendered, "first")
					}
				}
			}
		}
	}
}

func TestHostConfigSymlinkAndNoOp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires Windows privileges")
	}
	p, path := editorTestPrompt(t, "Host one two\n  User root\n")
	link := filepath.Join(filepath.Dir(path), "config-link")
	require.NoError(t, os.Symlink(path, link))
	p.config.configPath = link
	p.openEditor(false)
	require.NotNil(t, p.editor)
	content, err := p.editor.content()
	require.NoError(t, err)
	assert.Equal(t, "Host one two\n  User root\n", string(content))
	setEditorField(t, p.editor, "User", "ubuntu")
	p.saveEditor()
	require.Nil(t, p.editor)
	target, err := os.Readlink(link)
	require.NoError(t, err)
	assert.Equal(t, path, target)
	assert.Equal(t, "ubuntu", getConfig("one", "User"))
	assert.Equal(t, "root", getConfig("two", "User"))
}

func TestPromptRenameAndClearRevertsToInheritedValue(t *testing.T) {
	p, _ := editorTestPrompt(t, "Host old\n User root\nHost taken\n User another\nHost *\n User inherited\n")
	p.openEditor(false)
	setEditorField(t, p.editor, "Host", "taken")
	p.saveEditor()
	require.NotNil(t, p.editor)
	assert.Contains(t, p.editor.err, "别名已存在")
	setEditorField(t, p.editor, "Host", "renamed")
	setEditorField(t, p.editor, "User", "")
	p.saveEditor()
	require.Nil(t, p.editor)
	assert.Equal(t, "renamed", p.currentHost().Alias)
	assert.Equal(t, "inherited", getConfig("renamed", "User"))
	_, err := ssh_config.Decode(strings.NewReader(p.config.config.String()))
	require.NoError(t, err)
}

func TestPromptLetterShortcutsRespectInputAndHelp(t *testing.T) {
	p, _ := editorTestPrompt(t, "Host server\n User root\n")
	for _, key := range []string{"n", "N"} {
		pressPrompt(p, key)
		require.NotNil(t, p.editor)
		assert.Equal(t, -1, p.editor.block)
		pressPrompt(p, "esc")
	}
	p.keywords = "server"
	p.filterHosts()
	for _, key := range []string{"e", "E"} {
		pressPrompt(p, key)
		require.NotNil(t, p.editor)
		assert.Equal(t, "server", p.editor.alias)
		assert.Equal(t, "server", p.keywords)
		pressPrompt(p, "esc")
	}
	pressPrompt(p, "v")
	assert.True(t, p.detailFocus)
	pressPrompt(p, "V")
	assert.False(t, p.detailFocus)
	pressPrompt(p, "a")
	assert.True(t, p.showAllConfig)
	pressPrompt(p, "A")
	assert.False(t, p.showAllConfig)
	pressPrompt(p, "?")
	for _, key := range []string{"n", "e", "v", "a"} {
		pressPrompt(p, key)
	}
	assert.Nil(t, p.editor)
	assert.False(t, p.detailFocus)
	assert.False(t, p.showAllConfig)
	pressPrompt(p, "esc")
	pressPrompt(p, "/")
	for _, key := range []string{"n", "e", "v", "a", "N", "E", "V", "A"} {
		pressPrompt(p, key)
	}
	assert.Equal(t, "nevaNEVA", p.query)
	assert.Equal(t, "server", p.keywords)
	assert.Nil(t, p.editor)
	assert.False(t, p.detailFocus)
	assert.False(t, p.showAllConfig)
	pressPrompt(p, "ctrl+e")
	assert.Empty(t, p.keywords)
	assert.Empty(t, p.query)
}

func TestPromptForwardEditorCreateRules(t *testing.T) {
	const original = "Host existing\n HostName existing.example\n"
	p, path := editorTestPrompt(t, original)
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	pressPrompt(p, "n")
	pressPrompt(p, "dev")
	pressPrompt(p, "pgdown")
	assert.Equal(t, "认证", hostEditorFields[p.editor.focus].group)
	pressPrompt(p, "pgup")
	assert.Equal(t, "Host", hostEditorFields[p.editor.focus].key)
	pressPrompt(p, "f5")
	assert.Equal(t, "LocalForward", hostEditorFields[p.editor.focus].key)
	pressPrompt(p, "enter")
	require.NotNil(t, p.editor.forward)
	view := ansi.Strip(p.View().Content)
	assert.Contains(t, view, "本机监听")
	assert.Contains(t, view, "由 SSH 服务器访问")

	pressPrompt(p, "65536")
	pressPrompt(p, "ctrl+s")
	require.NotNil(t, p.editor.forward)
	assert.Contains(t, p.editor.forward.err, "监听端口")
	pressPrompt(p, "ctrl+u")
	pressPrompt(p, "8080")
	pressPrompt(p, "tab")
	require.Equal(t, forwardTargetPort, p.editor.forward.focus)
	pressPrompt(p, "ctrl+s")
	assert.Contains(t, p.editor.forward.err, "目标端口")
	assert.Equal(t, forwardTargetPort, p.editor.forward.focus)
	pressPrompt(p, "80")
	view = ansi.Strip(p.View().Content)
	assert.Contains(t, view, "本机 端口 8080")
	assert.Contains(t, view, "→ SSH 服务器 localhost:80")

	pressPrompt(p, "ctrl+n")
	pressPrompt(p, "9090")
	pressPrompt(p, "pgup")
	assert.Equal(t, 0, p.editor.forward.selected)
	pressPrompt(p, "pgdown")
	pressPrompt(p, "ctrl+d")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor.forward)
	assert.Contains(t, ansi.Strip(p.View().Content), "1 条规则")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, original, string(data), "applying a rule only updates the form")

	pressPrompt(p, "down")
	pressPrompt(p, "enter")
	view = ansi.Strip(p.View().Content)
	assert.Contains(t, view, "SSH 服务器监听")
	assert.Contains(t, view, "由本机访问")
	pressPrompt(p, "9000")
	pressPrompt(p, "enter")
	pressPrompt(p, "3000")
	pressPrompt(p, "tab")
	pressPrompt(p, "[::1]")
	pressPrompt(p, "tab")
	pressPrompt(p, "::1")
	pressPrompt(p, "shift+tab")
	assert.Equal(t, forwardBindHost, p.editor.forward.focus)
	pressPrompt(p, "up")
	assert.Equal(t, forwardBindPort, p.editor.forward.focus)
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor.forward)

	pressPrompt(p, "down")
	pressPrompt(p, "enter")
	pressPrompt(p, "1080")
	view = ansi.Strip(p.View().Content)
	assert.Contains(t, view, "应用代理设置")
	assert.Contains(t, view, "SOCKS  端口 1080")
	assert.Contains(t, view, "SSH 服务器访问应用指定的目标")
	assert.NotContains(t, view, "目标端口")
	assert.NotContains(t, view, "目标地址")
	pressPrompt(p, "ctrl+s")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor, p.notice)
	assert.Equal(t, []string{"8080 localhost:80"}, getAllConfig("dev", "LocalForward"))
	assert.Equal(t, []string{"[::1]:9000 [::1]:3000"}, getAllConfig("dev", "RemoteForward"))
	assert.Equal(t, []string{"1080"}, getAllConfig("dev", "DynamicForward"))
}

func TestPromptForwardEditorPreservesExistingRulesAndSupportsRawPaste(t *testing.T) {
	const original = "Host dev\n LocalForward :8080 localhost/80 # existing\n LocalForward /tmp/listen /tmp/target\n LocalForward %p localhost:81\n"
	p, path := editorTestPrompt(t, original)
	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	pressPrompt(p, "enter")
	f := p.editor.forward
	require.NotNil(t, f)
	assert.Equal(t, "*", f.rules[0].values[forwardBindHost], "an explicit wildcard differs from omitting the address")
	assert.True(t, f.rules[1].raw)
	assert.True(t, f.rules[2].raw, "the existing port token is never expanded by the editor")
	pressPrompt(p, "ctrl+s")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, original, string(data))

	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	pressPrompt(p, "enter")
	pressPrompt(p, "ctrl+d")
	pressPrompt(p, "esc")
	pressPrompt(p, "enter")
	require.Len(t, p.editor.forward.rules, 3, "escaping the rule editor discards its changes")
	pressPrompt(p, "ctrl+n")
	pressPrompt(p, "ctrl+r")
	p.Update(tea.PasteMsg{Content: "5000 localhost:50\r\n6000 /tmp/new-target"})
	require.Len(t, p.editor.forward.rules, 5)
	pressPrompt(p, "ctrl+s")
	pressPrompt(p, "ctrl+s")
	require.Nil(t, p.editor)
	assert.Equal(t, []string{":8080 localhost/80", "/tmp/listen /tmp/target", "%p localhost:81",
		"5000 localhost:50", "6000 /tmp/new-target"}, getAllConfig("dev", "LocalForward"))
}

func TestPromptForwardEditorFitsTerminalAndRetainsCaret(t *testing.T) {
	p, _ := editorTestPrompt(t, "Host dev\n LocalForward 8080 localhost:80\n")
	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	pressPrompt(p, "enter")
	f := p.editor.forward
	require.NotNil(t, f)
	for _, size := range [][2]int{{120, 30}, {80, 8}, {40, 12}, {20, 6}, {8, 4}, {1, 1}} {
		p.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for i := 0; i < f.fieldCount(); i++ {
			f.selectRule(0, i)
			view := p.View()
			require.True(t, view.AltScreen)
			lines := strings.Split(view.Content, "\n")
			require.LessOrEqual(t, len(lines), size[1])
			for _, line := range lines {
				assert.Equal(t, size[0], ansi.StringWidth(line))
			}
			assert.Contains(t, ansi.Strip(view.Content), "▏")
		}
	}
}

func TestPromptForwardEditorRouteLayout(t *testing.T) {
	p, _ := editorTestPrompt(t, "Host dev\n RemoteForward 127.0.0.1:2222 localhost:8888\n")
	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	pressPrompt(p, "down")
	pressPrompt(p, "enter")
	pressPrompt(p, "ctrl+n")
	for _, width := range []int{40, 68, 71, 72, 84, 120} {
		p.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		view := ansi.Strip(p.View().Content)
		if width < 72 {
			assert.Contains(t, view, "规则 2 / 2")
			assert.Contains(t, view, "2222    › 新建")
		} else {
			assert.Contains(t, view, "01   2222")
			assert.Contains(t, view, "› 02   新建")
			assert.Contains(t, view, "RemoteForward")
		}
		assert.Contains(t, view, "Ctrl+R")
		assert.Contains(t, view, "转发路径")
		assert.NotContains(t, view, "127.0.0.1:2222", "only preview the selected route")
		pressPrompt(p, "pgup")
		view = ansi.Strip(p.View().Content)
		assert.Contains(t, view, "SSH 服务器 127.0.0.1:2222")
		assert.Contains(t, view, "→ 本机 localhost:8888")
		pressPrompt(p, "pgdown")
	}
	pressPrompt(p, "0")
	pressPrompt(p, "tab")
	pressPrompt(p, "3000")
	view := ansi.Strip(p.View().Content)
	assert.Contains(t, view, "SSH 服务器 端口 自动分配")
	assert.Contains(t, view, "→ 本机 localhost:3000")
	assert.Contains(t, view, "localhost 指本机自身")
	pressPrompt(p, "ctrl+r")
	view = ansi.Strip(p.View().Content)
	assert.Contains(t, view, "0 localhost:3000")
	assert.Contains(t, view, "返回表单")
	assert.NotContains(t, view, "转发路径")
}

func TestPromptForwardEditorMatchesHostFrame(t *testing.T) {
	p, _ := editorTestPrompt(t, "Host dev\n LocalForward 8080 localhost:80\n RemoteForward 2222 localhost:8888\n DynamicForward 127.0.0.1:1080\n")
	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	for _, key := range []string{"LocalForward", "RemoteForward", "DynamicForward"} {
		require.Equal(t, key, hostEditorFields[p.editor.focus].key)
		for _, size := range [][2]int{{24, 9}, {40, 12}, {71, 24}, {72, 24}, {80, 24}, {120, 30}, {160, 50}} {
			w, h := size[0], size[1]
			p.Update(tea.WindowSizeMsg{Width: w, Height: h})
			parent := strings.Split(p.View().Content, "\n")
			require.Len(t, parent, h)
			pressPrompt(p, "enter")
			for _, raw := range []bool{false, true} {
				if raw {
					pressPrompt(p, "ctrl+r")
				}
				view := p.View().Content
				lines := strings.Split(view, "\n")
				require.Len(t, lines, h)
				bottom := h - editorFooterRows
				assert.Equal(t, parent[1], lines[1])
				assert.Equal(t, parent[bottom], lines[bottom])
				assert.Contains(t, view, "▏")
				for i, line := range lines {
					require.Equal(t, w, ansi.StringWidth(line))
					if i < 2 || i >= bottom {
						continue
					}
					body := ansi.Strip(line)
					require.True(t, strings.HasPrefix(body, "│") && strings.HasSuffix(body, "│"))
					want := strings.Split(ansi.Strip(parent[i]), "│")
					got := strings.Split(body, "│")
					require.Len(t, got, len(want))
					assert.Equal(t, ansi.StringWidth(want[1]), ansi.StringWidth(got[1]))
				}
				if !raw && h >= 24 {
					body := ansi.Strip(strings.Join(lines[2:bottom], "\n"))
					assert.Contains(t, body, "› 监听端口")
					assert.Contains(t, body, "转发路径")
					if key == "DynamicForward" {
						assert.Contains(t, body, "SOCKS  127.0.0.1:1080")
					} else {
						require.Contains(t, body, "目标端口")
						before, _, _ := strings.Cut(body, "目标端口")
						_, between, found := strings.Cut(before, "› 监听端口")
						assert.True(t, found && strings.Count(between, "\n") >= 4, "separate listener and destination")
					}
				}
			}
			pressPrompt(p, "esc")
			assert.Equal(t, parent, strings.Split(p.View().Content, "\n"))
		}
		pressPrompt(p, "down")
	}
}

func TestPromptForwardEditorScrollAndLongRoute(t *testing.T) {
	p, _ := editorTestPrompt(t, "Host dev\n"+strings.Repeat(" LocalForward 8080 localhost:80\n", 20))
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	pressPrompt(p, "e")
	pressPrompt(p, "f5")
	pressPrompt(p, "enter")
	pressPrompt(p, "ctrl+n")
	pressPrompt(p, "12345")
	pressPrompt(p, "tab")
	pressPrompt(p, "54321")
	pressPrompt(p, "tab")
	before := ansi.Strip(p.View().Content)
	pressPrompt(p, strings.Repeat("长地址", 20))
	pressPrompt(p, "tab")
	pressPrompt(p, strings.Repeat("长目标", 20))
	after := ansi.Strip(p.View().Content)
	assert.Contains(t, after, "› 21   12345")
	assert.Contains(t, after, "▏")
	_, route, found := strings.Cut(after, "转发路径")
	require.True(t, found)
	assert.Contains(t, route, ":12345")
	assert.Contains(t, route, ":54321")
	for _, label := range []string{"本机监听", "由 SSH 服务器访问", "转发路径"} {
		a, _, _ := strings.Cut(before, label)
		b, _, _ := strings.Cut(after, label)
		assert.Equal(t, strings.Count(a, "\n"), strings.Count(b, "\n"), label)
	}
}
