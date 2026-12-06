package device_test

import (
	"strings"
	"testing"

	"lsc-smart-connect-device-manager/internal/device"
)

func TestValidID(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   string
		want bool
	}{
		{"empty", "", false},
		{"single letter", "a", true},
		{"single digit", "0", true},
		{"supported characters", "Desk_2-strip", true},
		{"maximum length", strings.Repeat("a", 64), true},
		{"too long", strings.Repeat("a", 65), false},
		{"leading underscore", "_desk", false},
		{"leading hyphen", "-desk", false},
		{"space", "desk lamp", false},
		{"path separator", "desk/lamp", false},
		{"backslash", `desk\lamp`, false},
		{"unicode", "café", false},
		{"newline", "desk\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := device.ValidID(tc.id); got != tc.want {
				t.Errorf("ValidID(%q) = %t, want %t", tc.id, got, tc.want)
			}
		})
	}
}
