package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestServeDrainsRequestsAndWaitsForScheduler(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	requestStarted := make(chan struct{})
	releaseRequest := make(chan struct{})
	var releaseRequestOnce sync.Once
	finishRequest := func() { releaseRequestOnce.Do(func() { close(releaseRequest) }) }
	defer finishRequest()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(requestStarted)
		select {
		case <-releaseRequest:
			io.WriteString(w, "finished")
		case <-r.Context().Done():
		}
	})}
	defer server.Close()
	schedulerCanceled := make(chan struct{})
	releaseScheduler := make(chan struct{})
	var releaseSchedulerOnce sync.Once
	finishScheduler := func() { releaseSchedulerOnce.Do(func() { close(releaseScheduler) }) }
	defer finishScheduler()
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, server, listener, func(ctx context.Context) {
			<-ctx.Done()
			close(schedulerCanceled)
			<-releaseScheduler
		})
	}()
	response := make(chan error, 1)
	go func() {
		client := &http.Client{Timeout: 5 * time.Second}
		defer client.CloseIdleConnections()
		res, err := client.Get("http://" + listener.Addr().String())
		if err == nil {
			defer res.Body.Close()
			var body []byte
			body, err = io.ReadAll(res.Body)
			if err == nil && string(body) != "finished" {
				err = errors.New("active request did not finish normally")
			}
		}
		response <- err
	}()
	select {
	case <-requestStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("HTTP request did not start")
	}
	cancel()
	select {
	case <-schedulerCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("scheduler was not canceled")
	}
	finishRequest()
	select {
	case err := <-response:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("HTTP request did not drain")
	}
	select {
	case err := <-done:
		t.Fatalf("serve returned before scheduler cleanup: %v", err)
	default:
	}
	finishScheduler()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("graceful shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not finish")
	}
}

func TestServeFailureCancelsScheduler(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener.Close()
	stopped := false
	err = serve(t.Context(), &http.Server{}, listener, func(ctx context.Context) {
		<-ctx.Done()
		stopped = true
	})
	if !errors.Is(err, net.ErrClosed) || !stopped {
		t.Fatalf("server failure: error %v, scheduler stopped %t", err, stopped)
	}
}

func TestServeCanceledBeforeStartupClosesListener(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err = serve(ctx, &http.Server{}, listener, func(context.Context) { t.Error("started a scheduler after cancellation") })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := listener.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("listener left open after cancellation: %v", err)
	}
}

func TestServeClosesRequestsAfterGracePeriod(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	requestCanceled := make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(requestCanceled)
	})}
	defer server.Close()
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, server, listener, func(ctx context.Context) { <-ctx.Done() })
	}()
	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		client := &http.Client{Timeout: shutdownTimeout + 5*time.Second}
		defer client.CloseIdleConnections()
		if res, err := client.Get("http://" + listener.Addr().String()); err == nil {
			res.Body.Close()
		}
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("shutdown did not report exhausted grace period: %v", err)
		}
	case <-time.After(shutdownTimeout + 5*time.Second):
		t.Fatal("shutdown did not force-close active connections")
	}
	select {
	case <-requestCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("force-close did not cancel request context")
	}
	select {
	case <-clientDone:
	case <-time.After(5 * time.Second):
		t.Fatal("client connection remained open")
	}
}
