package scheduling

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"lsc-smart-connect-device-manager/internal/device"
)

var (
	ErrSunsetUnavailable = errors.New("Set the latitude and longitude in the panel configuration to enable sunset scheduling.")
	ErrDeviceNotFound    = errors.New("The device was not found in the API.")
	ErrSaveFailed        = errors.New("Could not save the schedule to disk.")
	ErrActivationFailed  = errors.New("Could not update the schedule.")
)

// DeviceLister supplies the device collection used to validate schedule targets.
type DeviceLister interface {
	List(context.Context, device.Kind) ([]string, error)
}

// ScheduleStore supplies persisted schedule state to the service.
type ScheduleStore interface {
	Get(device.Ref) Entry
	Save(device.Ref, Rule) error
	SetPaused(device.Ref, bool) error
}

// SunsetAvailability is the configuration capability needed to validate a rule.
type SunsetAvailability interface{ SunsetReady() bool }

// Service manages schedule operations independently of HTTP and presentation.
type Service struct {
	store    ScheduleStore
	calendar SunsetAvailability
	devices  DeviceLister
}

// NewService connects schedule state to the available device collection.
func NewService(store ScheduleStore, calendar SunsetAvailability, devices DeviceLister) *Service {
	return &Service{store: store, calendar: calendar, devices: devices}
}

// Get returns the saved schedule for presentation or inspection.
func (s *Service) Get(target device.Ref) Entry { return s.store.Get(target) }

// Save validates a rule and its target before replacing the saved rule.
func (s *Service) Save(ctx context.Context, target device.Ref, rule Rule) error {
	if err := target.Validate(); err != nil {
		return err
	}
	if err := validateRule(rule, s.calendar.SunsetReady()); err != nil {
		return err
	}
	ids, err := s.devices.List(ctx, target.Kind)
	if err != nil {
		return err
	}
	if !slices.Contains(ids, target.ID) {
		return ErrDeviceNotFound
	}
	if err := s.store.Save(target, rule); err != nil {
		return fmt.Errorf("%w: %w", ErrSaveFailed, err)
	}
	return nil
}

// SetEnabled pauses or resumes a saved rule without changing its actions.
func (s *Service) SetEnabled(target device.Ref, enabled bool) error {
	if err := target.Validate(); err != nil {
		return err
	}
	err := s.store.SetPaused(target, !enabled)
	if err == nil || errors.Is(err, ErrNoSchedule) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrActivationFailed, err)
}

func validateRule(rule Rule, sunsetReady bool) error {
	if err := rule.Validate(); err != nil {
		return err
	}
	if rule.OnMode == OnModeSunset && !sunsetReady {
		return ErrSunsetUnavailable
	}
	return nil
}
