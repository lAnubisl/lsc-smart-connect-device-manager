package panel

import (
	"net/url"
	"testing"

	"lsc-smart-connect-device-manager/internal/scheduling"
)

func TestParseScheduleRule(t *testing.T) {
	for _, tc := range []struct {
		name, encoded string
		want          scheduling.Rule
	}{
		{"clear", "", scheduling.Rule{}},
		{"fixed time", "on_time=17:00&off_time=22:00", scheduling.Rule{OnMode: scheduling.OnModeTime, OnTime: "17:00", OffTime: "22:00"}},
		{"on only", "on_time=17:00", scheduling.Rule{OnMode: scheduling.OnModeTime, OnTime: "17:00"}},
		{"off only", "off_time=22:00", scheduling.Rule{OffTime: "22:00"}},
		{"sunset", "at_sunset=true&off_time=22:00", scheduling.Rule{OnMode: scheduling.OnModeSunset, OffTime: "22:00"}},
		{"sunset clears fixed time", "at_sunset=true&on_time=17:00", scheduling.Rule{OnMode: scheduling.OnModeSunset}},
		{"unchecked sunset", "at_sunset=false&on_time=17:00", scheduling.Rule{OnMode: scheduling.OnModeTime, OnTime: "17:00"}},
		{"legacy fixed time", "on_mode=time&on_time=17:00&at_sunset=true", scheduling.Rule{OnMode: scheduling.OnModeTime, OnTime: "17:00"}},
		{"legacy sunset", "on_mode=sunset&on_time=17:00", scheduling.Rule{OnMode: scheduling.OnModeSunset}},
		{"legacy clear", "on_mode=&on_time=17:00&at_sunset=true&off_time=22:00", scheduling.Rule{OffTime: "22:00"}},
		{"invalid legacy mode", "on_mode=other&on_time=17:00", scheduling.Rule{OnMode: "other"}},
		{"invalid time preserved", "on_time=25:00", scheduling.Rule{OnMode: scheduling.OnModeTime, OnTime: "25:00"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values, err := url.ParseQuery(tc.encoded)
			if err != nil {
				t.Fatal(err)
			}
			before := values.Encode()
			if got := parseScheduleRule(values); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
			if values.Encode() != before {
				t.Fatal("parsing changed submitted form values")
			}
		})
	}
}
