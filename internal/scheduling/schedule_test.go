package scheduling

import (
	"maps"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

func TestSchedulesDueAndReload(t *testing.T) {
	location, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	cfg := Options{Location: location}
	s, err := openTestSchedule(directory, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for id, rule := range map[string]Rule{
		"Desk": {OnMode: "time", OnTime: "02:30", OffTime: "03:00"},
		"desk": {OffTime: "02:30"},
		"NUL":  {OnMode: "time", OnTime: "02:30", OffTime: "02:30"},
	} {
		if err := s.Save(device.Ref{ID: id, Kind: device.Plug}, rule); err != nil {
			t.Fatal(err)
		}
	}
	// On this date 02:30 occurs twice in Amsterdam. A restart between
	// occurrences must preserve the attempts recorded in the first hour.
	first := time.Date(2026, 10, 25, 0, 30, 25, 0, time.UTC)
	want := map[string]bool{"Desk": true, "desk": false, "NUL": false}
	events := s.Due(first)
	if got := eventStates(events); len(events) != len(want) || !maps.Equal(got, want) {
		t.Fatalf("events at %s: got %v, want %v", first.In(location), got, want)
	}
	s, err = openTestSchedule(directory, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if events := s.Due(first.Add(time.Hour)); len(events) != 0 {
		t.Fatalf("repeated minute after restart: got %v", events)
	}
	if got := s.Due(first.Add(90 * time.Minute)); len(got) != 1 || got[0] != (Event{Target: device.Ref{ID: "Desk", Kind: device.Plug}, On: false}) {
		t.Fatalf("03:00 events after restart: got %v", got)
	}
}

func TestSunsetSchedule(t *testing.T) {
	location, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}
	latitude, longitude := 52.3676, 4.9041
	s, err := openTestSchedule(t.TempDir(), Options{Location: location, Latitude: &latitude, Longitude: &longitude})
	if err != nil {
		t.Fatal(err)
	}
	target := device.Ref{ID: "lamp", Kind: device.Plug}
	if err := s.Save(target, Rule{OnMode: "sunset", OffTime: "23:00"}); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 11, 7, 12, 0, 0, 0, location)
	sunset := s.Sunset(day)
	want := time.Date(2026, 11, 7, 17, 0, 0, 0, location)
	if delta := sunset.Sub(want).Abs(); delta > 2*time.Minute {
		t.Fatalf("Amsterdam sunset: got %v, want about %v", sunset, want)
	}
	if got := s.Due(sunset.Add(-time.Minute)); len(got) != 0 {
		t.Fatalf("before sunset: got %v", got)
	}
	if got := s.Due(sunset); len(got) != 1 || got[0] != (Event{Target: target, On: true}) {
		t.Fatalf("sunset events: got %v", got)
	}
	if got := sunsetOn(time.Date(2026, 6, 21, 12, 0, 0, 0, location), 78.22, 15.65); !got.IsZero() {
		t.Fatalf("polar day: got sunset %v", got)
	}
}

func TestPausedScheduleKeepsRules(t *testing.T) {
	directory := t.TempDir()
	cfg := Options{Location: time.UTC}
	s, err := openTestSchedule(directory, cfg)
	if err != nil {
		t.Fatal(err)
	}
	rule := Rule{OnMode: "time", OnTime: "17:00", OffTime: "22:00"}
	target := device.Ref{ID: "lamp", Kind: device.Plug}
	if err := s.Save(target, rule); err != nil {
		t.Fatal(err)
	}
	if !s.Get(target).Enabled() {
		t.Fatal("a schedule without a pause flag must be enabled")
	}
	if err := s.SetPaused(target, true); err != nil {
		t.Fatal(err)
	}
	s, err = openTestSchedule(directory, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Get(target); !got.Paused || got.Rule != rule {
		t.Fatalf("after reload, got %+v, want paused with unchanged rule %+v", got, rule)
	}
	minute := time.Date(2026, 11, 7, 17, 0, 0, 0, time.UTC)
	if got := s.Due(minute); len(got) != 0 {
		t.Fatalf("paused on time: got %v", got)
	}
	rule.OffTime = "23:00"
	if err := s.Save(target, rule); err != nil {
		t.Fatal(err)
	}
	if got := s.Due(minute.Add(6 * time.Hour)); len(got) != 0 {
		t.Fatalf("edited off time while paused: got %v", got)
	}
	if err := s.SetPaused(target, false); err != nil {
		t.Fatal(err)
	}
	if got := s.Due(minute.Add(6 * time.Hour)); len(got) != 1 || got[0] != (Event{Target: target, On: false}) {
		t.Fatalf("resumed off time: got %v", got)
	}
}

func eventStates(events []Event) map[string]bool {
	states := make(map[string]bool, len(events))
	for _, event := range events {
		states[event.Target.ID] = event.On
	}
	return states
}
