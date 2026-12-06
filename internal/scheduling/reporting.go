package scheduling

import (
	"sync"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

// ExecutionStage distinguishes recording an attempt from confirming its command.
type ExecutionStage string

const (
	PersistenceFailed ExecutionStage = "persistence_failed"
	AttemptRecorded   ExecutionStage = "attempt_recorded"
	CommandConfirmed  ExecutionStage = "command_confirmed"
	CommandFailed     ExecutionStage = "command_failed"
)

// ExecutionReport is diagnostic state, independent of persisted attempt markers.
// Err retains its underlying cause and must not be rendered directly to browsers.
type ExecutionReport struct {
	Event       Event
	ScheduledAt time.Time
	ReportedAt  time.Time
	Stage       ExecutionStage
	Err         error
}

// Reporter receives reports synchronously, after releasing the schedule store's
// lock. Implementations must be concurrency-safe and return promptly.
type Reporter interface {
	Report(ExecutionReport)
}

// ExecutionStatus keeps one latest report per device for this process lifetime.
// It is safe to use concurrently; the zero value is ready to use.
type ExecutionStatus struct {
	mu     sync.RWMutex
	latest map[device.Ref]ExecutionReport
}

func (s *ExecutionStatus) Report(report ExecutionReport) {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, ok := s.latest[report.Event.Target]
	// An older command may finish after a newer scheduled action starts.
	if ok && (report.ScheduledAt.Before(previous.ScheduledAt) ||
		(report.ScheduledAt.Equal(previous.ScheduledAt) && report.ReportedAt.Before(previous.ReportedAt))) {
		return
	}
	if s.latest == nil {
		s.latest = make(map[device.Ref]ExecutionReport)
	}
	s.latest[report.Event.Target] = report
}

// Latest returns a snapshot, including whether this process has observed a report.
func (s *ExecutionStatus) Latest(target device.Ref) (ExecutionReport, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	report, ok := s.latest[target]
	return report, ok
}
