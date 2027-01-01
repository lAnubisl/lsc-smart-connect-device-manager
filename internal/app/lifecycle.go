package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

const shutdownTimeout = 10 * time.Second

// serve owns the listener and waits for both HTTP shutdown and scheduler cleanup.
// Request contexts remain live while HTTP requests drain; scheduler work stops
// immediately when the parent is canceled or the server stops serving.
func serve(ctx context.Context, server *http.Server, listener net.Listener, runSchedules func(context.Context)) error {
	defer listener.Close()
	if err := ctx.Err(); err != nil {
		return nil
	}
	scheduleCtx, cancelSchedules := context.WithCancel(ctx)
	defer cancelSchedules()
	schedulesDone := make(chan struct{})
	go func() {
		defer close(schedulesDone)
		runSchedules(scheduleCtx)
	}()
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.Serve(listener) }()

	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-serverDone:
	}
	cancelSchedules()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancelShutdown()
	shutdownErr := server.Shutdown(shutdownCtx)
	if shutdownErr != nil {
		// Closing active connections cancels request contexts after the grace period.
		shutdownErr = errors.Join(shutdownErr, server.Close())
	}
	if serveErr == nil {
		serveErr = <-serverDone
	}
	<-schedulesDone
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	return errors.Join(serveErr, shutdownErr)
}
