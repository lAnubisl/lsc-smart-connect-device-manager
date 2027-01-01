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
	cases := []struct {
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
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testRequestErrorCase(t, failure, tc.method, tc.body, tc.response, tc.transportErr, tc.wantCause, tc.wantSyntax, tc.wantURL, tc.wantMessage)
		})
	}
}

func testRequestErrorCase(t *testing.T, failure error, method string, body, response io.Reader, transportErr, wantCause error, wantSyntax, wantURL bool, wantMessage string) {
	api, err := New("http://example.test/private", "")
	if err != nil {
		t.Fatal(err)
	}
	api.client.Transport = apiTestTransport(func(*http.Request) (*http.Response, error) {
		if transportErr != nil {
			return nil, transportErr
		}
		if response == nil {
			t.Error("invalid request reached the transport")
			return nil, failure
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(response)}, nil
	})
	err = api.request(context.Background(), method, "plugs", body, new(any))
	assertRequestErrorCause(t, err, wantCause)
	assertStructuredRequestError(t, err, wantSyntax, wantURL)
	if got := UserMessage(err); got != wantMessage {
		t.Fatalf("public message = %q, want %q", got, wantMessage)
	}
	if err.Error() == wantMessage {
		t.Fatal("diagnostic error omitted its underlying cause")
	}
}

func assertRequestErrorCause(t *testing.T, err, wantCause error) {
	var requestErr *RequestError
	if !errors.As(err, &requestErr) || errors.Unwrap(requestErr) == nil {
		t.Fatalf("request error did not retain a cause: %v", err)
	}
	if wantCause != nil && !errors.Is(err, wantCause) {
		t.Fatalf("lost underlying error %v: %v", wantCause, err)
	}
}

func assertStructuredRequestError(t *testing.T, err error, wantSyntax, wantURL bool) {
	var syntaxErr *json.SyntaxError
	var urlErr *url.Error
	if wantSyntax && !errors.As(err, &syntaxErr) || wantURL && !errors.As(err, &urlErr) {
		t.Fatalf("lost structured underlying error: %v", err)
	}
}
