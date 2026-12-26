//go:build !windows

package tssh

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestControlMasterUsesActiveConfiguration(t *testing.T) {
	previous := userConfig
	defer func() { userConfig = previous }()
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	require.NoError(t, os.WriteFile(path, []byte(`version: 1
defaults:
  port: 2222
  identity_files: [~/default-key]
profiles:
  remote:
    user: config-user
    identity_files: [~/review-key]
    control_master: auto
    control_path: /tmp/review-%C
    control_persist: 10m
    compression: true
hosts:
  - name: prod
    profile: remote
    host: config-host
    port: 2200
    proxy_jump: other
    session: {log: true, terminal_keep_alive: true}
    password_command: review-secret-command
    ctrl_expect: [{pattern: prompt, send: private-marker}]
  - name: other
    host: jump.example
    user: jumper
    hidden: true
    password: private-marker
`), 0600))
	userConfig = &tsshConfig{configPath: path}
	args := &sshArgs{Destination: "dest-user@prod:2300", originalDest: "dest-user@prod:2300"}
	param, err := getSshParam(args, false)
	require.NoError(t, err)
	require.NoError(t, args.Option.UnmarshalText([]byte("Password=private-marker")))
	require.NoError(t, args.Option.UnmarshalText([]byte("Compression=yes")))
	content, err := controlConfigContent(args)
	require.NoError(t, err)
	assert.NotContains(t, content, "private-marker")
	assert.NotContains(t, content, "review-secret-command")
	assert.NotContains(t, content, "EnableSessionLog")
	wrapper := filepath.Join(dir, "wrapper config")
	require.NoError(t, os.WriteFile(wrapper, []byte(content), 0600))
	argv := controlMasterArgs(param, wrapper)
	assert.NotContains(t, strings.Join(argv, " "), "private-marker")
	assert.Contains(t, argv, "-ocompression=yes")
	assert.Contains(t, argv, wrapper)
	assert.NotContains(t, argv, path)
	assert.Contains(t, argv, "-oHostName=config-host")
	assert.Contains(t, argv, "dest-user")
	assert.Contains(t, argv, "2300")
	assert.Equal(t, "prod", argv[len(argv)-2])
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("OpenSSH unavailable for config validation")
	}
	// Evaluate without initiating a network connection.
	out, err := exec.Command("ssh", append([]string{"-G"}, argv...)...).CombinedOutput()
	require.NoError(t, err, string(out))
	assert.Contains(t, string(out), "hostname config-host\n")
	assert.Contains(t, string(out), "user dest-user\n")
	assert.Contains(t, string(out), "port 2300\n")
	assert.True(t, strings.Contains(string(out), "identityfile ~/review-key"))

	assert.Contains(t, string(out), "proxyjump other")
	assert.NotContains(t, string(out), "identityfile ~/default-key")
	assert.Contains(t, string(out), "controlpersist 600")
	out, err = exec.Command("ssh", "-G", "-F", wrapper, "other").CombinedOutput()
	require.NoError(t, err, string(out))
	assert.Contains(t, string(out), "hostname jump.example")
	assert.Contains(t, string(out), "port 2222")
	assert.Contains(t, string(out), "identityfile ~/default-key")
}
