package panel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/device"
)

type namedAPI struct{ deviceAPI }

func (namedAPI) List(context.Context, device.Kind) ([]string, error) {
	return []string{"desk", "other"}, nil
}
func (namedAPI) ReadPower(context.Context, device.Ref) (*bool, error) { return new(bool), nil }

func TestDeviceNames(t *testing.T) {
	handler := (&web{api: namedAPI{}, auth: &authenticator{}, calendar: calendarFake{}, schedules: &scheduleServiceFake{}, names: DeviceNames{
		Plugs:  map[string]string{"desk": " Coffee & tea ", "other": " "},
		Lights: map[string]string{"desk": "Reading light"},
	}}).handler()
	for path, wants := range map[string][]string{
		"/":            {"<h2>Coffee &amp; tea</h2>", "<h2>Reading light</h2>", "<h2>other</h2>", "/plugs/desk", "/lights/desk/power"},
		"/plugs/desk":  {"<h2>Coffee &amp; tea</h2>", "/plugs/desk/relay"},
		"/plugs/other": {"<h2>other</h2>"},
	} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest("GET", path, nil))
		for _, want := range wants {
			if !strings.Contains(res.Body.String(), want) {
				t.Errorf("%s missing %q", path, want)
			}
		}
	}
}

func TestAdminRename(t *testing.T) {
	dir := t.TempDir()
	users := map[string]UserConfig{
		"owner":  {Admin: true, Password: "test", Plugs: []string{"desk"}, Lights: []string{"desk"}},
		"viewer": {Password: "test", Plugs: []string{"desk"}},
	}
	auth, err := newAuthenticator(users)
	if err != nil {
		t.Fatal(err)
	}
	for name, user := range auth.users {
		auth.sessions[name] = panelSession{user, time.Now().Add(time.Hour)}
	}
	app := &web{auth: auth, api: namedAPI{}, calendar: calendarFake{}, schedules: &scheduleServiceFake{}, names: DeviceNames{Plugs: map[string]string{"desk": "Default"}}}
	reload := func() {
		store, err := openNames(dir)
		if err != nil {
			t.Fatal(err)
		}
		app.overrides = store
	}
	reload()
	handler := app.handler()
	request := func(user, path, body string, status int) string {
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: user})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d want %d", user, path, w.Code, status)
		}
		return w.Body.String()
	}
	const path = "/plugs/desk/name"
	request("viewer", path, "name=Bad", 403)
	request("owner", "/plugs/other/name", "name=Bad", 404)
	request("owner", path, "name="+strings.Repeat("x", 65), 400)
	request("owner", path, "name=Desk+fan", 303)
	request("owner", "/lights/desk/name", "name=Desk+lamp", 303)
	reload()
	viewer := request("viewer", "/plugs/desk", "", 200)
	if !strings.Contains(viewer, "<h2>Desk fan</h2>") || strings.Contains(viewer, "Rename") {
		t.Fatal("viewer name or permissions")
	}
	lights := request("owner", "/", "", 200)
	plugs := request("owner", "/plugs/desk", "", 200)
	for html, previous := range map[string]string{lights: "schedule-toggle", plugs: "info-toggle"} {
		pos := strings.Index(html, "rename-toggle card-toggle")
		if strings.Index(html, previous) < 0 || pos < strings.Index(html, previous) || strings.Contains(html, ">Rename</summary>") {
			t.Fatalf("expected rename icon after %s", previous)
		}
	}
	if !strings.Contains(lights, "<h2>Desk lamp</h2>") || !strings.Contains(plugs, path) {
		t.Fatal("admin controls or light name")
	}
	request("owner", path, "name=Desk+fan&reset=yes", 303)
	reload()
	if !strings.Contains(request("owner", "/plugs/desk", "", 200), "<h2>Default</h2>") {
		t.Fatal("default not restored")
	}
	app.auth.users = nil
	request("", path, "name=Bad", 403)
}
