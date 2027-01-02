package scheduling

import (
	"context"
	"lsc-smart-connect-device-manager/internal/device"
	"testing"
	"time"
)

type testPresencePower struct {
	on     bool
	writes int
}

func (p *testPresencePower) ReadPower(context.Context, device.Ref) (*bool, error) { return &p.on, nil }
func (p *testPresencePower) SetPower(_ context.Context, _ device.Ref, on bool) error {
	p.on = on
	p.writes++
	return nil
}

func TestPresenceSchedule(t *testing.T) {
	for _, kind := range []device.Kind{device.Light, device.Plug} {
		dir := t.TempDir()
		store, err := OpenStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		target := device.Ref{Kind: kind, ID: "desk"}
		rule := Rule{OnMode: OnModeTime, OnTime: "20:00", OffTime: "02:00", Sensor: "hall", RequirePresence: true}
		if err := store.Save(target, rule); err != nil {
			t.Fatal(err)
		}
		store, err = OpenStore(dir)
		if err != nil || store.Get(target).Rule != rule {
			t.Fatal("reload", err)
		}
		cal, _ := NewCalendar(Options{Location: time.UTC})
		api := &testPresencePower{}
		runner := NewRunner(store, cal, api, nil)
		var present bool
		calls := 0
		runner.ConfigurePresence(store, api, func(context.Context, string) (bool, error) { calls++; return present, nil }, nil)
		for _, step := range []struct {
			hour           int
			occupied, want bool
			reads, writes  int
		}{
			{19, true, false, 0, 0}, {20, false, false, 1, 0}, {21, true, true, 2, 1}, {22, false, false, 3, 2}, {23, true, true, 4, 3}, {0, true, true, 5, 3}, {2, true, false, 5, 4},
		} {
			now := time.Date(2026, 1, 1, step.hour, 0, 0, 0, time.UTC)
			present = step.occupied
			if len(runner.Due(now)) != 0 {
				t.Fatal("unexpected unconditional command")
			}
			runner.reconcile(t.Context(), now)
			if api.on != step.want || calls != step.reads || api.writes != step.writes {
				t.Fatalf("%v: state=%v reads=%d writes=%d", step, api.on, calls, api.writes)
			}
		}
		if err := store.SetPaused(target, true); err != nil {
			t.Fatal(err)
		}
		runner.reconcile(t.Context(), time.Date(2026, 1, 1, 21, 0, 0, 0, time.UTC))
		if calls != 5 || api.on {
			t.Fatal("paused schedule ran")
		}
	}
}
