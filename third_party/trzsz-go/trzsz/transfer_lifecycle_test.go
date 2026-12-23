package trzsz

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type peerWriter struct{ peer *trzszTransfer }

func (w peerWriter) Write(p []byte) (int, error) {
	w.peer.addReceivedData(bytes.Clone(p), false)
	return len(p), nil
}

func TestOverwriteEmptyFile(t *testing.T) {
	defer SetAffectedByWindows(isWindowsEnvironment())
	SetAffectedByWindows(false)
	for _, version := range []int{kProtocolVersion3, kProtocolVersion4} {
		for _, timeout := range []int{0, 3} {
			t.Run(fmt.Sprintf("v%d_timeout%d", version, timeout), func(t *testing.T) {
				src, dst := t.TempDir(), t.TempDir()
				name := filepath.Join(src, "empty")
				require.NoError(t, os.WriteFile(name, nil, 0600))
				target := filepath.Join(dst, "empty")
				require.NoError(t, os.WriteFile(target, []byte("old"), 0600))
				files, err := checkPathsReadable([]string{name}, false)
				require.NoError(t, err)
				sender, receiver := newTransfer(nil, nil), newTransfer(nil, nil)
				sender.writer, receiver.writer = peerWriter{receiver}, peerWriter{sender}
				defer sender.cleanup()
				defer receiver.cleanup()
				for _, peer := range []*trzszTransfer{sender, receiver} {
					peer.transferConfig.Protocol = version
					peer.transferConfig.Overwrite = true
					peer.transferConfig.Timeout = timeout
				}
				done := make(chan error, 2)
				go func() { _, err := receiver.recvFiles(dst, nil); done <- err }()
				go func() { _, err := sender.sendFiles(files, nil); done <- err }()
				deadline := time.After(5 * time.Second)
				for range 2 {
					select {
					case err := <-done:
						require.NoError(t, err)
					case <-deadline:
						sender.buffer.stopBuffer()
						receiver.buffer.stopBuffer()
						t.Fatal("transfer stalled")
					}
				}
				data, err := os.ReadFile(target)
				require.NoError(t, err)
				require.Empty(t, data)
			})
		}
	}
}

type echoAck struct{ transfer *trzszTransfer }

func (w echoAck) Write(p []byte) (int, error) {
	_, value, ok := bytes.Cut(p, []byte(":"))
	if !ok {
		return 0, io.ErrUnexpectedEOF
	}
	w.transfer.addReceivedData(append([]byte("#SUCC:"), value...), false)
	return len(p), nil
}

func requireFileClosed(t *testing.T, file *os.File) {
	t.Helper()
	// Stat can return a native invalid-handle error on Windows.
	_, err := file.Read(make([]byte, 1))
	require.ErrorIs(t, err, os.ErrClosed)
}

func TestSendFileClosesReaderBeforeNextFile(t *testing.T) {
	defer SetAffectedByWindows(isWindowsEnvironment())
	SetAffectedByWindows(false)
	for _, mode := range []string{"success", "error", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			transfer := newTransfer(io.Discard, nil)
			transfer.writer = echoAck{transfer}
			defer transfer.cleanup()
			switch mode {
			case "cancel":
				transfer.stopTransferringFiles(false)
			case "error":
				r, w := io.Pipe()
				defer w.Close()
				r.Close()
				transfer.writer = w
			}
			file, err := os.CreateTemp(t.TempDir(), "empty")
			require.NoError(t, err)
			defer file.Close()
			err = transfer.sendFileContents(&simpleFileReader{file, 0}, nil)
			if mode != "success" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			requireFileClosed(t, file)
		})
	}
}

func TestConcurrentResizeAndProgressCreation(t *testing.T) {
	f := &TrzszFilter{trigger: &trzszTrigger{}}
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 200 {
			f.SetTerminalColumns(int32(i + 40))
		}
	})
	for range 200 {
		f.createProgressBar(false, 0)
	}
	wg.Wait()
	require.Equal(t, int32(239), f.progress.Load().columns.Load())
}
