package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

// TestGracefulShutdown starts a slow request, cancels the context (what
// Ctrl+C does via signal.NotifyContext) while it is running, and checks the
// request still completes before shutdown finishes.
func TestGracefulShutdown(t *testing.T) {
	core, logs := observer.New(zapcore.InfoLevel)
	log := zap.New(core)

	started := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		close(started)
		time.Sleep(300 * time.Millisecond)
		log.Info("slow request finished")
		_, _ = io.WriteString(w, "done")
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(ln.Addr().String(), mux)
	ctx, cancel := context.WithCancel(context.Background())

	runErr := make(chan error, 1)
	go func() { runErr <- Run(ctx, srv, ln, log, 10*time.Second) }()

	type result struct {
		status int
		body   string
		err    error
	}
	resCh := make(chan result, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/slow")
		if err != nil {
			resCh <- result{err: err}
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		resCh <- result{status: resp.StatusCode, body: string(b)}
	}()

	<-started
	cancel() // "Ctrl+C" while the request is running

	if err := <-runErr; err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	res := <-resCh
	if res.err != nil || res.status != 200 || res.body != "done" {
		t.Fatalf("slow request = %+v, want 200 done", res)
	}

	// Log order: shutting down → slow request finished → shutdown complete.
	var order []string
	for _, e := range logs.All() {
		switch e.Message {
		case "shutting down", "slow request finished", "shutdown complete":
			order = append(order, e.Message)
		}
	}
	want := []string{"shutting down", "slow request finished", "shutdown complete"}
	if len(order) != 3 || order[0] != want[0] || order[1] != want[1] || order[2] != want[2] {
		t.Errorf("log order = %q, want %q", order, want)
	}

	if _, err := http.Get("http://" + ln.Addr().String() + "/slow"); err == nil {
		t.Error("server still accepts requests after shutdown")
	}
}

func TestShutdownTimeout(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/stuck", func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	})
	defer close(release)

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	go func() { runErr <- Run(ctx, New("", mux), ln, zap.NewNop(), 50*time.Millisecond) }()

	go func() { _, _ = http.Get("http://" + ln.Addr().String() + "/stuck") }()
	<-started
	cancel()
	if err := <-runErr; err == nil {
		t.Error("want an error when requests outlive the shutdown timeout")
	}
}

func TestRunReturnsListenerError(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	ln.Close() // Serve fails at once
	err := Run(context.Background(), New("", http.NewServeMux()), ln, zap.NewNop(), time.Second)
	if err == nil {
		t.Error("want the Serve error")
	}
}
