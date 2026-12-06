package panel

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
	"lsc-smart-connect-device-manager/internal/deviceapi"
	"lsc-smart-connect-device-manager/internal/scheduling"
)

func TestLightSchedule(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /lights":
			fmt.Fprint(w, `{"lights":["strip"]}`)
		case "PATCH /lights/strip/state":
			var body map[string]*bool
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 || body["on"] == nil {
				t.Errorf("expected a power-only patch, got %v (%v)", body, err)
				http.Error(w, "bad patch", http.StatusBadRequest)
				return
			}
			fmt.Fprintf(w, `{"on":%t,"result":"confirmed"}`, *body["on"])
		default:
			t.Errorf("unexpected API request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	api, err := deviceapi.New(upstream.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	// A legacy plug schedule with the same ID must stay separate from the light.
	if err := os.WriteFile(filepath.Join(directory, "7374726970.json"),
		[]byte(`{"plug_id":"strip","off_time":"17:00","paused":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	calendar, err := scheduling.NewCalendar(scheduling.Options{Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	schedules, err := scheduling.OpenStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	app := &web{api: api, schedules: scheduling.NewService(schedules, calendar, api), calendar: calendar, auth: &authenticator{}}
	handler := app.handler()
	post := func(path string, form url.Values, want string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), want) {
			t.Fatalf("POST %s: got %d, want response containing %q; response: %s", path, res.Code, want, res.Body.String())
		}
	}
	const path = "/lights/strip/schedule"
	post(path, url.Values{"on_time": {"17:00"}, "off_time": {"22:00"}}, `hx-post="/lights/strip/schedule/enabled"`)
	post(path+"/enabled", url.Values{"enabled": {"false"}}, "Paused")

	schedules, err = scheduling.OpenStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	app.schedules = scheduling.NewService(schedules, calendar, api)
	onTime := time.Date(2026, 11, 9, 17, 0, 0, 0, time.UTC)
	if events := scheduling.NewRunner(schedules, calendar, api, nil).Due(onTime); len(events) != 0 {
		t.Fatalf("paused schedules produced events after restart: %v", events)
	}
	post(path+"/enabled", url.Values{"enabled": {"true"}}, "Active")
	target := device.Ref{ID: "strip", Kind: device.Light}
	for _, action := range []struct {
		at time.Time
		on bool
	}{{onTime, true}, {onTime.Add(5 * time.Hour), false}} {
		events := scheduling.NewRunner(schedules, calendar, api, nil).Due(action.at)
		if len(events) != 1 || events[0] != (scheduling.Event{Target: target, On: action.on}) {
			t.Fatalf("events at %v: got %v, want light on=%t", action.at, events, action.on)
		}
		if err := api.SetPower(t.Context(), events[0].Target, events[0].On); err != nil {
			t.Fatal(err)
		}
	}
}
