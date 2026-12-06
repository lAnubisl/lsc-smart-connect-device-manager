package scheduling

import (
	"errors"
	"sync"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

type testRepository struct {
	entries []Entry
	err     error
}

func (r *testRepository) load() ([]Entry, error) { return r.entries, nil }
func (r *testRepository) save(entry Entry) error { return r.err }

func TestFailedWritesDoNotPublishChanges(t *testing.T) {
	target := device.Ref{ID: "desk", Kind: device.Plug}
	original := Entry{Target: target, Rule: Rule{OnMode: "time", OnTime: "17:00"}}
	failure := errors.New("disk unavailable")
	repo := &testRepository{entries: []Entry{original}, err: failure}
	s, err := openStore(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(target, Rule{OffTime: "22:00"}); !errors.Is(err, failure) {
		t.Fatalf("save error = %v, want %v", err, failure)
	}
	if err := s.SetPaused(target, true); !errors.Is(err, failure) {
		t.Fatalf("pause error = %v, want %v", err, failure)
	}
	now := time.Date(2026, 11, 19, 17, 0, 0, 0, time.UTC)
	if events := s.ClaimDue(now, false).Events; len(events) != 0 {
		t.Fatalf("failed attempt write released commands: %v", events)
	}
	if got := s.Get(target); got != original {
		t.Fatalf("failed writes changed in-memory state: %+v", got)
	}
	// Recovery can claim the same minute because the failed attempt wasn't saved.
	repo.err = nil
	if events := s.ClaimDue(now, false).Events; len(events) != 1 || !events[0].On {
		t.Fatalf("claim after recovery: %v", events)
	}
	if events := s.ClaimDue(now, false).Events; len(events) != 0 {
		t.Fatalf("attempt was claimed again: %v", events)
	}
}

func TestConcurrentDueClaimsOnce(t *testing.T) {
	s, err := openTestSchedule(t.TempDir(), Options{Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	target := device.Ref{ID: "desk", Kind: device.Plug}
	if err := s.Save(target, Rule{OffTime: "17:00"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 19, 17, 0, 0, 0, time.UTC)
	const callers = 16
	results := make(chan []Event, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() { results <- s.Due(now) })
	}
	wg.Wait()
	close(results)
	var events []Event
	for result := range results {
		events = append(events, result...)
	}
	if len(events) != 1 || events[0] != (Event{Target: target, On: false}) {
		t.Fatalf("concurrent calls claimed %v, want exactly one off event", events)
	}
}
