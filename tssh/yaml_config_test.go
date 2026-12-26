package tssh

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestYAMLValidation(t *testing.T) {
	for _, data := range []string{
		"Host prod\n  HostName prod.example\n",
		"hosts: []", "version: 2", "version: 1\n---\nversion: 1",
		"version: 1\nhosts: [{name: repeated}, {name: repeated}]",
		"version: 1\nhosts: [{name: 'prod*'}]",
		"version: 1\nhosts: [{name: a, profile: missing}]",
		"version: 1\nhosts: [{name: a, secret: missing}]",
		"version: 1\nhosts: [{name: a, user: x, user: y}]",
		"version: 1\nhosts: [{name: a, proxy_jump: b, proxy_command: c}]",
		"version: 1\nhosts: [{name: a, session: {lg: true}}]",
		"version: 1\nhosts: [{name: a, forwards: [{type: remote, listen: 7000}]}]",
		"version: 1\nhosts: [{name: a, host: \"x\\nUser injected\"}]",
		"version: 1\ndefaults: {port: 0}",
		"version: 1\nhosts: [null]",
		"version: 1\ndefaults: {port: 22.5}",
		"version: 1\nprofiles: {a: &base {user: root}}\nhosts: [{name: x, <<: *base}]",
		"version: 1\ndefaults: {forwards: [{type: local, listen: 70000, target: localhost:80}]}",
		"version: 1\nhosts: [{name: a, expect: [{send: PRIVATE_VALUE}]}]",
		"version: 1\ndefaults: {port: 70000}",
		"version: 1\ndefaults: {password: [PRIVATE_VALUE]}",
		"version: 1\ndefaults: {port: PRIVATE_VALUE}",
		"version: 1\nprofiles: {base: {port: -1}}",
	} {
		path := filepath.Join(t.TempDir(), "config.yaml")
		require.NoError(t, os.WriteFile(path, []byte(data), 0600))
		_, err := newUserConfig(path)
		require.Error(t, err, data)
		require.NotContains(t, err.Error(), "PRIVATE_VALUE")
	}
}

func TestYAMLInlineCredentialsAndProfiles(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "custom.yaml")
	require.NoError(t, os.WriteFile(main, []byte(`version: 1
defaults:
  user: common
  identity_files: [first]
  server_alive_interval: 30
  session: {log: true, osc52: true}
  forwards: [{type: local, listen: 8080, target: localhost:80}]
profiles:
  base:
    user: profile
    password: inherited
    port: 2200
    session: {log: false}
    expect: [{pattern: '*', send: 'never-send'}]
hosts:
  - name: target
    profile: base
    password: 'private#value'
    answers: [{answer: 'reply'}]
    user: final
    server_alive_interval: 0
    identity_files: ['key with spaces', second]
    forwards: []
    expect: []
  - name: other
    hidden: true
    profile: base
    password_command: unused
`), 0600))
	cfg, err := newUserConfig(main)
	require.NoError(t, err)
	old := userConfig
	userConfig = cfg
	t.Cleanup(func() { userConfig = old })
	require.Equal(t, []string{"target"}, promptHostAliases(getAllHosts()))
	require.Equal(t, "common", getConfig("unlisted", "User"))
	require.Equal(t, "final", getConfig("target", "User"))
	require.Equal(t, "2200", getConfig("target", "Port"))
	require.Equal(t, "0", getConfig("target", "ServerAliveInterval"))
	require.Equal(t, "no", getConfig("target", "EnableSessionLog"))
	require.Equal(t, "yes", getConfig("target", "EnableOSC52"))
	require.Equal(t, []string{"key with spaces", "second"}, getAllConfig("target", "IdentityFile"))
	require.Empty(t, getAllConfig("target", "LocalForward"))
	require.Empty(t, getConfig("target", "ExpectSendText1"))
	require.Equal(t, "0", getConfig("target", "ExpectCount"))
	require.Equal(t, "private#value", getConfig("target", "Password"))
	require.Equal(t, "reply", getConfig("target", "QuestionAnswer1"))
	require.Empty(t, getConfig("other", "Password"))
	require.Equal(t, "unused", getConfig("other", "PasswordCommand"))
	require.Empty(t, getConfig("unlisted", "Password"))
	entries := promptEntryMap(getPromptConfigEntries(getAllHosts()[0], cfg))
	require.Equal(t, "配置", entries["password"].source)
	require.NotContains(t, entries["password"].value, "private")
}

func TestYAMLExample(t *testing.T) {
	cfg, err := newUserConfig("../config.example.yaml")
	require.NoError(t, err)
	require.Equal(t, "bastion", cfg.getConfig("web01", "ProxyJump"))
	require.Equal(t, "auto", cfg.getConfig("dev", "ControlMaster"))
	require.Equal(t, []string{"127.0.0.1:8080 localhost:80"}, cfg.getAllConfig("web01", "LocalForward"))
	require.Equal(t, []string{"APP_ENV=dev", "APP_NAME=dev shell"}, cfg.getAllConfig("dev", "SetEnv"))
}
