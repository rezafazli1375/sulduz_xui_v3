#!/usr/bin/env bash
#
# smoke-noninteractive.sh — verify the non-interactive install path.
#
# Runs install.sh inside an Ubuntu container with NO TTY (piped) and
# XUI_NONINTERACTIVE=1, then asserts:
#   * /etc/sulduz_xui/install-result.env exists (mode 600) and carries the fork's factory
#     values: admin/admin on a known port under /sulduzxui (upstream randomises all three)
#   * the panel HTTP server actually serves on that port and base path
#   * a second install over the still-untouched factory panel keeps the same address
#   * with a [version] argument: the installed binary reports exactly that version
#
# Requires Docker and network access (install.sh downloads the released binary).
# Usage: bash deploy/test/smoke-noninteractive.sh [version]
#   With no argument install.sh resolves releases/latest. Pass an explicit tag
#   (e.g. v3.4.2) to verify that exact release — the tag-triggered CI run does
#   this so it cannot silently validate the previous release (#5756).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
IMAGE="${SMOKE_IMAGE:-ubuntu:24.04}"
XUI_SMOKE_VERSION="${1:-}"

if ! command -v docker > /dev/null 2>&1; then
    echo "ERROR: docker is required for this smoke test." >&2
    exit 1
fi

echo "== non-interactive install smoke test (image: $IMAGE, version: ${XUI_SMOKE_VERSION:-latest}) =="

docker run --rm \
    -v "${REPO_ROOT}/install.sh:/root/install.sh:ro" \
    -e XUI_NONINTERACTIVE=1 \
    -e XUI_SSL_MODE=none \
    -e XUI_SMOKE_VERSION="$XUI_SMOKE_VERSION" \
    -e DEBIAN_FRONTEND=noninteractive \
    "$IMAGE" bash -euo pipefail -c '
        apt-get update -qq
        apt-get install -y -qq curl tar openssl ca-certificates > /dev/null

        echo "--- running install.sh piped (no TTY), version: ${XUI_SMOKE_VERSION:-latest} ---"
        # Piping guarantees stdin is not a TTY, exercising the auto non-interactive path.
        if [ -n "${XUI_SMOKE_VERSION:-}" ]; then
            cat /root/install.sh | bash -s -- "$XUI_SMOKE_VERSION"
        else
            cat /root/install.sh | bash
        fi

        echo "--- assertions ---"
        if [ -n "${XUI_SMOKE_VERSION:-}" ]; then
            installed=$(/usr/local/sulduz_xui/sulduz_xui -v)
            [ "$installed" = "${XUI_SMOKE_VERSION#v}" ] \
                || { echo "FAIL: installed version $installed, want ${XUI_SMOKE_VERSION#v}"; exit 1; }
        fi

        RESULT=/etc/sulduz_xui/install-result.env
        test -f "$RESULT" || { echo "FAIL: $RESULT missing"; exit 1; }

        perms=$(stat -c %a "$RESULT")
        [ "$perms" = "600" ] || { echo "FAIL: $RESULT perms=$perms (want 600)"; exit 1; }

        # shellcheck disable=SC1090
        . "$RESULT"
        # The fork installs to a known address so a second host can be brought up by
        # script; the installer warns the operator to change admin/admin and add TLS.
        [ "${XUI_USERNAME:-}" = "admin" ] \
            || { echo "FAIL: username = ${XUI_USERNAME:-<empty>}, want the fork default admin"; exit 1; }
        [ "${XUI_PASSWORD:-}" = "admin" ] \
            || { echo "FAIL: password = ${XUI_PASSWORD:-<empty>}, want the fork default admin"; exit 1; }
        [ -n "${XUI_PANEL_PORT:-}" ] || { echo "FAIL: port missing"; exit 1; }
        case "/${XUI_WEB_BASE_PATH:-}/" in
            */sulduzxui/*) : ;;
            *) echo "FAIL: base path = ${XUI_WEB_BASE_PATH:-<empty>}, want the fork default sulduzxui"; exit 1 ;;
        esac

        # The factory panel is expected to still report default credentials: an
        # unconfigured install must not leave a secret nobody was told about.
        /usr/local/sulduz_xui/sulduz_xui setting -show | grep -q "hasDefaultCredential: true" \
            || { echo "FAIL: fresh install did not keep the advertised factory credentials"; exit 1; }

        factory_port="$XUI_PANEL_PORT"
        factory_path="$XUI_WEB_BASE_PATH"

        echo "--- verifying the panel serves HTTP ---"
        cd /usr/local/sulduz_xui
        ./sulduz_xui > /tmp/xui.log 2>&1 &
        xpid=$!
        for _ in $(seq 1 15); do
            code=$(curl -s -o /dev/null -w "%{http_code}" \
                "http://127.0.0.1:${XUI_PANEL_PORT}/${XUI_WEB_BASE_PATH}/" 2>/dev/null || true)
            case "$code" in 200|301|302|307|308) break ;; esac
            sleep 1
        done
        kill "$xpid" 2>/dev/null || true
        echo "panel HTTP status: ${code:-none}"
        case "${code:-}" in
            200|301|302|307|308) : ;;
            *) echo "FAIL: panel did not serve (status ${code:-none})"; tail -n 30 /tmp/xui.log; exit 1 ;;
        esac

        echo "--- verifying a second install preserves custom bin/ files ---"
        echo "custom-sentinel" > /usr/local/sulduz_xui/bin/geoip_custom.dat
        geoip_sum_before=$(sha256sum /usr/local/sulduz_xui/bin/geoip.dat | cut -d" " -f1)

        if [ -n "${XUI_SMOKE_VERSION:-}" ]; then
            cat /root/install.sh | bash -s -- "$XUI_SMOKE_VERSION"
        else
            cat /root/install.sh | bash
        fi

        test -f /usr/local/sulduz_xui/bin/geoip_custom.dat \
            || { echo "FAIL: custom bin/ file did not survive a second install"; exit 1; }
        [ "$(cat /usr/local/sulduz_xui/bin/geoip_custom.dat)" = "custom-sentinel" ] \
            || { echo "FAIL: custom bin/ file content changed across a second install"; exit 1; }
        geoip_sum_after=$(sha256sum /usr/local/sulduz_xui/bin/geoip.dat | cut -d" " -f1)
        [ "$geoip_sum_after" = "$geoip_sum_before" ] \
            || { echo "FAIL: bundled geoip.dat changed across a same-version reinstall"; exit 1; }

        # Re-running the installer over a panel nobody configured must not move it.
        # Upstream treats that database as already configured and randomises the address;
        # the fork recognises the factory trio and re-applies the same one.
        # shellcheck disable=SC1090
        . "$RESULT"
        [ "${XUI_PANEL_PORT:-}" = "$factory_port" ] \
            || { echo "FAIL: reinstall moved the panel from port $factory_port to ${XUI_PANEL_PORT:-<empty>}"; exit 1; }
        [ "${XUI_WEB_BASE_PATH:-}" = "$factory_path" ] \
            || { echo "FAIL: reinstall moved the base path from $factory_path to ${XUI_WEB_BASE_PATH:-<empty>}"; exit 1; }

        echo "SMOKE_PASS: user=$XUI_USERNAME port=$XUI_PANEL_PORT path=$XUI_WEB_BASE_PATH"
    '

echo "== non-interactive smoke test PASSED =="
