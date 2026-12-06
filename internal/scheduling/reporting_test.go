package scheduling

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

type reporterFunc func(ExecutionReport)

func (f reporterFunc) Report(report ExecutionReport) { f(report) }

func TestRunnerReportsPersistenceAndCommandResults(t *testing.T) {
	failure := errors.New("underlying diagnostic failure")
	for _, tc := range []struct {
		name                   string
		persistErr, commandErr error
		wantStage              ExecutionStage
		wantCalls, wantReports int
	}{
		{"confirmed", nil, nil, CommandConfirmed, 1, 2},
		{"unconfirmed", nil, failure, CommandFailed, 1, 2},
		{"persistence failure", failure, nil, PersistenceFailed, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := device.Ref{ID: "desk", Kind: device.Plug}
			entry := Entry{Target: target, Rule: Rule{OffTime: "17:00"}}
			store, err := openStore(&testRepository{entries: []Entry{entry}, err: tc.persistErr})
			if err != nil {
				t.Fatal(err)
			}
			calendar, err := NewCalendar(Options{Location: time.UTC})
			if err != nil {
				t.Fatal(err)
			}
			var status ExecutionStatus
			var reports []ExecutionReport
			reporter := reporterFunc(func(report ExecutionReport) {
				// Observers may inspect the store: callbacks must run outside its lock.
				store.Get(target)
				reports = append(reports, report)
				status.Report(report)
			})
			calls := 0
			api := powerSetterFunc(func(context.Context, device.Ref, bool) error {
				calls++
				if latest, ok := status.Latest(target); !ok || latest.Stage != AttemptRecorded {
					t.Error("API called without an observable recorded attempt")
				}
				return tc.commandErr
			})
			runner := NewRunner(store, calendar, api, reporter)
			now := time.Date(2026, 11, 19, 17, 0, 0, 0, time.UTC)
			var pending sync.WaitGroup
			runner.execute(t.Context(), now, time.Now().Add(time.Minute), &pending)
			pending.Wait()
			latest, ok := status.Latest(target)
			if !ok || latest.Stage != tc.wantStage || calls != tc.wantCalls || len(reports) != tc.wantReports {
				t.Fatalf("latest %+v, calls %d, reports %d", latest, calls, len(reports))
			}
			if !latest.ScheduledAt.Equal(now) || latest.ReportedAt.IsZero() || latest.Event != (Event{Target: target, On: false}) {
				t.Fatalf("incomplete report: %+v", latest)
			}
			wantErr := tc.commandErr
			if tc.persistErr != nil {
				wantErr = tc.persistErr
			}
			if !errors.Is(latest.Err, wantErr) {
				t.Fatalf("lost error cause: %v", latest.Err)
			}
			if tc.persistErr != nil && store.Get(target) != entry {
				t.Fatal("failed persistence published an attempt")
			}
		})
	}
}

func TestExecutionStatusKeepsNewestActionWhenOlderCommandFinishesLate(t *testing.T) {
	var status ExecutionStatus
	target := device.Ref{ID: "desk", Kind: device.Light}
	now := time.Date(2026, 11, 19, 17, 0, 0, 0, time.UTC)
	newer := ExecutionReport{Event: Event{Target: target}, ScheduledAt: now, ReportedAt: now, Stage: AttemptRecorded}
	status.Report(newer)
	older := newer
	older.ScheduledAt = now.Add(-time.Minute)
	older.ReportedAt = now.Add(time.Second)
	older.Stage = CommandConfirmed
	status.Report(older)
	if got, _ := status.Latest(target); got != newer {
		t.Fatalf("older command replaced latest action: %+v", got)
	}
	other := device.Ref{ID: "desk", Kind: device.Plug}
	if _, ok := status.Latest(other); ok {
		t.Fatal("mixed reports for devices with the same ID")
	}
	var pending sync.WaitGroup
	for range 16 {
		pending.Go(func() { status.Report(newer); status.Latest(target) })
	}
	pending.Wait()
}
