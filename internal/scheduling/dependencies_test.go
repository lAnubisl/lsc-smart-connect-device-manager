package scheduling

import (
	"context"
	"errors"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

type sunsetFlag bool

func (s sunsetFlag) SunsetReady() bool { return bool(s) }

func TestServiceRequiresOnlySunsetAvailabilityFromCalendar(t *testing.T) {
	store, err := openStore(&testRepository{})
	if err != nil {
		t.Fatal(err)
	}
	target := device.Ref{ID: "desk", Kind: device.Light}
	devices := deviceListerFunc(func(_ context.Context, kind device.Kind) ([]string, error) { return []string{target.ID}, nil })
	rule := Rule{OnMode: OnModeSunset}
	if err := NewService(store, sunsetFlag(false), devices).Save(t.Context(), target, rule); !errors.Is(err, ErrSunsetUnavailable) {
		t.Fatalf("unavailable sunset: %v", err)
	}
	if err := NewService(store, sunsetFlag(true), devices).Save(t.Context(), target, rule); err != nil {
		t.Fatal(err)
	}
	if got := store.Get(target).Rule; got != rule {
		t.Fatalf("saved %+v, want %+v", got, rule)
	}
}

type evaluationCalendarFake struct {
	location *time.Location
	sunset   time.Time
}

func (c evaluationCalendarFake) Location() *time.Location   { return c.location }
func (c evaluationCalendarFake) Sunset(time.Time) time.Time { return c.sunset }

type dueStoreFunc func(time.Time, bool) Claims

func (f dueStoreFunc) ClaimDue(local time.Time, atSunset bool) Claims { return f(local, atSunset) }

func TestRunnerUsesCalendarWithoutScheduleManagement(t *testing.T) {
	now := time.Date(2026, 11, 19, 17, 0, 0, 0, time.UTC)
	location := time.FixedZone("test-zone", 3600)
	target := device.Ref{ID: "desk", Kind: device.Plug}
	for _, sunset := range []time.Time{now, now.Add(time.Minute), {}} {
		calendar := evaluationCalendarFake{location: location, sunset: sunset}
		calls := 0
		store := dueStoreFunc(func(local time.Time, atSunset bool) Claims {
			calls++
			if local.Location() != location || local.Hour() != 18 || !local.Equal(now) || atSunset != sunset.Equal(now) {
				t.Errorf("unexpected evaluation inputs: %v sunset=%t", local, atSunset)
			}
			return Claims{Events: []Event{{Target: target, On: true}}}
		})
		events := NewRunner(store, calendar, nil, nil).Due(now)
		if calls != 1 || len(events) != 1 || events[0].Target != target {
			t.Fatalf("claim calls=%d events=%v", calls, events)
		}
	}
}
