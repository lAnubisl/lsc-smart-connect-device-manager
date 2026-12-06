package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"lsc-smart-connect-device-manager/internal/device"
)

func TestLightPowerControl(t *testing.T) {
	var on atomic.Bool
	api := &powerAPIFake{
		read: func(ctx context.Context, target device.Ref) (*bool, error) {
			if target != (device.Ref{ID: "strip", Kind: device.Light}) {
				t.Errorf("unexpected read target: %+v", target)
			}
			value := on.Load()
			return &value, nil
		},
		set: func(ctx context.Context, target device.Ref, value bool) error {
			if target != (device.Ref{ID: "strip", Kind: device.Light}) {
				t.Errorf("unexpected write target: %+v", target)
			}
			on.Store(value)
			return nil
		},
	}
	handler := (&web{api: api, auth: &authenticator{}}).handler()
	const path = "/lights/strip/power"
	for _, step := range []struct {
		method string
		form   url.Values
		wantOn bool
	}{
		{method: http.MethodGet},
		{method: http.MethodPost, form: url.Values{"on": {"true"}}, wantOn: true},
		{method: http.MethodGet, wantOn: true},
		{method: http.MethodPost, form: url.Values{"on": {"false"}}},
	} {
		req := httptest.NewRequest(step.method, path, strings.NewReader(step.form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		body := res.Body.String()
		if res.Code != http.StatusOK || on.Load() != step.wantOn ||
			!strings.Contains(body, `hx-post="`+path+`"`) ||
			!strings.Contains(body, fmt.Sprintf(`aria-checked="%t"`, step.wantOn)) ||
			!strings.Contains(body, fmt.Sprintf(`name="on" value="%t"`, !step.wantOn)) {
			t.Fatalf("%s: want power state %t, got status %d and body %s", step.method, step.wantOn, res.Code, body)
		}
	}
}

// Unused capabilities are embedded so unexpected calls fail immediately.
type powerAPIFake struct {
	deviceAPI
	read func(context.Context, device.Ref) (*bool, error)
	set  func(context.Context, device.Ref, bool) error
}

func (f *powerAPIFake) ReadPower(ctx context.Context, target device.Ref) (*bool, error) {
	return f.read(ctx, target)
}
func (f *powerAPIFake) SetPower(ctx context.Context, target device.Ref, on bool) error {
	return f.set(ctx, target, on)
}

func TestPowerHandlerUnknownStateAndRejectedWrite(t *testing.T) {
	calls := 0
	api := &powerAPIFake{
		read: func(context.Context, device.Ref) (*bool, error) { return nil, nil },
		set: func(context.Context, device.Ref, bool) error {
			calls++
			return errors.New("The API did not confirm the requested state.")
		},
	}
	handler := (&web{api: api, auth: &authenticator{}}).handler()
	for _, step := range []struct {
		method, form, want string
		status             int
	}{
		{http.MethodGet, "", "Check status", http.StatusOK},
		{http.MethodPost, "on=maybe", "Expected on=true or on=false", http.StatusBadRequest},
		{http.MethodPost, "on=true", "Could not confirm the power change.", http.StatusOK},
	} {
		req := httptest.NewRequest(step.method, "/lights/strip/power", strings.NewReader(step.form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != step.status || !strings.Contains(res.Body.String(), step.want) {
			t.Fatalf("got %d %s, want %d containing %q", res.Code, res.Body.String(), step.status, step.want)
		}
	}
	if calls != 1 {
		t.Fatalf("API writes = %d, want 1", calls)
	}
}
