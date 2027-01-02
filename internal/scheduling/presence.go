package scheduling

import (
	"context"
	"log"
	"sync"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

type powerAPI interface {
	PowerSetter
	ReadPower(context.Context, device.Ref) (*bool, error)
}
type presenceController struct {
	changes <-chan struct{}
	store   *Store
	api     powerAPI
	read    func(context.Context, string) (bool, error)
}

func (r *Runner) ConfigurePresence(store *Store, api powerAPI, read func(context.Context, string) (bool, error), changes <-chan struct{}) {
	r.presence = &presenceController{changes, store, api, read}
}

func (s *Store) presenceEntries() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var entries []Entry
	for _, e := range s.entries {
		if e.Enabled() && e.RequirePresence {
			entries = append(entries, e)
		}
	}
	return entries
}

// Compare the latest daily start with the latest stop, including yesterday's
// sunset for windows that cross midnight. A simultaneous stop wins.
func (r *Runner) inWindow(rule Rule, now time.Time) bool {
	local := now.In(r.calendar.Location())
	clock := local.Format(ClockFormat)
	start := rule.OnTime
	if rule.OnMode == OnModeSunset {
		sunset := r.calendar.Sunset(local)
		if !sunset.IsZero() && sunset.Format(ClockFormat) <= clock {
			start = sunset.Format(ClockFormat)
		} else {
			yesterday := r.calendar.Sunset(local.AddDate(0, 0, -1))
			return !yesterday.IsZero() && clock < rule.OffTime && yesterday.Format(ClockFormat) > rule.OffTime
		}
	}
	if start > rule.OffTime {
		return clock >= start || clock < rule.OffTime
	}
	return clock >= start && clock < rule.OffTime
}

const presenceInterval = 10 * time.Second

func (r *Runner) watchPresence(ctx context.Context) {
	for ctx.Err() == nil {
		now := time.Now()
		next := now.Truncate(presenceInterval).Add(presenceInterval)
		poll, cancel := context.WithDeadline(ctx, next)
		r.reconcile(poll, now)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-r.presence.changes:
		case <-time.After(time.Until(next)):
		}
	}
}

func (r *Runner) reconcile(ctx context.Context, now time.Time) {
	p := r.presence
	var pending sync.WaitGroup
	defer pending.Wait()
	readings := map[string]func() bool{}
	for _, entry := range p.store.presenceEntries() {
		name := entry.Sensor
		if readings[name] == nil {
			readings[name] = sync.OnceValue(func() bool {
				present, err := p.read(ctx, name)
				if err != nil {
					log.Printf("presence sensor %q: %v", name, err)
					return false
				}
				return present
			})
		}
		read := readings[name]
		pending.Go(func() {
			on := r.inWindow(entry.Rule, now) && read()
			state, err := p.api.ReadPower(ctx, entry.Target)
			if err == nil && state != nil && *state == on {
				return
			}
			if ctx.Err() != nil || p.store.Get(entry.Target) != entry {
				return
			}
			event := Event{Target: entry.Target, On: on}
			if err := p.api.SetPower(ctx, entry.Target, on); err != nil {
				r.report(event, now, CommandFailed, err)
			} else {
				r.report(event, now, CommandConfirmed, nil)
			}
		})
	}
}
