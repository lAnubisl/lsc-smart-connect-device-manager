package scheduling

import (
	"errors"
	"sync"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

// ErrNoSchedule indicates that activation was changed before a rule was saved.
var ErrNoSchedule = errors.New("Save a schedule before enabling or pausing it.")

type repository interface {
	load() ([]Entry, error)
	save(Entry) error
}

// Store owns synchronization and publishes updates only after persistence succeeds.
type Store struct {
	mu      sync.Mutex
	entries map[device.Ref]Entry
	repo    repository
}

// OpenStore loads the per-device schedule files.
func OpenStore(directory string) (*Store, error) {
	return openStore(jsonRepository{directory: directory})
}

func openStore(repo repository) (*Store, error) {
	entries, err := repo.load()
	if err != nil {
		return nil, err
	}
	s := &Store{entries: make(map[device.Ref]Entry), repo: repo}
	for _, entry := range entries {
		s.entries[entry.Target] = entry
	}
	return s, nil
}

// Get returns a snapshot of a saved schedule.
func (s *Store) Get(target device.Ref) Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entries[target]
}

// Save replaces a rule, preserving activation and attempt records.
func (s *Store) Save(target device.Ref, rule Rule) error {
	if err := target.Validate(); err != nil {
		return err
	}
	if err := rule.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.entries[target]
	entry.Target = target
	entry.Rule = rule
	return s.persist(entry)
}

// SetPaused changes activation without changing the saved rule.
func (s *Store) SetPaused(target device.Ref, paused bool) error {
	if err := target.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.entries[target]
	if !entry.HasActions() {
		return ErrNoSchedule
	}
	if entry.Paused == paused {
		return nil
	}
	entry.Paused = paused
	return s.persist(entry)
}

// ClaimFailure describes an action withheld because persistence failed.
type ClaimFailure struct {
	Event Event
	Err   error
}

// Claims separates commands safe to dispatch from failed persistence attempts.
type Claims struct {
	Events   []Event
	Failures []ClaimFailure
}

// ClaimDue evaluates and persists attempts under the same lock as edits.
func (s *Store) ClaimDue(local time.Time, atSunset bool) Claims {
	s.mu.Lock()
	defer s.mu.Unlock()
	var claims Claims
	for target, entry := range s.entries {
		if entry.RequirePresence {
			continue
		}
		updated, on, due := evaluate(entry, local, atSunset)
		if !due {
			continue
		}
		// Claim under the same lock as edits and other evaluations. A command
		// is released only after its attempt record has reached disk.
		if err := s.persist(updated); err != nil {
			claims.Failures = append(claims.Failures, ClaimFailure{Event: Event{Target: target, On: on}, Err: err})
			continue
		}
		claims.Events = append(claims.Events, Event{Target: target, On: on})
	}
	return claims
}

// persist is called with mu held.
func (s *Store) persist(entry Entry) error {
	if err := s.repo.save(entry); err != nil {
		return err
	}
	s.entries[entry.Target] = entry
	return nil
}
