package scheduling

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

type powerSetterFunc func(context.Context, device.Ref, bool) error

func (f powerSetterFunc) SetPower(ctx context.Context, target device.Ref, on bool) error {
	return f(ctx, target, on)
}

func TestExecutionPersistsBeforeDispatchAndDoesNotReplayFailure(t *testing.T) {
	directory := t.TempDir()
	options := Options{Location: time.UTC}
	s, err := openTestSchedule(directory, options)
	if err != nil {
		t.Fatal(err)
	}
	target := device.Ref{ID: "strip", Kind: device.Light}
	if err := s.Save(target, Rule{OnMode: "time", OnTime: "17:00"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 19, 17, 0, 0, 0, time.UTC)
	deadline := time.Now().Add(time.Minute)
	checked := make(chan error, 1)
	api := powerSetterFunc(func(ctx context.Context, got device.Ref, on bool) error {
		var checkErr error
		switch {
		case got != target || !on:
			checkErr = fmt.Errorf("unexpected command: %v on=%t", got, on)
		default:
			if d, ok := ctx.Deadline(); !ok || !d.Equal(deadline) {
				checkErr = fmt.Errorf("unexpected command deadline: %v, present=%t", d, ok)
			}
		}
		// Read from disk during the API call, rather than trusting the live store.
		reloaded, err := openTestSchedule(directory, options)
		if err != nil {
			checkErr = err
		} else if reloaded.Get(target).LastOn != "2026-11-19T17:00" {
			checkErr = errors.New("command dispatched before its attempt reached disk")
		}
		checked <- checkErr
		return errors.New("unconfirmed device command")
	})
	var pending sync.WaitGroup
	defer pending.Wait()
	NewRunner(s.Store, s.Calendar, api, nil).execute(t.Context(), now, deadline, &pending)
	select {
	case err := <-checked:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("scheduled command was not dispatched")
	}
	if events := s.Due(now); len(events) != 0 {
		t.Fatalf("failed command was replayed: %v", events)
	}
	reloaded, err := openTestSchedule(directory, options)
	if err != nil {
		t.Fatal(err)
	}
	if events := reloaded.Due(now); len(events) != 0 {
		t.Fatalf("failed command was replayed after restart: %v", events)
	}
}

func TestRunCancelsAndWaitsForCommands(t *testing.T) {
	s, err := openTestSchedule(t.TempDir(), Options{Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	// Cover either side of a minute boundary during startup without waiting for it.
	now := time.Now().UTC()
	target := device.Ref{ID: "desk", Kind: device.Plug}
	if err := s.Save(target, Rule{OnMode: "time", OnTime: now.Format(ClockFormat), OffTime: now.Add(time.Minute).Format(ClockFormat)}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	finish := func() { releaseOnce.Do(func() { close(release) }) }
	defer finish()
	api := powerSetterFunc(func(ctx context.Context, _ device.Ref, _ bool) error {
		started <- struct{}{}
		<-ctx.Done()
		canceled <- struct{}{}
		<-release
		return ctx.Err()
	})
	done := make(chan struct{})
	go func() { defer close(done); NewRunner(s.Store, s.Calendar, api, nil).Run(ctx) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("startup command did not start")
	}
	cancel()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("pending command was not canceled")
	}
	select {
	case <-done:
		t.Fatal("Run returned before command cleanup")
	default:
	}
	finish()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not finish after command cleanup")
	}
}

func TestRunAlreadyCanceledDoesNotClaimActions(t *testing.T) {
	s, err := openTestSchedule(t.TempDir(), Options{Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	target := device.Ref{ID: "desk", Kind: device.Plug}
	if err := s.Save(target, Rule{OffTime: time.Now().UTC().Format(ClockFormat)}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	NewRunner(s.Store, s.Calendar, powerSetterFunc(func(context.Context, device.Ref, bool) error {
		t.Error("dispatched a command after cancellation")
		return nil
	}), nil).Run(ctx)
	if got := s.Get(target).LastOff; got != "" {
		t.Fatalf("claimed an action after cancellation: %s", got)
	}
}
