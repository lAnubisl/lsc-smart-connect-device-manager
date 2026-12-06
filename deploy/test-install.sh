#!/bin/sh
# Exercise the real installer with isolated paths and fake host commands.
# No SSH, root access, systemd, or device commands are used.
set -eu
script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM
export REAL_INSTALL
REAL_INSTALL=$(command -v install)
mkdir "$work/commands"
cat > "$work/commands/mock" <<'MOCK'
#!/bin/sh
set -eu
case "${0##*/}" in
    id) echo 0 ;;
    uname) if [ "$TEST_SCENARIO" = wrong-architecture ]; then echo aarch64; else echo armv6l; fi ;;
    flock|sleep) exit 0 ;;
    install)
        directory=0
        if [ "$1" = -d ]; then directory=1; shift; fi
        test "$1" = -o; shift 2
        test "$1" = -g; shift 2
        if [ "$directory" = 1 ]; then exec "$REAL_INSTALL" -d "$@"; fi
        exec "$REAL_INSTALL" "$@"
        ;;
    runuser)
        test "$1" = -u; shift 2
        test "$1" = --; shift
        exec "$@"
        ;;
    systemctl)
        echo "$*" >> "$TEST_ROOT/systemctl.log"
        case "$1" in
            show) echo plug-web ;;
            is-active) test "$(cat "$TEST_ROOT/status")" = active ;;
            stop) echo stopped > "$TEST_ROOT/status" ;;
            start)
                if [ "$TEST_SCENARIO" = startup-failure ] && grep -q '^# candidate$' "$TEST_ROOT/usr/local/bin/plug-web"; then exit 1; fi
                echo active > "$TEST_ROOT/status"
                ;;
            *) exit 1 ;;
        esac
        ;;
    curl)
        if grep -q '^# candidate$' "$TEST_ROOT/usr/local/bin/plug-web"; then
            case "$TEST_SCENARIO" in
                health-failure) printf 500; exit 0 ;;
                redirect) printf 302; exit 0 ;;
            esac
        fi
        printf 200
        ;;
    *) exit 1 ;;
esac
MOCK
chmod +x "$work/commands/mock"
for name in id uname flock sleep install runuser systemctl curl; do
    cp "$work/commands/mock" "$work/commands/$name"
done
export PATH="$work/commands:$PATH"

for scenario in success invalid-config invalid-final-state bad-checksum startup-failure health-failure redirect wrong-account wrong-architecture; do
    export TEST_SCENARIO="$scenario"
    export TEST_ROOT="$work/$scenario"
    mkdir -p "$TEST_ROOT/usr/local/bin" "$TEST_ROOT/etc/plug-web" \
        "$TEST_ROOT/etc/systemd/system" "$TEST_ROOT/var/lib/plug-web/schedules" \
        "$TEST_ROOT/run/lock" "$TEST_ROOT/release"
    printf '#!/bin/sh\n# previous\nexit 0\n' > "$TEST_ROOT/usr/local/bin/plug-web"
    printf 'private-config\n' > "$TEST_ROOT/etc/plug-web/plug-web.json"
    printf 'preserved-unit\n' > "$TEST_ROOT/etc/systemd/system/plug-web.service"
    printf 'attempt-marker\n' > "$TEST_ROOT/var/lib/plug-web/schedules/rule.json"
    echo active > "$TEST_ROOT/status"
    cat > "$TEST_ROOT/release/plug-web-linux-armv6" <<'CANDIDATE'
#!/bin/sh
# candidate
set -eu
test "$1" = -config
test "$3" = -check-config
if [ "$TEST_SCENARIO" = invalid-config ]; then exit 1; fi
if [ "$TEST_SCENARIO" = invalid-final-state ] && [ "$(cat "$TEST_ROOT/status")" = stopped ]; then exit 1; fi
CANDIDATE
    echo 'http://example.test/login' > "$TEST_ROOT/release/health-url"
    echo plug-web > "$TEST_ROOT/release/service-user"
    if [ "$scenario" = wrong-account ]; then echo wrong-user > "$TEST_ROOT/release/service-user"; fi
    # Redirect only fixed deployment paths; the rest of the installer is unchanged.
    sed -e "s|/usr/local/bin|$TEST_ROOT/usr/local/bin|g" \
        -e "s|/etc/plug-web|$TEST_ROOT/etc/plug-web|g" \
        -e "s|/etc/systemd/system|$TEST_ROOT/etc/systemd/system|g" \
        -e "s|/var/lib/plug-web|$TEST_ROOT/var/lib/plug-web|g" \
        -e "s|/run/lock|$TEST_ROOT/run/lock|g" \
        "$script_dir/install.sh" > "$TEST_ROOT/release/install.sh"
    (cd "$TEST_ROOT/release" && sha256sum plug-web-linux-armv6 > plug-web-linux-armv6.sha256)
    if [ "$scenario" = bad-checksum ]; then echo tampered >> "$TEST_ROOT/release/plug-web-linux-armv6"; fi
    result=0
    (cd "$TEST_ROOT/release" && sh install.sh) > "$TEST_ROOT/output" 2>&1 || result=$?
    if [ "$scenario" = success ]; then
        test "$result" = 0 || { cat "$TEST_ROOT/output"; exit 1; }
        grep -q '^# candidate$' "$TEST_ROOT/usr/local/bin/plug-web"
        backup=$(find "$TEST_ROOT/var/lib/plug-web-deploy" -name 'backup.*' -type d)
        (cd "$backup" && sha256sum -c SHA256SUMS >/dev/null)
        tar -tf "$backup/state.tar" | grep -q 'schedules/rule.json'
    else
        test "$result" != 0 || { echo "Unexpected success: $scenario"; exit 1; }
        grep -q '^# previous$' "$TEST_ROOT/usr/local/bin/plug-web"
    fi
    test "$(cat "$TEST_ROOT/status")" = active
    test "$(cat "$TEST_ROOT/etc/plug-web/plug-web.json")" = private-config
    test "$(cat "$TEST_ROOT/etc/systemd/system/plug-web.service")" = preserved-unit
    test "$(cat "$TEST_ROOT/var/lib/plug-web/schedules/rule.json")" = attempt-marker
    case "$scenario" in
        invalid-config|bad-checksum|wrong-account|wrong-architecture)
            if [ -f "$TEST_ROOT/systemctl.log" ] && grep -q '^stop ' "$TEST_ROOT/systemctl.log"; then
                echo "Preflight failure interrupted service: $scenario"; exit 1
            fi
            ;;
    esac
    echo "PASS: $scenario"
done
