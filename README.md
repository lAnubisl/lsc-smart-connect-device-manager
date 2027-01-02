# LSC Smart Connect Device Manager

A standalone Go service containing the web UI and daily schedule manager for LSC
smart plugs and LED strips. It communicates with the separate
device HTTP API (`lsc-smart-connect-power-plug-http-api`) over HTTP.
The browser talks only to this manager; Tuya LAN communication and device Local
Keys stay in the device API. The UI assets are embedded in the executable.

API requests that return HTTP 502 are retried up to two times, waiting 1 second
before the first retry and 2 seconds before the second. Cancellation or an
existing request deadline stops retries. Each API operation has a total budget of
125 seconds across all attempts and retry delays; an earlier caller deadline
still takes precedence. Request failures retain their underlying causes for
server diagnostics while browser messages omit transport and decoding details.

## Build and run

Requires Go 1.26 or newer. This module uses only the Go standard library and can
be built and tested independently of the device API checkout.

```sh
go test ./...
go build -o bin/plug-web ./cmd/plug-web
cp plug-web.example.json plug-web.json
./bin/plug-web -config plug-web.json
```

On Windows, build with `-o bin/plug-web.exe` and run `bin/plug-web.exe`.
Use `-config plug-web.json -check-config` to validate configuration and saved
schedules without starting the web server or scheduler or contacting the API.
Start the device API separately. Set `api_url` to its HTTP(S) base URL; it can run
on the same host or another machine. The default ports are 8080 for the API and
8081 for this manager. No shared filesystem or Go module is required.

The command, configuration filename, and systemd account retain the `plug-web`
name for compatibility with existing installations.

Ctrl+C or SIGTERM stops the scheduler and cancels its pending device commands.
The HTTP server allows active requests up to 10 seconds to finish, then closes
remaining connections. Shutdown waits for scheduled commands to return.

## Web panel

With the API running, start the separate Go and htmx panel:

```sh
go run ./cmd/plug-web -api-url http://127.0.0.1:8080
```

Open `http://127.0.0.1:8081` to control power and set daily schedules for plugs
and LED strips.
Use the API host's LAN address or HTTPS URL when it runs on another machine.
### Local device names

Set `"admin": true` on a named account under `users` and restart the panel.
Admins can select **Rename** on any plug or LED strip they have access to.
Enter a name (up to 64 characters) and choose **Save**. **Restore default**
or saving an empty name restores the configured name or device ID.
Regular users and anonymous sessions cannot edit names.

Changes apply immediately and appear for other users on refresh. The panel
stores overrides in `<schedule_dir>/panel/device-names.json`. Include this
file in backups. The main configuration can remain read-only.

To supply defaults, add an optional `device_names` field to the top-level object in `plug-web.json` and restart the panel.
Use the exact device IDs shown on the cards. For example:

```json
{
  "device_names": {
    "plugs": { "plug1": "Coffee machine" },
    "lights": { "strip1": "Kitchen lights" }
  }
}
```

Names apply to all panel users. Missing or blank names show the original ID.
API requests, permissions and schedules still use the original IDs.

### Configuration file

For file-based configuration, create `plug-web.json` in the repository root:

```json
{
  "api_url": "http://127.0.0.1:8080",
  "api_token": "",
  "port": 8081
}
```

Set `api_url` to the API endpoint and fill in `api_token` if the API requires
authentication. Start the panel with `go run ./cmd/plug-web -config plug-web.json`.
The file is ignored by Git. The panel keeps the token server-side.
Explicit `-api-url` and `-port` flags override the file. If set, the
`PLUG_API_TOKEN` environment variable overrides `api_token`.

The panel listens on loopback by default. Pass `-port 8082` to choose another local
port. For LAN access, set `listen_host` to the server's LAN IP and add a `users`
object to the config. Each account has its own `password` and lists the API device
IDs it can access in `plugs` and `lights`. Omitted or empty arrays grant no access
to that device type. For example:

```json
{
  "users": {
    "demo_user": { "admin": false, "password": "<choose a password>", "plugs": ["demo_plug"], "lights": ["demo_light"] }
  }
}
```

The config contains plaintext passwords. Keep its filesystem permissions restricted
to the account that runs the panel and the administrator. Restart the panel after
editing the accounts. Its browser sessions expire after
eight hours or on restart. Accounts must be configured in `users`;
the former `web_password` field is no longer supported. To migrate an old config,
move its password into a named account and explicitly list its allowed device IDs
in `plugs` and `lights`.
Keep the browser passwords separate from the API token. For encrypted transport,
use a TLS reverse proxy with the panel listening on loopback.
The htmx script is bundled, so the browser can load the panel without internet access.

### Daily schedules

