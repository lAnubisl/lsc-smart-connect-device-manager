package app

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckConfigDoesNotListenContactAPIOrClaimSchedules(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("configuration validation contacted the device API")
	}))
	defer upstream.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	directory := t.TempDir()
	schedules := filepath.Join(directory, "schedules")
	if err := os.Mkdir(schedules, 0700); err != nil {
		t.Fatal(err)
	}
	schedulePath := filepath.Join(schedules, "6465736b.json")
	schedule := []byte(`{"plug_id":"desk","off_time":"` + time.Now().UTC().Format("15:04") + `"}`)
	if err := os.WriteFile(schedulePath, schedule, 0600); err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(map[string]any{
		"api_url": upstream.URL, "port": listener.Addr().(*net.TCPAddr).Port,
		"schedule_dir": schedules, "timezone": "UTC",
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "config.json")
	if err := os.WriteFile(path, config, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Run(t.Context(), []string{"-config", path, "-check-config"}); err != nil {
		t.Fatalf("validation tried to use the occupied port or rejected valid state: %v", err)
	}
	got, err := os.ReadFile(schedulePath)
	if err != nil || string(got) != string(schedule) {
		t.Fatalf("validation modified schedule attempts: %s (%v)", got, err)
	}
}

func TestCheckConfigRejectsInvalidStartupInputs(t *testing.T) {
	for _, tc := range []struct{ name, config, schedule string }{
		{"API URL", `{"api_url":"file:///invalid"}`, ""},
		{"user password", `{"users":{"demo":{"password":""}}}`, ""},
		{"saved rule", `{}`, `{"plug_id":"desk","off_time":"25:00"}`},
		{"saved JSON", `{}`, `invalid`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			directory := t.TempDir()
			path := filepath.Join(directory, "config.json")
			if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.schedule != "" {
				schedules := filepath.Join(directory, "plug-web-schedules")
				if err := os.Mkdir(schedules, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(schedules, "6465736b.json"), []byte(tc.schedule), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := Run(t.Context(), []string{"-config", path, "-check-config"}); err == nil {
				t.Fatal("invalid deployment inputs were accepted")
			}
		})
	}
}

func TestCheckConfigFlagDoesNotLeakAcrossLoads(t *testing.T) {
	cfg, err := loadConfig([]string{"-check-config"})
	if err != nil || !cfg.CheckConfig {
		t.Fatalf("flag not applied: %v", err)
	}
	cfg, err = loadConfig(nil)
	if err != nil || cfg.CheckConfig {
		t.Fatalf("flag leaked to next invocation: %v", err)
	}
}
