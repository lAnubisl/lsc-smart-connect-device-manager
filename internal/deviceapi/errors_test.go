package deviceapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestRequestErrorsPreserveCausesAndPublicMessages(t *testing.T) {
	failure := errors.New("private diagnostic details")
	for _, tc := range []struct {
		name, method, wantMessage string
		body                      io.Reader
		response                  io.Reader
		transportErr              error
		wantCause                 error
		wantSyntax, wantURL       bool
	}{
		{name: "payload", method: http.MethodPut, body: failingReader{failure}, wantCause: failure, wantMessage: "Could not create the API request."},
		{name: "request creation", method: "invalid\nmethod", wantMessage: "Could not create the API request."},
		{name: "transport", method: http.MethodGet, transportErr: failure, wantCause: failure, wantURL: true, wantMessage: "Could not reach the API."},
		{name: "decode", method: http.MethodGet, response: strings.NewReader("{bad"), wantSyntax: true, wantMessage: "The API returned an invalid response."},
		{name: "body read", method: http.MethodGet, response: failingReader{failure}, wantCause: failure, wantMessage: "The API returned an invalid response."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, err := New("http://example.test/private", "")
			if err != nil {
				t.Fatal(err)
			}
			api.client.Transport = apiTestTransport(func(*http.Request) (*http.Response, error) {
				if tc.transportErr != nil {
					return nil, tc.transportErr
				}
				if tc.response == nil {
					t.Error("invalid request reached the transport")
					return nil, failure
				}
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(tc.response)}, nil
			})
			err = api.request(context.Background(), tc.method, "plugs", tc.body, new(any))
			var requestErr *RequestError
			if !errors.As(err, &requestErr) || errors.Unwrap(requestErr) == nil {
				t.Fatalf("request error did not retain a cause: %v", err)
			}
			if tc.wantCause != nil && !errors.Is(err, tc.wantCause) {
				t.Fatalf("lost underlying error %v: %v", tc.wantCause, err)
			}
			var syntaxErr *json.SyntaxError
			var urlErr *url.Error
			if tc.wantSyntax && !errors.As(err, &syntaxErr) || tc.wantURL && !errors.As(err, &urlErr) {
				t.Fatalf("lost structured underlying error: %v", err)
			}
			if got := UserMessage(err); got != tc.wantMessage {
				t.Fatalf("public message = %q, want %q", got, tc.wantMessage)
			}
			if err.Error() == tc.wantMessage {
				t.Fatal("diagnostic error omitted its underlying cause")
			}
		})
	}
}
