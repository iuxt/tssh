package tssh

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfigFileWriterLock(t *testing.T) {
	const childPath = "TSSH_TEST_CONFIG_LOCK_PATH"
	before, after := []byte("version: 1\n"), []byte("version: 1\nhosts: []\n")
	if path := os.Getenv(childPath); path != "" {
		require.ErrorIs(t, writeConfigFile(path, before, after), errConfigBusy)
		return
	}

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, before, 0600))
	t.Run("busy", func(t *testing.T) {
		lock, err := lockConfigFile(path)
		require.NoError(t, err)
		defer releaseConfigLock(lock)
		// Hold the lock while a second tssh process attempts an otherwise valid save.
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestConfigFileWriterLock$")
		cmd.Env = append(os.Environ(), childPath+"="+path)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		require.ErrorIs(t, writeConfigFile(path, before, after), errConfigBusy)
	})

	require.NoError(t, writeConfigFile(path, before, after))
	require.ErrorContains(t, writeConfigFile(path, before, before), "已被其他程序修改")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, after, data)
}
