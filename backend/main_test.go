package main

import (
	"context"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestDummy(t *testing.T) {
	require.True(t, true)
}

func TestServeWithGracefulShutdownDrainsHTTPAndWorkers(t *testing.T) {
	inFlightEntered := make(chan struct{})
	releaseInFlight := make(chan struct{})

	mux := http.NewServeMux()
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		close(inFlightEntered)
		<-releaseInFlight
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("drained"))
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := newHTTPServer(ln.Addr().String(), mux)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var workerWG sync.WaitGroup
	var workerExited atomic.Bool
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	workerWG.Add(1)
	go func() {
		defer workerWG.Done()
		<-workerCtx.Done()
		workerExited.Store(true)
	}()

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- serveWithGracefulShutdown(
			ctx,
			srv,
			ln,
			zap.NewNop(),
			5*time.Second,
			cancelWorkers,
			workerWG.Wait,
		)
	}()

	respCh := make(chan *http.Response, 1)
	reqErrCh := make(chan error, 1)
	go func() {
		resp, reqErr := http.Get("http://" + ln.Addr().String() + "/slow")
		if reqErr != nil {
			reqErrCh <- reqErr
			return
		}
		respCh <- resp
	}()

	// Wait for the in-flight request to enter the handler before triggering shutdown.
	select {
	case <-inFlightEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for in-flight request")
	}

	cancel()
	// Give srv.Shutdown a moment to begin draining, then let the in-flight handler finish.
	time.Sleep(50 * time.Millisecond)
	close(releaseInFlight)

	select {
	case reqErr := <-reqErrCh:
		t.Fatalf("in-flight request failed during graceful shutdown: %v", reqErr)
	case resp := <-respCh:
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for in-flight response")
	}

	select {
	case err := <-serveErrCh:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for graceful shutdown to finish")
	}

	require.True(t, workerExited.Load(), "background worker should exit cleanly on shutdown")
}
