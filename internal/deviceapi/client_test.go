package deviceapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAPIRequestRetries(t *testing.T) {
	cases := []struct {
		name     string
		statuses []int
		wantErr  error
	}{
		{name: "success", statuses: []int{200}},
		{name: "first retry", statuses: []int{502, 200}},
		{name: "second retry", statuses: []int{502, 502, 200}},
		{name: "exhausted", statuses: []int{502, 502, 502}, wantErr: apiStatusError(502)},
		{name: "other error", statuses: []int{503}, wantErr: apiStatusError(503)},
		{name: "retry then other error", statuses: []int{502, 404}, wantErr: apiStatusError(404)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testAPIRequestRetry(t, tc.statuses, tc.wantErr)
		})
	}
}

func testAPIRequestRetry(t *testing.T, statuses []int, wantErr error) {
	t.Parallel()
	var attempts []time.Time
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertPreservedRetryRequest(t, r)
		attempts = append(attempts, time.Now())
		status := retryStatus(statuses, len(attempts))
		w.WriteHeader(status)
		fmt.Fprint(w, `{"on":true,"result":"confirmed"}`)
	}))
	defer server.Close()
	api, err := New(server.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	var state lightPowerState
	err = api.request(context.Background(), http.MethodPatch, "lights/strip/state", strings.NewReader(`{"on":true}`), &state)
	server.Close()
	assertRetryResult(t, err, wantErr, statuses, attempts, state)
}

func assertPreservedRetryRequest(t *testing.T, r *http.Request) {
	payload, err := io.ReadAll(r.Body)
	valid := err == nil &&
		string(payload) == `{"on":true}` &&
		r.Method == http.MethodPatch &&
		r.URL.Path == "/lights/strip/state" &&
		r.Header.Get("Authorization") == "Bearer test-token" &&
		r.Header.Get("Content-Type") == "application/json"
	if !valid {
		t.Errorf("request was not preserved: %s %s, headers %v, body %q, error %v", r.Method, r.URL.Path, r.Header, payload, err)
	}
}

func retryStatus(statuses []int, attempt int) int {
	if attempt <= len(statuses) {
		return statuses[attempt-1]
	}
	return http.StatusInternalServerError
}

func assertRetryResult(t *testing.T, err, wantErr error, statuses []int, attempts []time.Time, state lightPowerState) {
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
	if len(attempts) != len(statuses) {
		t.Fatalf("attempts = %d, want %d", len(attempts), len(statuses))
	}
	assertRetryDelays(t, attempts)
	if err == nil && (state.On == nil || !*state.On || state.Result != "confirmed") {
		t.Fatalf("unexpected response: %+v", state)
	}
}

func assertRetryDelays(t *testing.T, attempts []time.Time) {
	for i := 1; i < len(attempts); i++ {
		if delay := attempts[i].Sub(attempts[i-1]); delay < time.Second<<uint(i-1) {
			t.Errorf("retry %d waited only %s", i, delay)
		}
	}
}

func TestAPIRequestCancellationDuringBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	attempts := 0
	api, err := New("http://example.test", "")
	if err != nil {
		t.Fatal(err)
	}
	api.client.Transport = apiTestTransport(func(r *http.Request) (*http.Response, error) {
		attempts++
		cancel()
		return &http.Response{
			StatusCode: http.StatusBadGateway,
			Body:       io.NopCloser(strings.NewReader("connectivity error")),
			Header:     make(http.Header),
		}, nil
	})
	started := time.Now()
	err = api.request(ctx, http.MethodGet, "plugs", nil, new(any))
	if !errors.Is(err, context.Canceled) || attempts != 1 {
		t.Fatalf("error = %v, attempts = %d", err, attempts)
	}
	if time.Since(started) >= time.Second {
		t.Fatal("cancellation did not interrupt backoff")
	}
}

type apiTestTransport func(*http.Request) (*http.Response, error)

func (f apiTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}
