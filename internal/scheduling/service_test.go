package scheduling

import (
	"context"
	"errors"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

type deviceListerFunc func(context.Context, device.Kind) ([]string, error)

func (f deviceListerFunc) List(ctx context.Context, kind device.Kind) ([]string, error) {
	return f(ctx, kind)
}

type failingScheduleStore struct {
	*Store
	err error
}

func (s failingScheduleStore) Save(device.Ref, Rule) error      { return s.err }
func (s failingScheduleStore) SetPaused(device.Ref, bool) error { return s.err }

func TestServiceSaveValidation(t *testing.T) {
	apiFailure := errors.New("device API unavailable")
	for _, tc := range []struct {
		name      string
		rule      Rule
		ids       []string
		apiErr    error
		wantErr   error
		wantCalls int
		invalid   bool
	}{
		{name: "invalid rule", rule: Rule{OnMode: "time", OnTime: "25:00"}, invalid: true},
		{name: "sunset without coordinates", rule: Rule{OnMode: "sunset"}, wantErr: ErrSunsetUnavailable},
		{name: "missing device", rule: Rule{OffTime: "22:00"}, ids: []string{"other"}, wantErr: ErrDeviceNotFound, wantCalls: 1},
		{name: "API failure", rule: Rule{OffTime: "22:00"}, apiErr: apiFailure, wantErr: apiFailure, wantCalls: 1},
		{name: "save", rule: Rule{OffTime: "22:00"}, ids: []string{"desk"}, wantCalls: 1},
		{name: "clear", rule: Rule{}, ids: []string{"desk"}, wantCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scheduler, err := openTestSchedule(t.TempDir(), Options{Location: time.UTC})
			if err != nil {
				t.Fatal(err)
			}
			target := device.Ref{ID: "desk", Kind: device.Light}
			original := Rule{OnMode: "time", OnTime: "17:00"}
			if err := scheduler.Save(target, original); err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			calls := 0
			devices := deviceListerFunc(func(gotCtx context.Context, kind device.Kind) ([]string, error) {
				calls++
				if gotCtx != ctx || kind != target.Kind {
					t.Error("device lookup did not receive the operation's context and device kind")
				}
				return tc.ids, tc.apiErr
			})
			service := NewService(scheduler.Store, scheduler.Calendar, devices)
			err = service.Save(ctx, target, tc.rule)
			if tc.invalid {
				if err == nil {
					t.Fatal("invalid rule was accepted")
				}
			} else if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Save error = %v, want %v", err, tc.wantErr)
			}
			if calls != tc.wantCalls {
				t.Fatalf("device lookups = %d, want %d", calls, tc.wantCalls)
			}
			want := original
			if err == nil {
				want = tc.rule
			}
			if got := service.Get(target).Rule; got != want {
				t.Fatalf("saved rule = %+v, want %+v", got, want)
			}
		})
	}
}

func TestServiceActivationAndEditing(t *testing.T) {
	scheduler, err := openTestSchedule(t.TempDir(), Options{Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	devices := deviceListerFunc(func(context.Context, device.Kind) ([]string, error) {
		return []string{"desk"}, nil
	})
	service := NewService(scheduler.Store, scheduler.Calendar, devices)
	target := device.Ref{ID: "desk", Kind: device.Plug}
	if err := service.SetEnabled(target, true); !errors.Is(err, ErrNoSchedule) {
		t.Fatalf("enabling missing schedule: %v", err)
	}
	rule := Rule{OnMode: "time", OnTime: "17:00"}
	if err := service.Save(t.Context(), target, rule); err != nil {
		t.Fatal(err)
	}
	if err := service.SetEnabled(target, false); err != nil {
		t.Fatal(err)
	}
	rule.OffTime = "22:00"
	if err := service.Save(t.Context(), target, rule); err != nil {
		t.Fatal(err)
	}
	if got := service.Get(target); got.Rule != rule || !got.Paused {
		t.Fatalf("editing a paused rule changed activation or lost actions: %+v", got)
	}
	if err := service.SetEnabled(target, true); err != nil {
		t.Fatal(err)
	}
	if got := service.Get(target); got.Rule != rule || !got.Enabled() {
		t.Fatalf("resuming changed actions or left the rule paused: %+v", got)
	}
}

func TestServicePreservesStorageErrorCauses(t *testing.T) {
	scheduler, err := openTestSchedule(t.TempDir(), Options{Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("disk full")
	devices := deviceListerFunc(func(context.Context, device.Kind) ([]string, error) {
		return []string{"desk"}, nil
	})
	service := NewService(failingScheduleStore{Store: scheduler.Store, err: failure}, scheduler.Calendar, devices)
	target := device.Ref{ID: "desk", Kind: device.Plug}
	if err := service.Save(t.Context(), target, Rule{OffTime: "22:00"}); !errors.Is(err, ErrSaveFailed) || !errors.Is(err, failure) {
		t.Fatalf("save did not preserve operation and cause: %v", err)
	}
	if err := service.SetEnabled(target, true); !errors.Is(err, ErrActivationFailed) || !errors.Is(err, failure) {
		t.Fatalf("activation did not preserve operation and cause: %v", err)
	}
}
