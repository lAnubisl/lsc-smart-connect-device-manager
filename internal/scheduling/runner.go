package scheduling

import (
	"context"
	"sync"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

// PowerSetter is the device capability required to execute schedules.
type PowerSetter interface {
	SetPower(context.Context, device.Ref, bool) error
}

// DueStore atomically claims commands only after their attempts are persisted.
type DueStore interface{ ClaimDue(time.Time, bool) Claims }

// Event describes a power action. Claims.Events contains only actions whose
// attempt markers have already been persisted.
type Event struct {
	Target device.Ref
	On     bool
}

// EvaluationCalendar supplies time calculations, independently of storage.
type EvaluationCalendar interface {
	Location() *time.Location
	Sunset(time.Time) time.Time
}

// Runner owns the minute loop and dispatch, independently of schedule editing.
type Runner struct {
	presence *presenceController
	store    DueStore
	calendar EvaluationCalendar
	api      PowerSetter
	reporter Reporter
}

// NewRunner connects the shared schedule store and calendar to command execution.
func NewRunner(store DueStore, calendar EvaluationCalendar, api PowerSetter, reporter Reporter) *Runner {
	return &Runner{store: store, calendar: calendar, api: api, reporter: reporter}
}

// Due claims only the current minute; it never replays missed minutes.
// Claiming consumes the action even if the caller never dispatches its event.
func (r *Runner) Due(now time.Time) []Event {
	atSunset := r.calendar.Sunset(now).Truncate(time.Minute).Equal(now.Truncate(time.Minute))
	claims := r.store.ClaimDue(now.In(r.calendar.Location()), atSunset)
	for _, failure := range claims.Failures {
		r.report(failure.Event, now, PersistenceFailed, failure.Err)
	}
	for _, event := range claims.Events {
		r.report(event, now, AttemptRecorded, nil)
	}
	return claims.Events
}

// Run checks the current minute immediately and at each minute boundary until
// ctx is canceled. Slow commands run independently with the next minute as deadline.
// Run waits for outstanding commands to finish after their contexts are canceled.
func (r *Runner) Run(ctx context.Context) {
	var pending sync.WaitGroup
	defer pending.Wait()
	if r.presence != nil {
		pending.Go(func() { r.watchPresence(ctx) })
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			now := time.Now()
			next := now.Truncate(time.Minute).Add(time.Minute)
			r.execute(ctx, now, next, &pending)
			timer.Reset(time.Until(next))
		}
	}
}

func (r *Runner) execute(ctx context.Context, now, deadline time.Time, pending *sync.WaitGroup) {
	if ctx.Err() != nil {
		return
	}
	for _, event := range r.Due(now) {
		pending.Go(func() {
			requestCtx, cancel := context.WithDeadline(ctx, deadline)
			defer cancel()
			err := requestCtx.Err()
			if err == nil {
				err = r.api.SetPower(requestCtx, event.Target, event.On)
			}
			stage := CommandConfirmed
			if err != nil {
				stage = CommandFailed
			}
			r.report(event, now, stage, err)
		})
	}
}

func (r *Runner) report(event Event, scheduledAt time.Time, stage ExecutionStage, err error) {
	if r.reporter != nil {
		r.reporter.Report(ExecutionReport{Event: event, ScheduledAt: scheduledAt.Truncate(time.Minute), ReportedAt: time.Now(), Stage: stage, Err: err})
	}
}
