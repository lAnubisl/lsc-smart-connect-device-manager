package deviceapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestOperationDeadlineIncludesRetriesAndBackoff(t *testing.T) {
	cases := []struct {
		name         string
		callerBudget time.Duration
		attemptDelay time.Duration
		wantBudget   time.Duration
		wantAttempts int
	}{
		{"total budget", 10 * time.Minute, time.Minute, Timeout, 3},
		{"earlier caller deadline", 20 * time.Second, time.Minute, 20 * time.Second, 1},
		{"deadline during backoff", 500 * time.Millisecond, 0, 500 * time.Millisecond, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				testOperationDeadlineCase(t, tc.callerBudget, tc.attemptDelay, tc.wantBudget, tc.wantAttempts)
			})
		})
	}
}

func testOperationDeadlineCase(t *testing.T, callerBudget, attemptDelay, wantBudget time.Duration, wantAttempts int) {
	api, err := New("http://example.test", "")
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), callerBudget)
	defer cancel()
	attempts := 0
	api.client.Transport = apiTestTransport(func(r *http.Request) (*http.Response, error) {
		attempts++
		if deadline, ok := r.Context().Deadline(); !ok || !deadline.Equal(started.Add(wantBudget)) {
			t.Errorf("attempt %d deadline = %v, want %v", attempts, deadline, started.Add(wantBudget))
		}
		return deadlineAttemptResponse(r, attemptDelay)
	})
	err = api.request(ctx, http.MethodGet, "plugs", nil, new(any))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(started); elapsed != wantBudget || attempts != wantAttempts {
		t.Fatalf("elapsed %s, attempts %d; want %s, %d", elapsed, attempts, wantBudget, wantAttempts)
	}
}

func deadlineAttemptResponse(r *http.Request, delay time.Duration) (*http.Response, error) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-r.Context().Done():
		return nil, r.Context().Err()
	case <-timer.C:
		return &http.Response{
			StatusCode: http.StatusBadGateway,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("unavailable")),
		}, nil
	}
}
