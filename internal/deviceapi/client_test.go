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
	for _, tc := range []struct {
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var attempts []time.Time
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				payload, err := io.ReadAll(r.Body)
				if err != nil || string(payload) != `{"on":true}` ||
					r.Method != http.MethodPatch || r.URL.Path != "/lights/strip/state" ||
					r.Header.Get("Authorization") != "Bearer test-token" ||
					r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("request was not preserved: %s %s, headers %v, body %q, error %v", r.Method, r.URL.Path, r.Header, payload, err)
				}
				attempts = append(attempts, time.Now())
				status := http.StatusInternalServerError
				if len(attempts) <= len(tc.statuses) {
					status = tc.statuses[len(attempts)-1]
				}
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
			server.Close() // Wait for handlers before inspecting their recorded attempts.
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if len(attempts) != len(tc.statuses) {
				t.Fatalf("attempts = %d, want %d", len(attempts), len(tc.statuses))
			}
			for i := 1; i < len(attempts); i++ {
				if delay := attempts[i].Sub(attempts[i-1]); delay < time.Second<<uint(i-1) {
					t.Errorf("retry %d waited only %s", i, delay)
				}
			}
			if err == nil && (state.On == nil || !*state.On || state.Result != "confirmed") {
				t.Fatalf("unexpected response: %+v", state)
			}
		})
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
