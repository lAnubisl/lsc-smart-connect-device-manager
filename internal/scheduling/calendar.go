package scheduling

import (
	"errors"
	"math"
	"time"
)

// Options supplies the timezone and optional coordinates for sunset scheduling.
// Location must be non-nil; latitude and longitude must be provided together.
type Options struct {
	Location  *time.Location
	Latitude  *float64
	Longitude *float64
}

// Validate checks the settings required for local-time and sunset evaluation.
func (o Options) Validate() error {
	if o.Location == nil {
		return errors.New("schedule location must be provided")
	}
	if (o.Latitude == nil) != (o.Longitude == nil) {
		return errors.New("latitude and longitude must be set together")
	}
	if o.Latitude != nil {
		lat, lon := *o.Latitude, *o.Longitude
		if math.IsNaN(lat) || math.IsNaN(lon) || math.IsInf(lat, 0) || math.IsInf(lon, 0) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			return errors.New("latitude must be in [-90, 90] and longitude in [-180, 180]")
		}
	}
	return nil
}

// Calendar supplies validated, immutable local-time and sunset settings.
type Calendar struct{ options Options }

// NewCalendar validates settings and copies coordinates owned by the caller.
func NewCalendar(options Options) (*Calendar, error) {
	if err := options.Validate(); err != nil {
		return nil, err
	}
	if options.Latitude != nil {
		lat, lon := *options.Latitude, *options.Longitude
		options.Latitude, options.Longitude = &lat, &lon
	}
	return &Calendar{options: options}, nil
}

// Location returns the timezone used by daily schedules.
func (c *Calendar) Location() *time.Location { return c.options.Location }

// SunsetReady reports whether coordinates are configured.
func (c *Calendar) SunsetReady() bool { return c.options.Latitude != nil }

// Sunset returns sunset on now's local date, or zero when unavailable.
func (c *Calendar) Sunset(now time.Time) time.Time {
	if !c.SunsetReady() {
		return time.Time{}
	}
	return sunsetOn(now.In(c.options.Location), *c.options.Latitude, *c.options.Longitude)
}
