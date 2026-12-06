package panel

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"lsc-smart-connect-device-manager/internal/deviceapi"
)

type infoField struct {
	Label string
	Value string
}

type infoSection struct {
	Title      string
	ReceivedAt string
	Error      string
	Fields     []infoField
}

func (app *web) plugInfo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// The two API reads share one deadline within the panel's write timeout.
	ctx, cancel := context.WithTimeout(r.Context(), deviceapi.Timeout)
	defer cancel()
	state, stateErr := app.api.PlugState(ctx, id)
	settings, settingsErr := app.api.PlugSettings(ctx, id)
	location := app.calendar.Location()
	measurements := infoSection{Title: "Status and measurements"}
	if stateErr != nil {
		measurements.Error = apiError("read plug state "+id, stateErr)
	} else {
		measurements.ReceivedAt = infoTime(state.ReceivedAt, location)
		fault := infoValue(state.Fault, "0x%08X")
		if state.Fault != nil && *state.Fault == 0 {
			fault = "None"
		}
		measurements.Fields = []infoField{
			{"Relay", infoSwitch(state.RelayOn)},
			{"Voltage", infoValue(state.VoltageV, "%.1f V")},
			{"Current", infoValue(state.CurrentA, "%.3f A")},
			{"Power", infoValue(state.PowerW, "%.1f W")},
			{"Latest energy report", infoValue(state.EnergyReportWh, "%.3g Wh")},
			{"Fault", fault},
		}
	}
	device := infoSection{Title: "Device settings"}
	if settingsErr != nil {
		device.Error = apiError("read plug settings "+id, settingsErr)
	} else {
		device.ReceivedAt = infoTime(settings.ReceivedAt, location)
		values := settings.Settings
		device.Fields = []infoField{
			{"Countdown", infoValue(values.CountdownSeconds, "%d s")},
			{"Power-on state", infoValue(values.PowerOnState, "%s")},
			{"Indicator mode", infoValue(values.IndicatorMode, "%s")},
			{"Child lock", infoSwitch(values.ChildLock)},
			{"Overcharge protection", infoSwitch(values.OverchargeProtection)},
		}
	}
	render(w, "plug-info", []infoSection{measurements, device})
}

func infoTime(value time.Time, location *time.Location) string {
	if value.IsZero() {
		return ""
	}
	return value.In(location).Format("2006-01-02 15:04:05 MST")
}

func infoValue[T any](value *T, format string) string {
	if value == nil {
		return "—"
	}
	return fmt.Sprintf(format, *value)
}

func infoSwitch(value *bool) string {
	switch {
	case value == nil:
		return "—"
	case *value:
		return "On"
	default:
		return "Off"
	}
}
