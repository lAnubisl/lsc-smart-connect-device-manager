package panel

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
	"lsc-smart-connect-device-manager/internal/deviceapi"
	"lsc-smart-connect-device-manager/internal/scheduling"
)

type scheduleForm struct {
	Sensors []string
	device.Ref
	Heading heading
	scheduling.Rule
	LastExecution string
	Timezone      string
	Sunset        string
	SunsetReady   bool
	HasSchedule   bool
	Complete      bool
	Enabled       bool
	Error         string
	Saved         bool
	UpdateIcon    bool
}

func (form scheduleForm) PowerPath() string {
	return powerPath(form.Ref)
}

// DOMID identifies a device across all collections on the page.
func (form scheduleForm) DOMID() string {
	return string(form.Kind) + "-" + form.ID
}

func (app *web) scheduleForm(target device.Ref) scheduleForm {
	stored := app.schedules.Get(target)
	form := scheduleForm{
		Sensors: app.sensorNames(), LastExecution: app.lastExecution(target),
		Ref: target, Rule: stored.Rule, Timezone: app.calendar.Location().String(),
		SunsetReady: app.calendar.SunsetReady(),
		HasSchedule: stored.HasActions(),
		Complete:    stored.OnMode != scheduling.OnModeNone && stored.OffTime != "",
		Enabled:     stored.Enabled(),
	}
	if sunset := app.calendar.Sunset(time.Now()); !sunset.IsZero() {
		form.Sunset = sunset.Format(scheduling.ClockFormat)
	}
	return form
}

func (app *web) saveSchedule(w http.ResponseWriter, r *http.Request, target device.Ref) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	rule := parseScheduleRule(r.PostForm)
	form := app.scheduleForm(target)
	form.Rule = rule
	var err error
	if rule.Sensor != "" && !slices.Contains(form.Sensors, rule.Sensor) {
		err = errors.New("Choose a configured presence sensor.")
	} else {
		err = app.schedules.Save(r.Context(), target, rule)
	}
	form.Error = scheduleError(target, err)
	if form.Error == "" {
		form = app.scheduleForm(target)
		form.Saved = true
	}
	render(w, "schedule", form)
}

func (app *web) setScheduleEnabled(w http.ResponseWriter, r *http.Request, target device.Ref) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	value := r.PostForm.Get("enabled")
	if value != "true" && value != "false" {
		http.Error(w, "Expected enabled=true or enabled=false", http.StatusBadRequest)
		return
	}
	err := app.schedules.SetEnabled(target, value == "true")
	form := app.scheduleForm(target)
	form.UpdateIcon = true
	form.Error = scheduleError(target, err)
	render(w, "schedule-activation-response", form)
}

func scheduleError(target device.Ref, err error) string {
	if err == nil {
		return ""
	}
	for _, failure := range []error{scheduling.ErrSaveFailed, scheduling.ErrActivationFailed} {
		if errors.Is(err, failure) {
			log.Printf("plug-web: schedule operation for %s/%s: %v", target.Kind, target.ID, err)
			return failure.Error()
		}
	}
	var requestErr *deviceapi.RequestError
	if errors.As(err, &requestErr) {
		return apiError("save schedule "+string(target.Kind)+"/"+target.ID, err)
	}
	return err.Error()
}

func (app *web) lastExecution(target device.Ref) string {
	if app.executions == nil {
		return ""
	}
	report, ok := app.executions.Latest(target)
	if !ok {
		return ""
	}
	messages := map[scheduling.ExecutionStage]string{
		scheduling.PersistenceFailed: "Attempt could not be saved; no command sent.",
		scheduling.AttemptRecorded:   "Attempt recorded; confirmation pending.",
		scheduling.CommandConfirmed:  "Power change confirmed by the API.",
		scheduling.CommandFailed:     "Power change could not be confirmed.",
	}
	action := "off"
	if report.Event.On {
		action = "on"
	}
	return fmt.Sprintf("Last scheduled turn-%s at %s: %s", action, report.ScheduledAt.In(app.calendar.Location()).Format("2006-01-02 15:04 MST"), messages[report.Stage])
}
