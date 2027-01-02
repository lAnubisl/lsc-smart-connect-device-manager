package panel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
	"lsc-smart-connect-device-manager/internal/scheduling"
)

type scheduleServiceFake struct {
	scheduleService
	entry scheduling.Entry
	save  func(context.Context, device.Ref, scheduling.Rule) error
}

func (f *scheduleServiceFake) Get(device.Ref) scheduling.Entry { return f.entry }
func (f *scheduleServiceFake) Save(ctx context.Context, target device.Ref, rule scheduling.Rule) error {
	return f.save(ctx, target, rule)
}

type calendarFake struct{}

func (f calendarFake) Location() *time.Location   { return time.UTC }
func (f calendarFake) SunsetReady() bool          { return false }
func (f calendarFake) Sunset(time.Time) time.Time { return time.Time{} }

func TestScheduleHandlerPreservesSubmittedRuleOnFailure(t *testing.T) {
	target := device.Ref{ID: "desk", Kind: device.Light}
	stored := scheduling.Entry{Target: target, Rule: scheduling.Rule{OffTime: "21:00"}}
	service := &scheduleServiceFake{entry: stored}
	calls := 0
	service.save = func(ctx context.Context, got device.Ref, rule scheduling.Rule) error {
		calls++
		if got != target || rule != (scheduling.Rule{OnMode: "time", OnTime: "17:00", OffTime: "22:00"}) {
			t.Errorf("unexpected save: %+v %+v", got, rule)
		}
		return scheduling.ErrSaveFailed
	}
	handler := (&web{schedules: service, calendar: calendarFake{}, auth: &authenticator{}}).handler()
	req := httptest.NewRequest(http.MethodPost, "/lights/desk/schedule", strings.NewReader("on_time=17:00&off_time=22:00"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	for _, want := range []string{`value="17:00"`, `value="22:00"`, scheduling.ErrSaveFailed.Error()} {
		if !strings.Contains(res.Body.String(), want) {
			t.Errorf("missing %q in %s", want, res.Body.String())
		}
	}
	if res.Code != http.StatusOK || calls != 1 || service.entry != stored {
		t.Fatalf("failed save changed stored state or unexpected status/calls: %d %d %+v", res.Code, calls, service.entry)
	}
}

func TestPresenceEditor(t *testing.T) {
	for _, kind := range []device.Kind{device.Light, device.Plug} {
		service := &scheduleServiceFake{}
		service.save = func(_ context.Context, target device.Ref, rule scheduling.Rule) error {
			if rule.Sensor != "Hall" || !rule.RequirePresence {
				t.Fatalf("unexpected rule %+v", rule)
			}
			service.entry = scheduling.Entry{Target: target, Rule: rule}
			return nil
		}
		handler := (&web{sensors: []string{"Hall"}, schedules: service, calendar: calendarFake{}, auth: &authenticator{}}).handler()
		for _, sensor := range []string{"Hall", "Unknown"} {
			req := httptest.NewRequest(http.MethodPost, "/"+string(kind)+"/desk/schedule", strings.NewReader("on_time=18:00&off_time=23:00&require_presence=true&sensor="+sensor))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			body := res.Body.String()
			if sensor == "Hall" {
				if !strings.Contains(body, `value="Hall" selected`) || !strings.Contains(body, `name="require_presence" value="true" checked`) {
					t.Fatal(body)
				}
			} else if !strings.Contains(body, "Choose a configured presence sensor.") {
				t.Fatal(body)
			}
		}
	}
}
