package panel

import (
	"net/url"

	"lsc-smart-connect-device-manager/internal/scheduling"
)

// parseScheduleRule translates current and legacy browser forms. Validation is
// owned by the scheduling service, so invalid input can be redisplayed unchanged.
func parseScheduleRule(values url.Values) scheduling.Rule {
	rule := scheduling.Rule{Sensor: values.Get("sensor"), RequirePresence: values.Get("require_presence") == "true", OffTime: values.Get("off_time")}
	onTime := values.Get("on_time")
	switch {
	case values.Has("on_mode"):
		// An open browser tab may still submit the previous schedule form.
		rule.OnMode = values.Get("on_mode")
		if rule.OnMode == scheduling.OnModeTime {
			rule.OnTime = onTime
		}
	case values.Get("at_sunset") == "true":
		rule.OnMode = scheduling.OnModeSunset
	case onTime != "":
		rule.OnMode, rule.OnTime = scheduling.OnModeTime, onTime
	}
	return rule
}
