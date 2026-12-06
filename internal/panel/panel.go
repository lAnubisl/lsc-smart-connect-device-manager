package panel

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
	"lsc-smart-connect-device-manager/internal/deviceapi"
	"lsc-smart-connect-device-manager/internal/scheduling"
)

func powerPath(target device.Ref) string {
	if target.Kind == device.Plug {
		return "/plugs/" + target.ID + "/relay"
	}
	if target.Kind == device.Light {
		return "/lights/" + target.ID + "/power"
	}
	return ""
}

// deviceAPI is the upstream capability used by panel handlers.
type deviceAPI interface {
	List(context.Context, device.Kind) ([]string, error)
	ReadPower(context.Context, device.Ref) (*bool, error)
	SetPower(context.Context, device.Ref, bool) error
	PlugState(context.Context, string) (deviceapi.PlugState, error)
	PlugSettings(context.Context, string) (deviceapi.PlugSettings, error)
}

// scheduleService is the schedule capability used by panel handlers.
type scheduleService interface {
	Get(device.Ref) scheduling.Entry
	Save(context.Context, device.Ref, scheduling.Rule) error
	SetEnabled(device.Ref, bool) error
}

// scheduleCalendar provides presentation settings separately from schedule edits.
type scheduleCalendar interface {
	Location() *time.Location
	SunsetReady() bool
	Sunset(time.Time) time.Time
}

type executionReader interface {
	Latest(device.Ref) (scheduling.ExecutionReport, bool)
}

type web struct {
	api        deviceAPI
	schedules  scheduleService
	calendar   scheduleCalendar
	auth       *authenticator
	executions executionReader
}

// New constructs the panel using dependencies supplied by the application.
func New(users map[string]UserConfig, api deviceAPI, schedules scheduleService, calendar scheduleCalendar, executions executionReader) (http.Handler, error) {
	auth, err := newAuthenticator(users)
	if err != nil {
		return nil, err
	}
	return (&web{api: api, schedules: schedules, calendar: calendar, auth: auth, executions: executions}).handler(), nil
}

type plugRow struct {
	powerControl
	Schedule scheduleForm
}

type powerControl struct {
	device.Ref
	On      *bool
	Message string
}

func (control powerControl) IsOn() bool {
	return control.On != nil && *control.On
}

func (control powerControl) PowerPath() string {
	return powerPath(control.Ref)
}

func (app *web) handler() http.Handler {
	protected := http.NewServeMux()
	protected.HandleFunc("GET /{$}", app.index)
	protected.HandleFunc("POST /logout", app.auth.logout)
	protected.HandleFunc("GET /plugs/{id}", allowedDevice(device.Plug, app.state))
	protected.HandleFunc("GET /plugs/{id}/info", allowedDevice(device.Plug, app.plugInfo))
	for _, kind := range []device.Kind{device.Plug, device.Light} {
		path := powerPath(device.Ref{ID: "{id}", Kind: kind})
		protected.HandleFunc("GET "+path, allowedDevice(kind, func(w http.ResponseWriter, r *http.Request) {
			target := device.Ref{ID: r.PathValue("id"), Kind: kind}
			render(w, "power-control", app.readPower(r.Context(), target))
		}))
		protected.HandleFunc("POST "+path, allowedDevice(kind, func(w http.ResponseWriter, r *http.Request) {
			app.setPower(w, r, device.Ref{ID: r.PathValue("id"), Kind: kind})
		}))
		path = "POST /" + string(kind) + "/{id}/schedule"
		protected.HandleFunc(path, allowedDevice(kind, func(w http.ResponseWriter, r *http.Request) {
			app.saveSchedule(w, r, device.Ref{ID: r.PathValue("id"), Kind: kind})
		}))
		protected.HandleFunc(path+"/enabled", allowedDevice(kind, func(w http.ResponseWriter, r *http.Request) {
			app.setScheduleEnabled(w, r, device.Ref{ID: r.PathValue("id"), Kind: kind})
		}))
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", app.auth.loginPage)
	mux.HandleFunc("POST /login", app.auth.login)
	mux.HandleFunc("/", app.auth.protect(protected))
	registerAssets(mux)
	return http.NewCrossOriginProtection().Handler(mux)
}

func (app *web) index(w http.ResponseWriter, r *http.Request) {
	var wg sync.WaitGroup
	var lightIDs []string
	var lightErr error
	wg.Go(func() {
		lightIDs, lightErr = app.api.List(r.Context(), device.Light)
	})
	plugIDs, plugErr := app.api.List(r.Context(), device.Plug)
	wg.Wait()

	user := currentUser(r)
	data := struct {
		Plugs    []string
		Lights   []scheduleForm
		User     string
		PlugErr  string
		LightErr string
	}{PlugErr: apiError("list plugs", plugErr), LightErr: apiError("list lights", lightErr)}
	if user != nil {
		data.User = user.name
	}
	for _, id := range plugIDs {
		if user.allows(device.Ref{ID: id, Kind: device.Plug}) {
			data.Plugs = append(data.Plugs, id)
		}
	}
	for _, id := range lightIDs {
		target := device.Ref{ID: id, Kind: device.Light}
		if user.allows(target) {
			data.Lights = append(data.Lights, app.scheduleForm(target))
		}
	}
	render(w, "page", data)
}

func (app *web) state(w http.ResponseWriter, r *http.Request) {
	target := device.Ref{ID: r.PathValue("id"), Kind: device.Plug}
	render(w, "plug", plugRow{
		powerControl: app.readPower(r.Context(), target),
		Schedule:     app.scheduleForm(target),
	})
}

func (app *web) readPower(ctx context.Context, target device.Ref) powerControl {
	control := powerControl{Ref: target}
	on, err := app.api.ReadPower(ctx, target)
	if err != nil {
		control.Message = apiError("read power "+string(target.Kind)+"/"+target.ID, err)
	} else {
		control.On = on
	}
	return control
}

func (app *web) setPower(w http.ResponseWriter, r *http.Request, target device.Ref) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	value := r.PostForm.Get("on")
	if value != "true" && value != "false" {
		http.Error(w, "Expected on=true or on=false", http.StatusBadRequest)
		return
	}
	on := value == "true"
	control := powerControl{Ref: target}
	if err := app.api.SetPower(r.Context(), target, on); err != nil {
		control.Message = fmt.Sprintf("Could not confirm the power change. %s", apiError("set power "+string(target.Kind)+"/"+target.ID, err))
	} else {
		control.On = &on
	}
	render(w, "power-control", control)
}
