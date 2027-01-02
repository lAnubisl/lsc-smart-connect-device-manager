package panel

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestWebhookLifecycle(t *testing.T) {
	dir := t.TempDir()
	const host = "192.168.100.253:8081"
	s, err := OpenSensors(dir, host)
	if err != nil {
		t.Fatal(err)
	}
	app := &web{hooks: s, auth: &authenticator{}}
	handler := NewServer("192.168.100.253", 8081, app.handler()).Handler
	post := func(path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://"+host+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	response := post("/sensors", "name=Hall&zone=200&ip=192.168.100.226", "")
	page := html.UnescapeString(response.Body.String())
	match := regexp.MustCompile(`let token = "([^"]+)"`).FindStringSubmatch(page)
	if len(match) != 2 || !strings.Contains(page, "http://"+host+"/presence") {
		t.Fatal("missing personalized script")
	}
	token := match[1]
	app.auth.users = map[string]*panelUser{"user": {}}
	for _, tc := range []struct {
		token, body string
		code        int
		present     bool
	}{
		{"wrong", `{"present":true}`, 401, false},
		{token, `{}`, 400, false},
		{token, `{"present":true}`, 204, true},
		{token, `{"present":false}`, 204, false},
		{token, `{"present":true}`, 204, true},
	} {
		w := post("/presence", tc.body, tc.token)
		if got, ok := s.Present("Hall"); w.Code != tc.code || !ok || got != tc.present {
			t.Fatalf("status %d presence %v", w.Code, got)
		}
	}
	s.signals["Hall"] = signal{time.Now().Add(-46 * time.Second), true}
	if got, _ := s.Present("Hall"); got {
		t.Fatal("expired reading")
	}
	loaded, err := OpenSensors(dir, host)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := loaded.Present("Hall"); got || !ok {
		t.Fatal("restart")
	}
	app.hooks = loaded
	handler = app.handler()
	if post("/presence", `{"present":true}`, token).Code != 204 {
		t.Fatal("lost token after restart")
	}
	if _, err := loaded.register("Hall", registration{}, true); err != nil {
		t.Fatal(err)
	}
	if post("/presence", `{"present":true}`, token).Code != 401 {
		t.Fatal("accepted revoked token")
	}
	r := httptest.NewRequest(http.MethodGet, "/sensors", nil)
	w := httptest.NewRecorder()
	app.manageSensors(w, r.WithContext(context.WithValue(r.Context(), panelUserKey{}, &panelUser{})))
	if w.Code != 403 {
		t.Fatal("non-admin allowed")
	}
}
