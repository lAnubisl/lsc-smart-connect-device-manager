package app

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"lsc-smart-connect-device-manager/internal/panel"
	"net/netip"
	"os"
	"path/filepath"
	"time"
	// Embed the IANA timezone database for timezone lookups without OS tzdata.
	_ "time/tzdata"
)

type webConfig struct {
	PresenceListen string                      `json:"presence_listen"`
	Sensors        map[string]shellySensor     `json:"presence_sensors"`
	DeviceNames    panel.DeviceNames           `json:"device_names"`
	APIURL         string                      `json:"api_url"`
	APIToken       string                      `json:"api_token"`
	ListenHost     string                      `json:"listen_host"`
	Users          map[string]panel.UserConfig `json:"users"`
	Port           int                         `json:"port"`
	Timezone       string                      `json:"timezone"`
	Latitude       *float64                    `json:"latitude"`
	Longitude      *float64                    `json:"longitude"`
	ScheduleDir    string                      `json:"schedule_dir"`
	CheckConfig    bool                        `json:"-"`

	location *time.Location
}

func defaultConfig() webConfig {
	return webConfig{APIURL: "http://127.0.0.1:8080", ListenHost: "127.0.0.1", Port: 8081, Timezone: "Local"}
}

func loadConfig(args []string) (webConfig, error) {
	cfg := defaultConfig()
	flags := flag.NewFlagSet("plug-web", flag.ContinueOnError)
	path := flags.String("config", "", "Path to the panel JSON configuration")
	apiURL := flags.String("api-url", cfg.APIURL, "Plug API base URL")
	port := flags.Int("port", cfg.Port, "Local web panel port")
	checkConfig := flags.Bool("check-config", false, "Validate configuration and saved schedules, then exit without starting services")
	if err := flags.Parse(args); err != nil {
		return webConfig{}, err
	}

	if *path != "" {
		file, err := os.Open(*path)
		if err != nil {
			return webConfig{}, err
		}
		defer file.Close()
		cfg, err = decodeConfig(file, cfg)
		if err != nil {
			return webConfig{}, err
		}
	}

	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "api-url":
			cfg.APIURL = *apiURL
		case "port":
			cfg.Port = *port
		}
	})
	if token, ok := os.LookupEnv("PLUG_API_TOKEN"); ok {
		cfg.APIToken = token
	}
	cfg.CheckConfig = *checkConfig
	if err := validateConfig(cfg); err != nil {
		return webConfig{}, err
	}
	return resolveConfig(cfg, *path)
}

// decodeConfig overlays a single strict JSON object on the supplied defaults.
func decodeConfig(reader io.Reader, defaults webConfig) (webConfig, error) {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	config := &defaults
	if err := decoder.Decode(&config); err != nil || config == nil || decoder.Decode(&struct{}{}) != io.EOF {
		return webConfig{}, errors.New("invalid panel configuration; expected a single JSON object with supported fields")
	}
	return *config, nil
}

func validateConfig(cfg webConfig) error {
	if cfg.PresenceListen != "" {
		addr, err := netip.ParseAddrPort(cfg.PresenceListen)
		if err != nil || addr.Port() == 0 || !addr.Addr().IsPrivate() {
			return errors.New("presence_listen requires a private LAN IP and port")
		}
	}
	for name, sensor := range cfg.Sensors {
		if !sensor.valid(name) {
			return errors.New("invalid presence_sensors name, URL or zone")
		}
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	listenIP, err := netip.ParseAddr(cfg.ListenHost)
	if err != nil || listenIP.IsUnspecified() {
		return errors.New("listen_host must be a specific IP address")
	}
	if !listenIP.IsLoopback() && len(cfg.Users) == 0 {
		return errors.New("at least one panel user is required when listening outside loopback")
	}
	if (cfg.Latitude == nil) != (cfg.Longitude == nil) {
		return errors.New("latitude and longitude must be set together")
	}
	if cfg.Latitude != nil && (*cfg.Latitude < -90 || *cfg.Latitude > 90 || *cfg.Longitude < -180 || *cfg.Longitude > 180) {
		return errors.New("latitude must be in [-90, 90] and longitude in [-180, 180]")
	}
	if cfg.Timezone == "" {
		return errors.New("timezone must be an IANA time zone or Local")
	}
	return nil
}

// resolveConfig derives runtime settings without changing configuration precedence.
func resolveConfig(cfg webConfig, configPath string) (webConfig, error) {
	location, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return webConfig{}, err
	}
	cfg.location = location
	if cfg.ScheduleDir == "" {
		cfg.ScheduleDir = "plug-web-schedules"
	}
	if !filepath.IsAbs(cfg.ScheduleDir) {
		cfg.ScheduleDir = filepath.Join(filepath.Dir(configPath), cfg.ScheduleDir)
	}
	return cfg, nil
}
