#!/bin/sh
# Update the existing service from a private staging directory on the target.
set -eu
umask 077
IFS= read -r DEPLOY_HEALTH_URL < health-url
IFS= read -r DEPLOY_SERVICE_USER < service-user
: "${DEPLOY_HEALTH_URL:?Missing manager login URL}"
: "${DEPLOY_SERVICE_USER:?Missing service account}"

test "$(id -u)" = 0
case "$(uname -m)" in
    armv6l) ;;
    *) echo 'Deployment requires an ARMv6 host' >&2; exit 1 ;;
esac
for command in flock runuser systemctl curl sha256sum tar; do
    command -v "$command" >/dev/null
done

exec 9>/run/lock/plug-web-deploy.lock
flock -w 300 9
sha256sum -c plug-web-linux-armv6.sha256
test -f /usr/local/bin/plug-web
test -f /etc/plug-web/plug-web.json
test -f /etc/systemd/system/plug-web.service
test -d /var/lib/plug-web
test "$(systemctl show plug-web.service -p User --value)" = "$DEPLOY_SERVICE_USER"
systemctl is-active --quiet plug-web.service

install -d -o 0 -g 0 -m 0700 /var/lib/plug-web-deploy
backup=$(mktemp -d /var/lib/plug-web-deploy/backup.XXXXXXXX)
cp -p /usr/local/bin/plug-web "$backup/plug-web"
cp -p /etc/plug-web/plug-web.json "$backup/plug-web.json"
cp -p /etc/systemd/system/plug-web.service "$backup/plug-web.service"
echo "Previous release backup directory: $backup (root only)"

# Keep the candidate accessible to runuser; rename remains on one filesystem.
candidate=$(mktemp /usr/local/bin/.plug-web.XXXXXXXX)
changed=0
health() {
    attempt=0
    while [ "$attempt" -lt 30 ]; do
        if systemctl is-active --quiet plug-web.service &&
            code=$(curl --silent --output /dev/null --write-out '%{http_code}' \
                --connect-timeout 2 --max-time 3 -- "$DEPLOY_HEALTH_URL") &&
            [ "$code" = 200 ]; then
            return 0
        fi
        attempt=$((attempt + 1))
        sleep 2
    done
    return 1
}
finish() {
    result=$?
    trap - EXIT HUP INT TERM
    rm -f "$candidate"
    if [ "$changed" = 1 ]; then
        echo 'Deployment failed; restoring the previous binary' >&2
        systemctl stop plug-web.service || true
        restore=$(mktemp /usr/local/bin/.plug-web-rollback.XXXXXXXX)
        if install -o 0 -g 0 -m 0755 "$backup/plug-web" "$restore" &&
            mv -f "$restore" /usr/local/bin/plug-web &&
            systemctl start plug-web.service && health; then
            echo 'Previous binary restored and healthy' >&2
        else
            echo "ROLLBACK FAILED; recover from $backup" >&2
        fi
        rm -f "$restore"
        result=1
    fi
    exit "$result"
}
trap finish EXIT
trap 'exit 1' HUP INT TERM
install -o 0 -g 0 -m 0755 plug-web-linux-armv6 "$candidate"
# This mode never binds a listener, starts schedules, or contacts the API.
runuser -u "$DEPLOY_SERVICE_USER" -- "$candidate" \
    -config /etc/plug-web/plug-web.json -check-config

# Record state only after stopping the scheduler, so attempt markers are stable.
changed=1
systemctl stop plug-web.service
tar -cpf "$backup/state.tar" -C /var/lib/plug-web .
(cd "$backup" && sha256sum plug-web plug-web.json plug-web.service state.tar > SHA256SUMS)
# Validate the final state again, now that the previous scheduler is stopped.
runuser -u "$DEPLOY_SERVICE_USER" -- "$candidate" \
    -config /etc/plug-web/plug-web.json -check-config
mv -f "$candidate" /usr/local/bin/plug-web
systemctl start plug-web.service
health
changed=0
echo 'plug-web deployment is healthy'
