package app

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigPrecedenceAndIndependentFlags(t *testing.T) {
	t.Setenv("PLUG_API_TOKEN", "environment-token")
	dir := t.TempDir()
	path := filepath.Join(dir, "panel.json")
	data := `{"api_url":"http://file.example:8080","api_token":"file-token","port":8082,"schedule_dir":"schedules","timezone":"Europe/Amsterdam"}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig([]string{"-config", path, "-api-url", "http://flag.example:8080", "-port", "8083"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIURL != "http://flag.example:8080" || cfg.Port != 8083 || cfg.APIToken != "environment-token" {
		t.Fatal("explicit flags and environment did not override file configuration")
	}
	if cfg.ScheduleDir != filepath.Join(dir, "schedules") || cfg.location.String() != "Europe/Amsterdam" {
		t.Fatal("schedule path or timezone was not resolved from configuration")
	}

	// A second invocation must not inherit flags visited by the first one.
	cfg, err = loadConfig([]string{"-config", path})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIURL != "http://file.example:8080" || cfg.Port != 8082 {
		t.Fatal("flags leaked between configuration loads")
	}
	cfg, err = loadConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIURL != "http://127.0.0.1:8080" || cfg.Port != 8081 || cfg.ScheduleDir != "plug-web-schedules" {
		t.Fatal("configuration defaults changed between loads")
	}
}

func TestDecodeConfigRequiresSingleSupportedObject(t *testing.T) {
	for _, data := range []string{"", "null", "[]", `{"unknown":true}`, `{} {}`, `{} trailing`, `{"port":"8081"}`} {
		t.Run(data, func(t *testing.T) {
			if _, err := decodeConfig(strings.NewReader(data), defaultConfig()); err == nil {
				t.Fatalf("accepted invalid config %q", data)
			}
		})
	}
	cfg, err := decodeConfig(strings.NewReader(`{"port":8082}`), defaultConfig())
	if err != nil || cfg.Port != 8082 || cfg.APIURL != defaultConfig().APIURL {
		t.Fatalf("decoding lost defaults: %+v, %v", cfg, err)
	}
}

func TestConfigValidation(t *testing.T) {
	value := func(v float64) *float64 { return &v }
	for _, change := range []struct {
		name  string
		apply func(*webConfig)
	}{
		{"low port", func(c *webConfig) { c.Port = 0 }},
		{"high port", func(c *webConfig) { c.Port = 65536 }},
		{"hostname", func(c *webConfig) { c.ListenHost = "localhost" }},
		{"unspecified address", func(c *webConfig) { c.ListenHost = "0.0.0.0" }},
		{"LAN without users", func(c *webConfig) { c.ListenHost = "192.168.1.10" }},
		{"latitude only", func(c *webConfig) { c.Latitude = value(52) }},
		{"longitude only", func(c *webConfig) { c.Longitude = value(5) }},
		{"latitude range", func(c *webConfig) { c.Latitude, c.Longitude = value(91), value(5) }},
		{"longitude range", func(c *webConfig) { c.Latitude, c.Longitude = value(52), value(-181) }},
		{"empty timezone", func(c *webConfig) { c.Timezone = "" }},
	} {
		t.Run(change.name, func(t *testing.T) {
			cfg := defaultConfig()
			change.apply(&cfg)
			if err := validateConfig(cfg); err == nil {
				t.Fatal("accepted invalid config")
			}
		})
	}
}

func TestResolveConfigPathsAndTimezone(t *testing.T) {
	directory := t.TempDir()
	for _, schedulePath := range []string{"", "schedules", filepath.Join(directory, "absolute")} {
		cfg := defaultConfig()
		cfg.ScheduleDir = schedulePath
		cfg.Timezone = "Europe/Amsterdam"
		got, err := resolveConfig(cfg, filepath.Join(directory, "panel.json"))
		if err != nil {
			t.Fatal(err)
		}
		want := schedulePath
		if want == "" {
			want = "plug-web-schedules"
		}
		if !filepath.IsAbs(want) {
			want = filepath.Join(directory, want)
		}
		if got.ScheduleDir != want || got.location.String() != cfg.Timezone {
			t.Fatalf("resolved %+v, want path %s and timezone %s", got, want, cfg.Timezone)
		}
	}
	cfg := defaultConfig()
	cfg.Timezone = "Invalid/Timezone"
	if _, err := resolveConfig(cfg, ""); err == nil {
		t.Fatal("accepted invalid timezone")
	}
}

func TestEmptyEnvironmentTokenOverridesFile(t *testing.T) {
	t.Setenv("PLUG_API_TOKEN", "")
	path := filepath.Join(t.TempDir(), "panel.json")
	if err := os.WriteFile(path, []byte(`{"api_token":"file-token"}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig([]string{"-config", path})
	if err != nil || cfg.APIToken != "" {
		t.Fatalf("empty environment override: token %q, error %v", cfg.APIToken, err)
	}
}

func TestRunReturnsStartupErrors(t *testing.T) {
	if err := Run(t.Context(), []string{"-help"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("help error = %v, want flag.ErrHelp", err)
	}
	if err := Run(t.Context(), []string{"-port", "0"}); err == nil {
		t.Fatal("invalid configuration did not return an error")
	}
	if err := Run(t.Context(), []string{"-config", filepath.Join(t.TempDir(), "missing.json")}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing configuration error = %v, want os.ErrNotExist", err)
	}
}
