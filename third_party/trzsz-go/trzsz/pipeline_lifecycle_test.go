package trzsz

import (
	"bytes"
	"encoding/base64"
	"io"
	"net"
	"os"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCancelBeforeFirstChunkAck(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "data")
	require.NoError(t, err)
	defer file.Close()
	n, err := file.Write(make([]byte, 128*1024))
	require.NoError(t, err)
	_, err = file.Seek(0, io.SeekStart)
	require.NoError(t, err)

	// synctest also fails if an encoder or sender is left blocked at the end.
	synctest.Test(t, func(t *testing.T) {
		out := newTestWriter(t)
		tr := newTransfer(out, nil)
		defer tr.cleanup()
		tr.transferConfig.Protocol = kProtocolVersion4
		tr.transferConfig.CompressType = kCompressNo
		tr.transferConfig.Timeout = 0
		done := make(chan error, 1)
		go func() {
			_, err := tr.sendFileDataV2(&simpleFileReader{file, int64(n)}, nil)
			done <- err
		}()
		synctest.Wait()
		out.assertBufferCount(1)
		tr.stopTransferringFiles(false)
		require.ErrorIs(t, <-done, errStopped)
	})
}

type pausedFileWriter struct {
	resume          chan error
	writing, closed bool
}

func (w *pausedFileWriter) getFile() *os.File { return nil }
func (w *pausedFileWriter) Close() error      { w.closed = true; return nil }
func (w *pausedFileWriter) Write(data []byte) (int, error) {
	w.writing = true
	err := <-w.resume
	w.writing = false
	if err != nil {
		return 0, err
	}
	return len(data), nil
}

func TestReceivePipelineShutdown(t *testing.T) {
	defer SetAffectedByWindows(isWindowsEnvironment())
	SetAffectedByWindows(false)
	for _, mode := range []string{"cancel", "disk error"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tr := newTransfer(io.Discard, nil)
				defer tr.cleanup()
				tr.transferConfig.Protocol = kProtocolVersion4
				tr.transferConfig.Timeout = 0
				tr.addReceivedData([]byte("#DATA:YWJj\n"), false)
				w := &pausedFileWriter{resume: make(chan error)}
				done := make(chan error, 1)
				go func() {
					_, err := tr.recvFileDataV2(w, 4, nil)
					done <- err
				}()
				synctest.Wait()
				require.True(t, w.writing)
				if mode == "cancel" {
					tr.stopTransferringFiles(true)
					synctest.Wait()
					require.False(t, w.closed)
					w.resume <- nil
					require.ErrorIs(t, <-done, errStoppedAndDeleted)
				} else {
					// There is no final packet or receive timeout to release the reader.
					w.resume <- io.ErrShortWrite
					require.ErrorContains(t, <-done, io.ErrShortWrite.Error())
				}
				require.True(t, w.closed)
			})
		})
	}
}

func TestChunkTimingWhileStopping(t *testing.T) {
	tr := newTransfer(io.Discard, nil)
	defer tr.cleanup()
	tr.setLastChunkTime(time.Second)
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 100 {
			tr.setLastChunkTime(time.Second)
		}
	})
	wg.Go(func() { tr.stopTransferringFiles(false) })
	wg.Wait()
	require.Equal(t, 2*time.Second, tr.getCleanTimeout())
}

func TestTunnelHandshakeLifecycle(t *testing.T) {
	for _, mode := range []string{"late dial", "late hello", "fragmented hello"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tr := newTransfer(io.Discard, nil)
				defer tr.cleanup()
				client, server := net.Pipe()
				defer server.Close()
				tr.connectToTunnel(func(int) net.Conn {
					if mode == "late dial" {
						time.Sleep(2 * time.Second)
					}
					return client
				}, "local", 123)
				clientHello, serverHello := getHelloConstant("local", 123)
				if mode != "late dial" {
					buf := make([]byte, len(clientHello))
					_, err := io.ReadFull(server, buf)
					require.NoError(t, err)
					require.Equal(t, clientHello, string(buf))
				}
				if mode == "fragmented hello" {
					_, err := io.WriteString(server, serverHello[:3])
					require.NoError(t, err)
					_, err = io.WriteString(server, serverHello[3:])
					require.NoError(t, err)
					tr.tunnelInitWG.Wait()
					require.True(t, tr.tunnelConnected.Load())
					return
				}
				tr.tunnelInitWG.Wait()
				require.Nil(t, tr.tunnelConn.Load())
				_, err := server.Read(make([]byte, 1))
				require.ErrorIs(t, err, io.EOF)
			})
		})
	}
}

func TestDecodeBase64ShortReads(t *testing.T) {
	tr := newTransfer(nil, nil)
	defer tr.cleanup()
	input := bytes.Repeat([]byte("transfer-data"), 5600)
	source := make(chan []byte, 1)
	source <- []byte(base64.StdEncoding.EncodeToString(input))
	close(source)
	ctx := newPipelineContext()
	defer ctx.cancel(nil)
	saved, hashed := tr.pipelineDecodeData(ctx, source, false)
	var a, b []byte
	for part := range saved {
		// Appending to a delivered slice must not overwrite the next read.
		require.Equal(t, len(part), cap(part))
		a = append(a, part...)
		b = append(b, (<-hashed)...)
	}
	require.NoError(t, ctx.Err())
	require.Equal(t, input, a)
	require.Equal(t, input, b)
}
