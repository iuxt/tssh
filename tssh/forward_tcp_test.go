package tssh

import (
	"io"
	"net"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

type queuedForwardListener struct {
	net.Listener
	conns chan net.Conn
}

func (l *queuedForwardListener) Accept() (net.Conn, error) {
	c, ok := <-l.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}

func (*queuedForwardListener) Close() error { return nil }

func TestForwardBoundsPendingDialsOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const total = maxForwardDials + 1
		listener := &queuedForwardListener{conns: make(chan net.Conn, total)}
		outgoing := make(chan net.Conn, total)
		for range total {
			in, peer := net.Pipe()
			defer peer.Close()
			listener.conns <- in
			out, backend := net.Pipe()
			defer backend.Close()
			outgoing <- out
		}
		close(listener.conns)
		var started atomic.Int32
		release := make(chan struct{})
		dial := func(string, string, time.Duration) (net.Conn, error) {
			started.Add(1)
			<-release
			return <-outgoing, nil
		}
		go serveForwardListener(listener, "test", "tcp", "test:22", time.Second, dial)
		synctest.Wait()
		// No more than the configured number may be dialing at once.
		pending := started.Load()
		close(release)
		synctest.Wait()
		// The final dial must start even though all streams are still open.
		require.EqualValues(t, maxForwardDials, pending)
		require.EqualValues(t, total, started.Load())
	})
}

type halfClosePipe struct {
	*io.PipeReader
	*io.PipeWriter
}

func (p halfClosePipe) CloseRead() error  { return p.PipeReader.Close() }
func (p halfClosePipe) CloseWrite() error { return p.PipeWriter.Close() }
func (p halfClosePipe) Close() error {
	_ = p.CloseRead()
	return p.CloseWrite()
}

func newHalfClosePipe() (halfClosePipe, halfClosePipe) {
	a, b := io.Pipe()
	c, d := io.Pipe()
	return halfClosePipe{a, d}, halfClosePipe{c, b}
}

func TestForwardDistinguishesEOFAndReset(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{{"half close", nil}, {"reset", io.ErrUnexpectedEOF}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, incoming := newHalfClosePipe()
				outgoing, backend := newHalfClosePipe()
				defer client.Close()
				defer backend.Close()
				done := make(chan struct{})
				go func() { tcpForward(incoming, outgoing); close(done) }()
				require.NoError(t, client.PipeWriter.CloseWithError(tc.err))
				synctest.Wait()
				if tc.err == nil {
					_, err := backend.Read(make([]byte, 1))
					require.ErrorIs(t, err, io.EOF)
					_, err = backend.Write([]byte("reply"))
					require.NoError(t, err)
					require.NoError(t, backend.CloseWrite())
					data, err := io.ReadAll(client)
					require.NoError(t, err)
					require.Equal(t, "reply", string(data))
					synctest.Wait()
				}
				select {
				case <-done:
				default:
					t.Fatal("forward blocked on an idle peer")
				}
			})
		})
	}
}
