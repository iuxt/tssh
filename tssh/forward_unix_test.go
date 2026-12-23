//go:build !windows

package tssh

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLocalUnixListenerOnlyRemovesOwnSocket(t *testing.T) {
	// Unix socket names can be shorter than the default macOS temp directory.
	dir, err := os.MkdirTemp("/tmp", "tssh-")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	for _, replacement := range []string{"none", "file", "socket"} {
		t.Run(replacement, func(t *testing.T) {
			path := filepath.Join(dir, replacement)
			listeners := listenOnLocalTCP(false, &path, "-1", "test", false, 0177)
			defer cleanupOnClose()
			require.Len(t, listeners, 1)
			if replacement != "none" {
				require.NoError(t, os.Remove(path))
			}
			switch replacement {
			case "file":
				require.NoError(t, os.WriteFile(path, []byte("new"), 0600))
			case "socket":
				next, err := net.Listen("unix", path)
				require.NoError(t, err)
				defer next.Close()
			}
			require.NoError(t, listeners[0].Close())
			require.NoError(t, listeners[0].Close())
			info, err := os.Lstat(path)
			if replacement == "none" {
				require.ErrorIs(t, err, os.ErrNotExist)
				return
			}
			require.NoError(t, err)
			require.Equal(t, replacement == "socket", info.Mode()&os.ModeSocket != 0)
		})
	}
}
