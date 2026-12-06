package panel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServerHostPolicyAndHeaders(t *testing.T) {
	for _, tc := range []struct {
		listen, host string
		allowed      bool
	}{
		{"127.0.0.1", "127.0.0.1:8081", true},
		{"127.0.0.1", "localhost:8081", true},
		{"127.0.0.1", "attacker.example:8081", false},
		{"127.0.0.1", "127.0.0.1:8082", false},
		{"192.168.1.10", "192.168.1.10:8081", true},
		{"192.168.1.10", "localhost:8081", false},
		{"::1", "[::1]:8081", true},
	} {
		t.Run(tc.listen+"/"+tc.host, func(t *testing.T) {
			called := false
			server := NewServer(tc.listen, 8081, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/", nil)
			res := httptest.NewRecorder()
			server.Handler.ServeHTTP(res, req)
			if called != tc.allowed {
				t.Fatalf("handler called = %t, want %t", called, tc.allowed)
			}
			if !tc.allowed {
				if res.Code != http.StatusBadRequest {
					t.Fatalf("rejected host status = %d", res.Code)
				}
				return
			}
			if res.Code != http.StatusNoContent || res.Header().Get("Cache-Control") != "no-store" ||
				res.Header().Get("X-Content-Type-Options") != "nosniff" ||
				!strings.Contains(res.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
				t.Fatalf("response policy changed: status %d, headers %v", res.Code, res.Header())
			}
		})
	}
}
