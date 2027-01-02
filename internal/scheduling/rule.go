// Package scheduling manages daily device schedules and their persisted attempts.
package scheduling

import (
	"errors"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

// ClockFormat is the format used by fixed daily schedule times.
const ClockFormat = "15:04"

// Turn-on modes retain their values in existing schedule files and forms.
const (
	OnModeNone   = ""
	OnModeTime   = "time"
	OnModeSunset = "sunset"
)

// Rule describes the daily on and off actions for a device.
type Rule struct {
	Sensor          string `json:"sensor,omitempty"`
	RequirePresence bool   `json:"require_presence,omitempty"`
	OnMode          string `json:"on_mode"`
	OnTime          string `json:"on_time,omitempty"`
	OffTime         string `json:"off_time,omitempty"`
}

// HasActions reports whether the rule contains any actions.
func (s Rule) HasActions() bool {
	return s.OnMode != OnModeNone || s.OffTime != ""
}

// Validate checks the turn-on mode and fixed time formats.
func (s Rule) Validate() error {
	if s.RequirePresence {
		if s.Sensor == "" {
			return errors.New("Choose a presence sensor.")
		}
		if s.OnMode == OnModeNone || s.OffTime == "" {
			return errors.New("Presence requires an on time or sunset and an off time.")
		}
	}
	switch s.OnMode {
	case OnModeTime:
		if !validClock(s.OnTime) {
			return errors.New("Enter an on time in HH:MM format.")
		}
	case OnModeNone, OnModeSunset:
		if s.OnTime != "" {
			return errors.New("An on time only applies in fixed-time mode.")
		}
	default:
		return errors.New("Choose a valid turn-on mode.")
	}
	if s.OffTime != "" && !validClock(s.OffTime) {
		return errors.New("Enter an off time in HH:MM format.")
	}
	return nil
}

func validClock(value string) bool {
	parsed, err := time.Parse(ClockFormat, value)
	return err == nil && parsed.Format(ClockFormat) == value
}

// Entry is a saved rule with its device, activation state, and last attempted actions.
// LastOn and LastOff record claims, never API confirmation or device state.
type Entry struct {
	Target device.Ref
	Rule
	Paused  bool
	LastOn  string
	LastOff string
}

// Enabled reports whether this entry has actions and is not paused.
func (s Entry) Enabled() bool {
	return s.HasActions() && !s.Paused
}

// evaluate is pure: it computes the next attempt record and command without
// changing shared state or performing I/O. Off wins when both actions are due.
func evaluate(entry Entry, local time.Time, atSunset bool) (updated Entry, on, due bool) {
	if !entry.Enabled() {
		return entry, false, false
	}
	clock := local.Format(ClockFormat)
	key := local.Format("2006-01-02T15:04") // Repeated DST minutes share a key.
	on = entry.LastOn != key && ((entry.OnMode == OnModeTime && entry.OnTime == clock) || (entry.OnMode == OnModeSunset && atSunset))
	off := entry.LastOff != key && entry.OffTime == clock
	if on {
		entry.LastOn = key
	}
	if off {
		entry.LastOff = key
	}
	return entry, on && !off, on || off
}
