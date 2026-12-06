package scheduling

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

func TestCalendarRejectsInvalidOptions(t *testing.T) {
	value := func(v float64) *float64 { return &v }
	for _, options := range []Options{
		{}, {Location: time.UTC, Latitude: value(52)},
		{Location: time.UTC, Longitude: value(5)},
		{Location: time.UTC, Latitude: value(91), Longitude: value(5)},
		{Location: time.UTC, Latitude: value(52), Longitude: value(181)},
		{Location: time.UTC, Latitude: value(math.NaN()), Longitude: value(5)},
		{Location: time.UTC, Latitude: value(52), Longitude: value(math.Inf(1))},
	} {
		if _, err := NewCalendar(options); err == nil {
			t.Errorf("accepted invalid options: %+v", options)
		}
	}
}

func TestStoreValidatesBeforeWriting(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "schedules")
	s, err := openTestSchedule(directory, Options{Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		target device.Ref
		rule   Rule
	}{
		{device.Ref{ID: "desk", Kind: "unknown"}, Rule{OffTime: "22:00"}},
		{device.Ref{ID: "../desk", Kind: device.Plug}, Rule{OffTime: "22:00"}},
		{device.Ref{ID: "desk", Kind: device.Plug}, Rule{OffTime: "25:00"}},
	} {
		if err := s.Save(tc.target, tc.rule); err == nil {
			t.Errorf("accepted %+v", tc)
		}
	}
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatalf("invalid writes created schedule storage: %v", err)
	}
	if err := s.SetPaused(device.Ref{ID: "desk", Kind: "unknown"}, false); err == nil {
		t.Fatal("accepted unknown device kind")
	}
}

func TestCalendarCopiesCoordinates(t *testing.T) {
	lat, lon := 52.0, 5.0
	s, err := openTestSchedule(t.TempDir(), Options{Location: time.UTC, Latitude: &lat, Longitude: &lon})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	want := s.Sunset(now)
	lat, lon = 0, 0
	if !s.Sunset(now).Equal(want) {
		t.Fatal("caller changed validated coordinates")
	}
}
