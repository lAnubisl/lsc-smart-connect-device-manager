package app

import (
	"context"
	"fmt"
	"log"
	"net"

	"lsc-smart-connect-device-manager/internal/deviceapi"
	"lsc-smart-connect-device-manager/internal/panel"
	"lsc-smart-connect-device-manager/internal/scheduling"
)

// Run starts the web panel and scheduler using the supplied command-line arguments.
// It blocks while serving, shuts down when ctx is canceled, and returns
// configuration, startup, server, or shutdown errors.
func Run(ctx context.Context, args []string) error {
	cfg, err := loadConfig(args)
	if err != nil {
		return err
	}
	api, err := deviceapi.New(cfg.APIURL, cfg.APIToken)
	if err != nil {
		return err
	}
	calendar, err := scheduling.NewCalendar(scheduling.Options{Location: cfg.location, Latitude: cfg.Latitude, Longitude: cfg.Longitude})
	if err != nil {
		return err
	}

	store, err := scheduling.OpenStore(cfg.ScheduleDir)
	if err != nil {
		return fmt.Errorf("load schedules: %w", err)
	}
	service := scheduling.NewService(store, calendar, api)
	status := &scheduling.ExecutionStatus{}
	runner := scheduling.NewRunner(store, calendar, api, scheduleReporter{status: status})
	handler, err := panel.New(cfg.Users, cfg.DeviceNames, cfg.ScheduleDir, api, service, calendar, status)
	if err != nil {
		return err
	}
	if cfg.CheckConfig {
		return nil
	}
	server := panel.NewServer(cfg.ListenHost, cfg.Port, handler)
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return err
	}
	log.Printf("plug-web: http://%s", server.Addr)
	return serve(ctx, server, listener, runner.Run)
}
