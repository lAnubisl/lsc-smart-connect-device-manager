package panel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAssetsAvailableBeforeLogin(t *testing.T) {
	auth, err := newAuthenticator(map[string]UserConfig{
		"test": {Password: "test-password"},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := (&web{auth: auth}).handler()
	for _, asset := range []struct{ path, contentType string }{
		{"/panel.css", "text/css; charset=utf-8"},
		{"/panel.js", "text/javascript; charset=utf-8"},
		{"/htmx.min.js", "text/javascript; charset=utf-8"},
		{"/plug-3202087.webp", "image/webp"},
		{"/neon-strip.webp", "image/webp"},
	} {
		t.Run(asset.path, func(t *testing.T) {
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, asset.path, nil))
			if res.Code != http.StatusOK || res.Header().Get("Content-Type") != asset.contentType || res.Body.Len() == 0 {
				t.Fatalf("unauthenticated asset: status %d, content type %q, size %d", res.Code, res.Header().Get("Content-Type"), res.Body.Len())
			}
		})
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/login", nil))
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `<link rel="stylesheet" href="/panel.css">`) {
		t.Fatal("login page did not load the shared stylesheet")
	}
	// Embedding templates and licenses must not make them public HTTP resources.
	for _, path := range []string{"/templates/page.html", "/static/", "/LICENSE.htmx"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/login" {
			t.Errorf("private resource %s escaped authentication: %d", path, res.Code)
		}
	}
}
