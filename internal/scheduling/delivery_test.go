package scheduling

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

func TestRestartAfterClaimWithoutDispatchDoesNotReplay(t *testing.T) {
	directory := t.TempDir()
	options := Options{Location: time.UTC}
	s, err := openTestSchedule(directory, options)
	if err != nil {
		t.Fatal(err)
	}
	target := device.Ref{ID: "desk", Kind: device.Plug}
	if err := s.Save(target, Rule{OnMode: OnModeTime, OnTime: "17:00"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 19, 17, 0, 0, 0, time.UTC)
	if events := s.Due(now); len(events) != 1 {
		t.Fatalf("expected a claimed action, got %v", events)
	}
	// Simulate termination in the gap: discard the event without calling the API.
	restarted, err := openTestSchedule(directory, options)
	if err != nil {
		t.Fatal(err)
	}
	if got := restarted.Get(target).LastOn; got != "2026-11-19T17:00" {
		t.Fatalf("lost claim: %q", got)
	}
	if events := restarted.Due(now); len(events) != 0 {
		t.Fatalf("replayed an undispatched claim: %v", events)
	}
	if events := restarted.Due(now.Add(time.Minute)); len(events) != 0 {
		t.Fatalf("replayed a missed minute: %v", events)
	}
	if events := restarted.Due(now.AddDate(0, 0, 1)); len(events) != 1 {
		t.Fatalf("claim suppressed the next day's action: %v", events)
	}
}

func TestCancellationAfterClaimPreservesMarkerWithoutDispatch(t *testing.T) {
	directory := t.TempDir()
	options := Options{Location: time.UTC}
	s, err := openTestSchedule(directory, options)
	if err != nil {
		t.Fatal(err)
	}
	target := device.Ref{ID: "desk", Kind: device.Light}
	if err := s.Save(target, Rule{OffTime: "17:00"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var status ExecutionStatus
	reporter := reporterFunc(func(report ExecutionReport) {
		status.Report(report)
		if report.Stage == AttemptRecorded {
			cancel()
		}
	})
	api := powerSetterFunc(func(context.Context, device.Ref, bool) error {
		t.Error("called API after cancellation prevented dispatch")
		return nil
	})
	now := time.Date(2026, 11, 19, 17, 0, 0, 0, time.UTC)
	runner := NewRunner(s.Store, s.Calendar, api, reporter)
	var pending sync.WaitGroup
	runner.execute(ctx, now, time.Now().Add(time.Minute), &pending)
	pending.Wait()
	report, ok := status.Latest(target)
	if !ok || report.Stage != CommandFailed || !errors.Is(report.Err, context.Canceled) {
		t.Fatalf("canceled dispatch report: %+v", report)
	}
	restarted, err := openTestSchedule(directory, options)
	if err != nil {
		t.Fatal(err)
	}
	if restarted.Get(target).LastOff == "" {
		t.Fatal("cancellation rolled back the attempt marker")
	}
	if events := restarted.Due(now); len(events) != 0 {
		t.Fatalf("canceled claim replayed after restart: %v", events)
	}
}

func TestMissedMinuteIsSkipped(t *testing.T) {
	s, err := openTestSchedule(t.TempDir(), Options{Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	target := device.Ref{ID: "desk", Kind: device.Plug}
	if err := s.Save(target, Rule{OffTime: "17:00"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 19, 17, 1, 0, 0, time.UTC)
	if events := s.Due(now); len(events) != 0 {
		t.Fatalf("dispatched a missed minute: %v", events)
	}
	if s.Get(target).LastOff != "" {
		t.Fatal("claimed an action outside its minute")
	}
}
