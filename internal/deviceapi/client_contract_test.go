package deviceapi_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"lsc-smart-connect-device-manager/internal/device"
	"lsc-smart-connect-device-manager/internal/deviceapi"
)

func TestSetPowerConfirmation(t *testing.T) {
	for _, kind := range []device.Kind{device.Plug, device.Light} {
		testPowerConfirmationKind(t, kind)
	}
}

type powerConfirmationCase struct {
	name, response string
	wantErr        bool
}

func testPowerConfirmationKind(t *testing.T, kind device.Kind) {
	field, method, path := "relay_on", http.MethodPut, "/plugs/desk/relay"
	if kind == device.Light {
		field, method, path = "on", http.MethodPatch, "/lights/desk/state"
	}
	cases := []powerConfirmationCase{
		{"confirmed", fmt.Sprintf(`{"%s":true,"result":"confirmed"}`, field), false},
		{"wrong state", fmt.Sprintf(`{"%s":false,"result":"confirmed"}`, field), true},
		{"missing state", `{"result":"confirmed"}`, true},
		{"unconfirmed", fmt.Sprintf(`{"%s":true,"result":"pending"}`, field), true},
	}
	for _, tc := range cases {
		t.Run(string(kind)+"/"+tc.name, func(t *testing.T) {
			testPowerConfirmationCase(t, kind, method, path, tc)
		})
	}
}

func testPowerConfirmationCase(t *testing.T, kind device.Kind, method, path string, tc powerConfirmationCase) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != `{"on":true}` || r.Method != method || r.URL.Path != path {
			t.Errorf("unexpected power request: %s %s, body %q, error %v", r.Method, r.URL.Path, body, err)
		}
		fmt.Fprint(w, tc.response)
	}))
	defer server.Close()
	client, err := deviceapi.New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	err = client.SetPower(t.Context(), device.Ref{ID: "desk", Kind: kind}, true)
	if (err != nil) != tc.wantErr {
		t.Fatalf("SetPower error = %v, want error %t", err, tc.wantErr)
	}
}

func TestListCompatibilityAndValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lights":
			http.NotFound(w, r)
		case "/plugs":
			fmt.Fprint(w, `{"plugs":["../invalid"]}`)
		default:
			t.Errorf("unexpected list path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := deviceapi.New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if ids, err := client.List(t.Context(), device.Light); err != nil || len(ids) != 0 {
		t.Fatalf("missing lights endpoint: IDs %v, error %v", ids, err)
	}
	if ids, err := client.List(t.Context(), device.Plug); err == nil || len(ids) != 0 {
		t.Fatalf("invalid plug IDs: IDs %v, error %v", ids, err)
	}
}

func TestInvalidTargetsDoNotReachAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid target reached API: %s", r.URL.Path)
	}))
	defer server.Close()
	client, err := deviceapi.New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.List(t.Context(), "unknown"); err == nil {
		t.Fatal("accepted unknown collection")
	}
	for _, target := range []device.Ref{{ID: "desk", Kind: "unknown"}, {ID: "../desk", Kind: device.Light}} {
		if _, err := client.ReadPower(t.Context(), target); err == nil {
			t.Fatal("accepted invalid read target")
		}
		if err := client.SetPower(t.Context(), target, true); err == nil {
			t.Fatal("accepted invalid write target")
		}
	}
	if _, err := client.PlugState(t.Context(), "../desk"); err == nil {
		t.Fatal("accepted invalid plug ID")
	}
	if _, err := client.PlugSettings(t.Context(), "../desk"); err == nil {
		t.Fatal("accepted invalid plug ID")
	}
}
