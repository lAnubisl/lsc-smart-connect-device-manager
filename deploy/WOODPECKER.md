# Woodpecker deployment

This follows the device API's `.woodpecker.yaml` deployment pattern. Tests and
the ARMv6 build run on pushes, pull requests, and manual runs. Only a successful
**push to `main`** or a **manual run on `main`** deploys the existing manager.
The GitHub **Unit Tests** workflow remains independent and also runs the installer
recovery tests. Woodpecker gates deployment on its own tests and build.

## Required repository secrets

All target addresses, ports, and account names come from Woodpecker secrets,
with no fallback values. Use the same names as the device API repository, but
configure values for the manager's own service and listener.

| Secret | Value |
| --- | --- |
| `deploy_host` | Target SSH hostname or IP address. |
| `deploy_port` | Target SSH port. |
| `deploy_user` | SSH login account authorized to deploy. |
| `deploy_service_user` | Existing runtime account from `plug-web.service`'s `User=` setting. The installer checks it matches. |
| `deploy_health_url` | Full HTTP(S) URL of the **manager's `/login` page**, including its listener port, reachable from the target server. Do not reuse the device API's `/health` URL. |
| `deploy_ssh_key` | Dedicated, passphrase-free, multiline OpenSSH private key authorized for the deployment account. |
| `deploy_known_hosts` | Verified OpenSSH known-hosts entry for the secret-defined hostname and port. |

Enable these secrets for **`push` and `manual` only**, never pull requests. Leave
plugin/image restrictions empty: the deployment is a commands step. Keep secrets
out of Git. The browser passwords, API bearer token, device keys, coordinates,
and schedule files stay on the target and are not Woodpecker inputs.

The SSH key is written to a private temporary file on the CI agent. The login
URL and service account are transferred as private archive data, not interpolated
into remote shell commands. Shell tracing must remain disabled.

## CI and server prerequisites

Activate the repository in Woodpecker with configuration path `.woodpecker.yaml`.
On a Gitea-backed instance, activate its corresponding Gitea repository/mirror;
publishing this file to GitHub alone does not register it with Woodpecker.
Provision the secrets above and configure repository pipeline concurrency to
**1**. The target additionally serializes deployments with `flock`; cancel old
queued pipelines rather than deploying an older commit after a newer release.

Use a Linux container agent able to reach the SSH endpoint and download the
`golang:1.26` and `alpine:3.23` images and Alpine packages. The agent can be ARM64
or AMD64: it cross-compiles with `CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6`.
No privileged build container, Docker socket mount, host volume, or registry
credential is required by this workflow.

The existing ARMv6 installation must already be active, with:

- `/usr/local/bin/plug-web`, root-owned and executable;
- `/etc/plug-web/plug-web.json`, readable by the runtime account;
- `/etc/systemd/system/plug-web.service`, using that runtime account and config;
- `/var/lib/plug-web` as its persistent state directory, with `schedule_dir`
  located under it (normally `/var/lib/plug-web/schedules`);
- `sh`, `tar`, `install`, `mktemp`, `sha256sum`, `flock`, `runuser`, `systemctl`,
  and `curl` (typically `coreutils`, `util-linux`, and `curl` on Debian).

The state backup covers `/var/lib/plug-web`; custom schedule directories outside
it require a separate backup and an adapted installer before enabling deployment.
This pipeline updates an existing service; it does not provision accounts,
credentials, schedules, systemd units, or first-time installations.

Authorize the dedicated CI public key in the SSH login account's
`~/.ssh/authorized_keys`. Verify the server's host-key fingerprint through a
trusted SSH session or console:

```sh
sudo ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
```

Collect a candidate known-hosts entry with
`ssh-keyscan -p "$DEPLOY_PORT" "$DEPLOY_HOST"` on a trusted machine and compare
its fingerprint before storing it. Nonstandard ports need a `[HOST]:PORT` host
field. The workflow never accepts host keys automatically.

The login account must be able to run `sudo -n sh -c ...` without a password or
TTY. This gives the CI key root deployment authority, as in the device API
pipeline; arbitrary `sh` access is not a narrowly restricted sudo permission.
The pipeline does not change sudoers or SSH settings. Restrict repository write
access and manual runs to trusted maintainers.

## Validation and release sequence

1. Run all Go tests and the isolated installer tests, then build/checksum the
   ARMv6 binary.
2. Transfer the binary, checksum, installer, login URL, and service account over
   host-key-verified SSH into a root-only temporary directory.
3. Verify architecture, checksum, service account, and the active installation.
   Back up the current binary, config, and installed unit to a root-only
   `/var/lib/plug-web-deploy/backup.*` directory.
4. Install a candidate alongside the executable and run it as the runtime
   account with `-config /etc/plug-web/plug-web.json -check-config`.
5. Stop the manager; archive `/var/lib/plug-web` into `state.tar` so saved rules
   and attempt markers form a consistent snapshot. Record `SHA256SUMS` for all
   backup artifacts. Revalidate the candidate against the now-stable state.
6. Atomically replace only the executable and start the existing service.
7. Check the service is active and the secret-defined login URL returns exactly
   HTTP 200, retrying up to 30 times. Redirects and HTTP errors are failures.

`-check-config` validates configuration, API URL syntax, accounts, calendar
settings, and saved schedule files. It exits without binding a port, starting
the scheduler, writing attempt markers, or contacting the API. It does not
prove API connectivity or future write access to the state directory.

The pipeline preserves configuration, schedules, and the installed systemd unit;
it does not migrate them or alter `plug-api.service`. There is a manager outage
during the snapshot/restart. Starting or rolling back the manager can run actions
due in the current minute. Missed schedule minutes are not replayed. Login-page
health verifies HTTP availability, not authentication or physical device control.

## Failure handling and recovery

Invalid artifacts or the first validation failure leave the running service
untouched. Once stopping begins, any error or handled interruption attempts to
restore the prior executable, restart it, and verify its login page. The CI run
still fails even when rollback succeeds. State, configuration, and unit files
are not overwritten during automatic rollback, preserving attempt markers from
any commands dispatched by the failed release.

Backups contain passwords and tokens. They remain root-only on the target,
with no automatic retention cleanup. Monitor disk usage and remove obsolete
backups only after confirming a release. `state.tar` and `SHA256SUMS` exist only
after the stopped-service snapshot succeeds; an earlier failure can leave an
incomplete backup directory. A host crash or SIGKILL can prevent trap-based
rollback. For manual recovery, use a verified retained binary:

```sh
sudo systemctl stop plug-web.service
sudo install -o 0 -g 0 -m 0755 /var/lib/plug-web-deploy/backup.XXXXXXXX/plug-web /usr/local/bin/plug-web
sudo systemctl start plug-web.service
systemctl is-active plug-web.service
curl --fail -- "$DEPLOY_HEALTH_URL"
```

Set `DEPLOY_HEALTH_URL` privately for manual checks. Restore config/unit or
`state.tar` only as an intentional recovery operation with the service stopped.
Restoring an old state snapshot can reintroduce attempt markers that predate
later commands, so it is deliberately not part of automatic binary rollback.

## Installer tests

```sh
sh deploy/test-install.sh
```

The tests use temporary paths and fake host commands, requiring neither root
nor a running service. They cover successful deployment, both validation
failures, checksum mismatch, wrong account/architecture, failed startup, failed
health, and unexpected redirects, including binary rollback and preservation of
live configuration, unit, and schedule state. Run them in a Linux/POSIX environment.

References: [workflow conditions](https://woodpecker-ci.org/docs/usage/workflow-syntax),
[secrets and event filters](https://woodpecker-ci.org/docs/usage/secrets).
