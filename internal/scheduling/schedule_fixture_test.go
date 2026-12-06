package scheduling

import "time"

// testSchedule groups shared dependencies for persistence and execution tests.
type testSchedule struct {
	*Store
	*Calendar
}

func openTestSchedule(directory string, options Options) (*testSchedule, error) {
	calendar, err := NewCalendar(options)
	if err != nil {
		return nil, err
	}
	store, err := OpenStore(directory)
	if err != nil {
		return nil, err
	}
	return &testSchedule{Store: store, Calendar: calendar}, nil
}
func (s *testSchedule) Due(now time.Time) []Event {
	return NewRunner(s.Store, s.Calendar, nil, nil).Due(now)
}
