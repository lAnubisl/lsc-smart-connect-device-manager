package panel

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lsc-smart-connect-device-manager/internal/deviceapi"
	"lsc-smart-connect-device-manager/internal/scheduling"
)

func TestPanelUserAccess(t *testing.T) {
	fixture := newPanelUserAccessFixture(t)
	t.Run("authentication", func(t *testing.T) {
		testPanelAuthentication(t, fixture)
	})
	t.Run("home and allowed cards", func(t *testing.T) {
		testPanelHomeAndAllowedCards(t, fixture)
	})
	t.Run("forbidden routes", func(t *testing.T) {
		testPanelForbiddenRoutes(t, fixture)
	})
}

type panelUserAccessFixture struct {
	handler  http.Handler
	apiCalls *atomic.Int32
	cookie   *http.Cookie
	password string
}

func newPanelUserAccessFixture(t *testing.T) *panelUserAccessFixture {
	var apiCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls.Add(1)
		writePanelUpstreamResponse(w, r)
	}))
	t.Cleanup(upstream.Close)
	api, err := deviceapi.New(upstream.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	const password = "demo-test-password"
	auth, err := newAuthenticator(map[string]UserConfig{
		"demo_user": {Password: password, Plugs: []string{"demo_plug"}, Lights: []string{"neon_strip"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	calendar, err := scheduling.NewCalendar(scheduling.Options{Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	store, err := scheduling.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	handler := (&web{api: api, schedules: scheduling.NewService(store, calendar, api), calendar: calendar, auth: auth}).handler()
	fixture := &panelUserAccessFixture{handler: handler, apiCalls: &apiCalls, password: password}
	login := fixture.request("POST", "/login", url.Values{"username": {"demo_user"}, "password": {password}}, nil)
	cookies := login.Result().Cookies()
	if login.Code != 303 || len(cookies) != 1 {
		t.Fatalf("login did not issue the expected session cookie: %d", login.Code)
	}
	fixture.cookie = cookies[0]
	return fixture
}

func writePanelUpstreamResponse(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/plugs" {
		fmt.Fprint(w, `{"plugs":["desk","demo_plug"]}`)
		return
	}
	if r.URL.Path == "/lights" {
		fmt.Fprint(w, `{"lights":["neon_strip","desk_strip","demo_plug"]}`)
		return
	}
	fmt.Fprint(w, `{"relay_on":false}`)
}

func (f *panelUserAccessFixture) request(method, path string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	res := httptest.NewRecorder()
	f.handler.ServeHTTP(res, req)
	return res
}

func testPanelAuthentication(t *testing.T, f *panelUserAccessFixture) {
	if res := f.request("GET", "/", nil, nil); res.Code != 303 || res.Header().Get("Location") != "/login" {
		t.Fatalf("unauthenticated home: %d, location %q", res.Code, res.Header().Get("Location"))
	}
	wrong := f.request("POST", "/login", url.Values{"username": {"demo_user"}, "password": {"wrong-password"}}, nil)
	if wrong.Code != http.StatusUnauthorized || len(wrong.Result().Cookies()) != 0 {
		t.Fatalf("wrong password: got status %d", wrong.Code)
	}
	login := f.request("POST", "/login", url.Values{"username": {"demo_user"}, "password": {f.password}}, nil)
	cookies := login.Result().Cookies()
	if login.Code != 303 || len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("login did not issue the expected session cookie: %d", login.Code)
	}
}

func testPanelHomeAndAllowedCards(t *testing.T, f *panelUserAccessFixture) {
	cookie := f.cookie
	home := f.request("GET", "/", nil, cookie)
	if home.Code != 200 || !strings.Contains(home.Body.String(), `hx-get="/plugs/demo_plug"`) || strings.Contains(home.Body.String(), `hx-get="/plugs/desk"`) {
		t.Fatalf("home did not show the expected plugs (status %d, API calls %d)", home.Code, f.apiCalls.Load())
	}
	if body := home.Body.String(); !strings.Contains(body, `hx-post="/lights/neon_strip/schedule"`) ||
		!strings.Contains(body, `hx-get="/lights/neon_strip/power"`) ||
		strings.Contains(body, `hx-post="/lights/desk_strip/schedule"`) || strings.Contains(body, `hx-post="/lights/demo_plug/schedule"`) {
		t.Fatalf("home did not show the expected LED strips (API calls %d)", f.apiCalls.Load())
	}
}

func testPanelForbiddenRoutes(t *testing.T, f *panelUserAccessFixture) {
	cookie := f.cookie
	for _, route := range []struct{ method, suffix string }{
		{"GET", ""}, {"GET", "/info"}, {"GET", "/relay"},
		{"POST", "/relay"}, {"POST", "/schedule"}, {"POST", "/schedule/enabled"},
	} {
		res := f.request(route.method, "/plugs/desk"+route.suffix, url.Values{"on": {"true"}}, cookie)
		if res.Code != http.StatusNotFound {
			t.Errorf("%s %s: got %d, want 404", route.method, route.suffix, res.Code)
		}
	}
	for _, path := range []string{"/lights/desk_strip/schedule", "/lights/demo_plug/schedule/enabled", "/plugs/neon_strip/schedule"} {
		if res := f.request("POST", path, nil, cookie); res.Code != http.StatusNotFound {
			t.Errorf("POST %s: got %d, want 404", path, res.Code)
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if res := f.request(method, "/lights/demo_plug/power", nil, cookie); res.Code != http.StatusNotFound {
			t.Errorf("%s forbidden LED strip power: got %d, want 404", method, res.Code)
		}
	}
	if got := f.apiCalls.Load(); got != 2 {
		t.Fatalf("forbidden requests reached the API: got %d total calls, want 2", got)
	}
	if res := f.request("GET", "/plugs/demo_plug/relay", nil, cookie); res.Code != 200 {
		t.Fatalf("allowed relay read: got %d", res.Code)
	}
	if res := f.request("GET", "/plugs/demo_plug", nil, cookie); res.Code != 200 ||
		!strings.Contains(res.Body.String(), `hx-post="/plugs/demo_plug/relay"`) {
		t.Fatalf("allowed plug card did not show relay control, got HTTP %d", res.Code)
	}
	if res := f.request("POST", "/logout", nil, cookie); res.Code != 303 {
		t.Fatalf("logout: got %d", res.Code)
	}
	if res := f.request("GET", "/plugs/demo_plug", nil, cookie); res.Code != 303 {
		t.Fatalf("old session after logout: got %d", res.Code)
	}
}
