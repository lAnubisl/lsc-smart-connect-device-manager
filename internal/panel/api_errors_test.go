package panel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"lsc-smart-connect-device-manager/internal/deviceapi"
)

func TestTransportDetailsNotRenderedInPowerControls(t *testing.T) {
	upstream := httptest.NewServer(http.NotFoundHandler())
	upstream.Close()
	api, err := deviceapi.New(upstream.URL+"/private-upstream-path", "")
	if err != nil {
		t.Fatal(err)
	}
	handler := (&web{api: api, auth: &authenticator{}}).handler()
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		req := httptest.NewRequest(method, "/lights/strip/power", strings.NewReader("on=true"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		body := res.Body.String()
		if res.Code != http.StatusOK || !strings.Contains(body, "Could not reach the API.") {
			t.Fatalf("%s: response did not retain the public API error: %d, %s", method, res.Code, body)
		}
		if strings.Contains(body, upstream.URL) || strings.Contains(body, "private-upstream-path") {
			t.Fatalf("%s: transport details were exposed in the browser", method)
		}
	}
}