Select the calendar icon on a plug or LED strip card to open **Daily schedule**. A filled icon
with a check mark indicates an active schedule. A calendar with pause bars
indicates a saved schedule that is paused. Set the on and off times independently,
or select the sunset icon to clear the fixed on time and switch on at sunset.
Leave a time blank to skip its action. Once both actions are saved, the switch next
to **Save** pauses or resumes the schedule without changing its times.
If both actions fall in the same minute, the panel sends only the off command.

Fixed times use the panel host's time zone by default. To set the time zone and
enable sunset scheduling, add these fields to `plug-web.json`, using your own
IANA time zone and coordinates. The zero coordinates below are placeholders;
replace them with your location before enabling sunset schedules:

```json
{
  "timezone": "UTC",
  "latitude": 0.0,
  "longitude": 0.0
}
```

The panel calculates sunset locally using the [NOAA solar equations](https://gml.noaa.gov/grad/solcalc/calcdetails.html).
The settings are loaded when the panel starts. The scheduler checks all devices
in the current minute at startup and at each minute boundary.
On a date without a sunset, fixed-time actions still run.

Rules are kept in memory and saved as one JSON file per device under
`plug-web-schedules/`, next to the config file or in the working directory when
started without one. Set `schedule_dir` to use another directory. Relative
paths are resolved from the config file's directory. The panel reloads the files
at startup. For ordinary schedules it records each
attempt on disk before sending the power command. It skips missed minutes and
logs failures without automatically repeating commands. The schedule editor shows the
latest execution status observed during the current process lifetime when the page
or schedule form is refreshed. Persistence failures, recorded attempts, API
confirmations, and unconfirmed commands are distinct statuses. Detailed errors
remain in server logs; execution statuses are kept in memory and reset on restart.

### Shelly Presence Gen4

#### Webhook setup

1. Deploy the updated manager and sign in with a panel account with `admin: true`.
   Open **Presence sensors** at `/sensors`. A panel bound to a LAN IP uses
   its existing port for `POST /presence`. No Shelly password is needed.
2. Enter a unique name, the sensor IP (for display) and the zone ID (usually
   200). Select **Add and generate script**. Copy the complete personalized
   script immediately. It contains a private bearer token shown only once.
3. In the sensor web interface, open **Scripts**, create a new script, paste
   the code, save, run and enable automatic startup. Use one script per zone.
   Leave Shelly authentication enabled. No separate Shelly action is needed.
4. Check **Present** and **Empty** on the sensor page. The script sends the
   current reading at startup and on changes. It repeats positive readings
   every 15 seconds and negative readings every 5 minutes. Failed sends retry
   after 5 seconds. The manager expires presence after 45 seconds without
   confirmation and marks the sensor offline after 6 minutes without any report.
5. Return to **Devices**, choose the sensor in a daily schedule and enable
   **Require presence during schedule**. Test arrival, departure, a schedule
   boundary and a stopped script. A paused schedule leaves manual power alone.

Only the token digest is stored in `<schedule_dir>/panel/presence.json`.
Back up this file with the schedules. **Replace token** invalidates the old
script and clears the reading. After restart the manager waits for fresh
readings. Keep HTTP on a trusted LAN since it does not encrypt the token.
If the panel only listens on loopback, set `"presence_listen": "192.168.1.10:8082"`
to an actual private IP and free port on the manager host for a dedicated
webhook listener. Only allow sensor traffic to that listener.

#### Optional polling for sensors with authentication disabled

Add named sensors to `plug-web.json` and restart the panel. Use a local URL
reachable from the panel without authentication. The default zone is 200.
Use a different zone ID for a specific area of the room.

```json
{
  "presence_sensors": {
    "Living room": {"url": "http://192.168.1.50", "zone": 200}
  }
}
```

In a plug or LED strip schedule, select the sensor, check **Require presence
during schedule**, set a start time or sunset and an off time, then save.
The window includes the start and excludes the stop. It can span midnight.
Equal times keep the device off.

The panel checks power at startup, on presence changes and every 10 seconds.
For polling sensors inside the window it
reads [PresenceZone.GetStatus](https://shelly-api-docs.shelly.cloud/gen2/ComponentsAndServices/PresenceZone/)
once per shared polling sensor per cycle. Only a positive reading inside the window
permits power. Outside the window, or if the sensor is missing or unreachable,
the panel requests off. It corrects manual overrides and retries mismatches on
the next cycle without recording minute-based attempts. Pause the schedule
to leave power under manual control.

### Schedule delivery guarantees for ordinary schedules

Each due action is claimed by recording its local date and minute before its
command is dispatched. A recorded attempt does **not** prove that the API received
the command or that the device changed state. The same action in the same local
minute is not claimed again after a normal process restart, including during a
repeated daylight-saving-time minute. When on and off coincide, both markers are
recorded and only the off command is dispatched.

There is a deliberate gap between persisting the attempt and dispatching the
command. If the process crashes in that gap, the action is consumed without being
sent. During shutdown, already-claimed actions keep their attempt markers even
when cancellation prevents dispatch. Commands already in flight are canceled and
waited for; a failure or cancellation can leave the actual device state unknown.
No attempt marker is rolled back, and no durable retry queue is maintained.

This is at-most-once **claiming**, not exactly-once device execution. One logical
dispatch may still make up to three HTTP attempts because the API client retries
HTTP 502 responses. Failed commands are not rescheduled by the runner. A failed
attempt-file write releases no command and leaves no claim in memory; the runner
does not automatically retry that minute. Missed minutes are skipped.

Run only one manager against a schedule directory. The store synchronizes callers
within one process; it does not coordinate multiple processes. The schedule files
retain attempt markers across restarts, while the latest execution status is
in-memory diagnostic information and is lost on restart. File replacement is
atomic, but this design does not provide a transactional guarantee across disk
storage, HTTP requests, and physical devices.

`deploy/plug-web.service` runs the panel and scheduler under the `plug-web`
system account. It reads `/etc/plug-web/plug-web.json` and uses
`/var/lib/plug-web` as its writable state directory. For this unit, set
`schedule_dir` to `/var/lib/plug-web/schedules` and keep the config readable by
the service account. See Raspberry Pi deployment below to build and install this service.

## Raspberry Pi deployment

Cross-compile for 64-bit Raspberry Pi OS from a POSIX shell:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o bin/plug-web-linux-arm64 ./cmd/plug-web
```

For 32-bit ARMv7 use `GOARCH=arm GOARM=7`; for older ARMv6 boards use
`GOARCH=arm GOARM=6`. Match the binary to the operating system and CPU.

Set `api_url` and any API token in `plug-web.json`. Set `schedule_dir` to
`/var/lib/plug-web/schedules` for the supplied unit, then install:

```sh
sudo useradd --system --user-group --no-create-home --shell /usr/sbin/nologin plug-web
sudo install -d -o root -g plug-web -m 0750 /etc/plug-web
sudo install -o root -g root -m 0755 bin/plug-web-linux-arm64 /usr/local/bin/plug-web
sudo install -o root -g plug-web -m 0640 plug-web.json /etc/plug-web/plug-web.json
sudo install -m 0644 deploy/plug-web.service /etc/systemd/system/plug-web.service
sudo systemctl daemon-reload
sudo systemctl enable --now plug-web
sudo systemctl status plug-web
sudo journalctl -u plug-web -f
```

The unit starts independently of `plug-api.service`, allowing a remote API.
The manager must remain running for schedules to execute. API failures are logged;
missed commands are not automatically replayed.

### Automated deployment

The [Woodpecker pipeline](.woodpecker.yaml) tests and builds an ARMv6 executable
on pushes, pull requests, and manual runs. Successful pushes or manual runs on
`main` deploy to the secret-configured existing installation over SSH, with
configuration validation, backups, login-page checks, and binary rollback.
See [deployment setup and recovery](deploy/WOODPECKER.md) for required secrets
and CI/server prerequisites. The GitHub Unit Tests workflow runs independently.

## Migration from the combined project

The web source, tests, embedded assets, systemd unit, local `plug-web.json`, and
`plug-web-schedules/` directory moved here from the device API project. Existing
schedule filenames and configuration fields remain compatible. Run future builds
and panel commands from this project directory. Relative `schedule_dir` values
remain relative to the config file; update any custom absolute path yourself.
Existing installed `/etc/plug-web` and `/var/lib/plug-web` paths remain valid.
Avoid running both the old and new scheduler at once.

## Code layout

- `cmd/plug-web`: command entry point and process exit handling.
- `internal/device`: shared device kinds, identities, and ID validation.
- `internal/deviceapi`: device HTTP client, API response types, and retry handling.
- `internal/scheduling`: daily rules and evaluation, synchronized schedule state,
  JSON persistence, a shared calendar, an independent command runner, and a schedule service
  that validates rules and device availability independently of HTTP forms.
- `internal/app`: application composition, configuration, and process lifecycle.
- `internal/panel`: HTTP server policy, web UI,
  browser authentication, schedule forms, embedded assets, and tests.
- `internal/panel/templates`: full pages and reusable HTML fragments.
- `internal/panel/static`: embedded CSS, JavaScript, images, and asset licenses.
- `deploy/plug-web.service`: independent systemd service.
- `plug-web.example.json`: safe example configuration.

## Asset licenses and attribution

The panel bundles [htmx 2.0.11](https://github.com/bigskysoftware/htmx/releases/tag/v2.0.11)
with its [Zero-Clause BSD license](internal/panel/static/LICENSE.htmx).
The panel's plug photo comes from the [Action listing for LSC 3202087](https://www.action.com/nl-nl/p/3202087/lsc-smart-connect-slimme-stekker/).
The LED strip card uses a generated illustration of the [LSC Smart Neon Striplight](https://asset.action.com/image/upload/v1730449850/Final/Documents/Quality%20Product%20Documents/product_data_sheet_lsc_smart_neon_striplight.pdf).
