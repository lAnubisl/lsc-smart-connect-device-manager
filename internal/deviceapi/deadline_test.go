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
	for _, tc := range []struct {
		name         string
		callerBudget time.Duration
		attemptDelay time.Duration
		wantBudget   time.Duration
		wantAttempts int
	}{
		{"total budget", 10 * time.Minute, time.Minute, Timeout, 3},
		{"earlier caller deadline", 20 * time.Second, time.Minute, 20 * time.Second, 1},
		{"deadline during backoff", 500 * time.Millisecond, 0, 500 * time.Millisecond, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				api, err := New("http://example.test", "")
				if err != nil {
					t.Fatal(err)
				}
				started := time.Now()
				ctx, cancel := context.WithTimeout(context.Background(), tc.callerBudget)
				defer cancel()
				attempts := 0
				api.client.Transport = apiTestTransport(func(r *http.Request) (*http.Response, error) {
					attempts++
					if deadline, ok := r.Context().Deadline(); !ok || !deadline.Equal(started.Add(tc.wantBudget)) {
						t.Errorf("attempt %d deadline = %v, want %v", attempts, deadline, started.Add(tc.wantBudget))
					}
					timer := time.NewTimer(tc.attemptDelay)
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
				})
				err = api.request(ctx, http.MethodGet, "plugs", nil, new(any))
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("error = %v, want context.DeadlineExceeded", err)
				}
				if elapsed := time.Since(started); elapsed != tc.wantBudget || attempts != tc.wantAttempts {
					t.Fatalf("elapsed %s, attempts %d; want %s, %d", elapsed, attempts, tc.wantBudget, tc.wantAttempts)
				}
			})
		})
	}
}
