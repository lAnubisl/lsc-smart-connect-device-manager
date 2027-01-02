package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/netip"
	"slices"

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
	address := cfg.PresenceListen
	if address == "" && !netip.MustParseAddr(cfg.ListenHost).IsLoopback() {
		address = netip.AddrPortFrom(netip.MustParseAddr(cfg.ListenHost), uint16(cfg.Port)).String()
	}
	hooks, err := panel.OpenSensors(cfg.ScheduleDir, address)
	if err != nil {
		return fmt.Errorf("load sensors: %w", err)
	}
	for name := range cfg.Sensors {
		if _, ok := hooks.Present(name); ok {
			return fmt.Errorf("duplicate presence sensor %q", name)
		}
	}
	runner.ConfigurePresence(store, api, func(ctx context.Context, name string) (bool, error) {
		if present, ok := hooks.Present(name); ok {
			return present, nil
		}
		sensor, ok := cfg.Sensors[name]
		if !ok {
			return false, fmt.Errorf("unknown presence sensor %q", name)
		}
		return sensor.present(ctx)
	}, hooks.Changes())
	handler, err := panel.New(cfg.Users, cfg.DeviceNames, cfg.ScheduleDir, api, service, calendar, status, hooks, slices.Sorted(maps.Keys(cfg.Sensors))...)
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
	if cfg.PresenceListen == "" || cfg.PresenceListen == server.Addr {
		return serve(ctx, server, listener, runner.Run)
	}
	addr := netip.MustParseAddrPort(cfg.PresenceListen)
	webhook := panel.NewServer(addr.Addr().String(), int(addr.Port()), hooks.Handler())
	incoming, err := net.Listen("tcp", webhook.Addr)
	if err != nil {
		listener.Close()
		return fmt.Errorf("presence listener: %w", err)
	}
	log.Printf("presence webhook: http://%s/presence", webhook.Addr)
	shared, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		err := serve(shared, webhook, incoming, func(ctx context.Context) { <-ctx.Done() })
		cancel()
		done <- err
	}()
	err = serve(shared, server, listener, runner.Run)
	cancel()
	return errors.Join(err, <-done)
}
