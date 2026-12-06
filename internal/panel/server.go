package panel

import (
	"net"
	"net/http"
	"strconv"
	"time"
)

// NewServer configures the panel HTTP policy and timeouts.
func NewServer(listenHost string, port int, handler http.Handler) *http.Server {
	address := net.JoinHostPort(listenHost, strconv.Itoa(port))
	localhost := net.JoinHostPort("localhost", strconv.Itoa(port))
	return &http.Server{
		Addr: address,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Reject other hostnames, including domains that resolve to loopback.
			if r.Host != address && (listenHost != "127.0.0.1" || r.Host != localhost) {
				http.Error(w, "Invalid host", http.StatusBadRequest)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
			handler.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      130 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}
