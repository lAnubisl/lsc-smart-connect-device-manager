package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestShellyZone(t *testing.T) {
	for _, test := range []struct {
		body          string
		want, invalid bool
	}{
		{`{"id":200,"value":true}`, true, false},
		{`{"id":200,"value":false}`, false, false},
		{`{"id":200}`, false, true},
		{`{"id":201,"value":true}`, false, true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.RequestURI != "/rpc/PresenceZone.GetStatus?id=200" {
				t.Errorf("path %s", r.RequestURI)
			}
			fmt.Fprint(w, test.body)
		}))
		got, err := (shellySensor{URL: server.URL}).present(t.Context())
		server.Close()
		if got != test.want || (err != nil) != test.invalid {
			t.Errorf("%s: %v %v", test.body, got, err)
		}
	}
}
