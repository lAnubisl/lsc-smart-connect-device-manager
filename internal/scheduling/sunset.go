package scheduling

import (
	"math"
	"time"
)

const radians = math.Pi / 180

// sunsetOn returns the apparent sunset on the given local calendar date.
// It uses the NOAA solar calculator equations and no external clock or API.
func sunsetOn(date time.Time, latitude, longitude float64) time.Time {
	year, month, day := date.Date()
	utcDate := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	latitude *= radians
	// A sunset on this local date can fall on an adjacent UTC date.
	for offset := -1; offset <= 1; offset++ {
		base := utcDate.AddDate(0, 0, offset)
		minutes := 1080 - 4*longitude // Start near 18:00 solar time.
		for range 3 {
			julianDay := 2440587.5 + float64(base.Unix())/86400 + minutes/1440
			equation, declination := solarPosition(julianDay)
			cosHour := (math.Cos(90.833*radians) - math.Sin(latitude)*math.Sin(declination)) /
				(math.Cos(latitude) * math.Cos(declination))
			if cosHour <= -1 || cosHour >= 1 {
				minutes = math.NaN() // No sunset at this latitude on this date.
				break
			}
			minutes = 720 - 4*longitude - equation + 4*math.Acos(cosHour)/radians
		}
		if math.IsNaN(minutes) {
			continue
		}
		event := base.Add(time.Duration(minutes * float64(time.Minute))).In(date.Location())
		if y, m, d := event.Date(); y == year && m == month && d == day {
			return event
		}
	}
	return time.Time{}
}

// solarPosition returns the equation of time in minutes and declination in radians.
// https://gml.noaa.gov/grad/solcalc/calcdetails.html
func solarPosition(julianDay float64) (equation, declination float64) {
	centuries := (julianDay - 2451545) / 36525
	longitude := math.Mod(280.46646+centuries*(36000.76983+centuries*0.0003032), 360) * radians
	anomaly := (357.52911 + centuries*(35999.05029-0.0001537*centuries)) * radians
	eccentricity := 0.016708634 - centuries*(0.000042037+0.0000001267*centuries)
	center := math.Sin(anomaly)*(1.914602-centuries*(0.004817+0.000014*centuries)) +
		math.Sin(2*anomaly)*(0.019993-0.000101*centuries) + math.Sin(3*anomaly)*0.000289
	omega := (125.04 - 1934.136*centuries) * radians
	apparentLongitude := longitude + (center-0.00569-0.00478*math.Sin(omega))*radians
	obliquity := (23 + (26+(21.448-centuries*(46.815+centuries*(0.00059-0.001813*centuries)))/60)/60 +
		0.00256*math.Cos(omega)) * radians
	y := math.Pow(math.Tan(obliquity/2), 2)
	equation = 4 / radians * (y*math.Sin(2*longitude) - 2*eccentricity*math.Sin(anomaly) +
		4*eccentricity*y*math.Sin(anomaly)*math.Cos(2*longitude) -
		y*y*math.Sin(4*longitude)/2 - 1.25*eccentricity*eccentricity*math.Sin(2*anomaly))
	return equation, math.Asin(math.Sin(obliquity) * math.Sin(apparentLongitude))
}
