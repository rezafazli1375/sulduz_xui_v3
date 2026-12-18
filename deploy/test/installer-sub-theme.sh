#!/usr/bin/env bash
# Exercise only installer function definitions, never its installation entry point.
#
# setup_subscription_theme decides whether the Sulduz subscription template gets
# attached to this panel, which panel it names, and what it reports afterwards.
# Those decisions are tested here against a scratch directory, with the three
# side-effecting seams replaced:
#
#   run_subscription_theme_installer  -- runs the template's own installer
#   subscription_theme_setting        -- reads a setting back from the panel DB
#   curl                              -- downloads that installer
#
# so no case touches /opt, /etc, systemd or the network. What they assert is the
# contract: this fork's database and unit are named explicitly, never the upstream
# defaults the fork runs beside; a dashboard already serving another panel is not
# moved without SULDUZ_SUB_THEME=takeover; an installer too old to be told which
# panel it manages is refused; and whatever happened the function returns 0, so a
# panel install cannot fail because of the subscription page.
set -euo pipefail

repo_root=$(cd "$(dirname "$0")/../.." && pwd)
installer=${INSTALLER_UNDER_TEST:-"$repo_root/install.sh"}
test_dir=$(mktemp -d)
trap 'rm -rf -- "$test_dir"' EXIT

extract_function() {
    awk -v name="$1" '
        $0 == name "() {" {copy = 1}
        copy {print}
        copy && /^}$/ {exit}
    ' "$installer"
}

load_function() {
    local definition
    definition=$(extract_function "$1")
    [[ -n "$definition" ]] || { echo "Missing installer function: $1" >&2; return 1; }
    eval "$definition"
}

# The same body under a second name, so the harness can replace the original with
# a recording stub and still exercise what the installer really does.
load_function_as() {
    local definition
    definition=$(extract_function "$1")
    [[ -n "$definition" ]] || { echo "Missing installer function: $1" >&2; return 1; }
    eval "${definition/#$1()/$2()}"
}

grep -q '^setup_subscription_theme() {' "$installer" || {
    echo "install.sh has no setup_subscription_theme" >&2
    exit 1
}
load_function setup_subscription_theme
load_function run_subscription_theme_installer
load_function subscription_theme_setting
load_function_as run_subscription_theme_installer real_run_subscription_theme_installer
load_function_as subscription_theme_setting real_subscription_theme_setting

# A template installer new enough to accept an explicit panel. Only the two
# markers setup_subscription_theme probes for matter.
# shellcheck disable=SC2016
COMPATIBLE_INSTALLER='#!/usr/bin/env bash
load_panel_environment() { export XUI_SOURCE_DB="${XUI_SOURCE_DB:-${XUI_DB_FOLDER:-/etc/x-ui}/x-ui.db}"; }
PANEL_SERVICE="${THEME_PANEL_SERVICE:-x-ui.service}"'

# ---------------------------------------------------------------- harness ----

new_case() {
    CASE_DIR=$(mktemp -d "$test_dir/case.XXXXXXXX")
    export CASE_DIR
    # check() runs its body in a subshell, so the parent cannot see CASE_DIR. This
    # pointer lets a failing case print what the installer actually said.
    printf '%s' "$CASE_DIR" > "$test_dir/last-case"
    : > "$CASE_DIR/events"
    mkdir -p "$CASE_DIR/tmp" "$CASE_DIR/config" "$CASE_DIR/current" "$CASE_DIR/db"
    export TMPDIR="$CASE_DIR/tmp"
    export SULDUZ_SUB_THEME_CONFIG_DIR="$CASE_DIR/config"
    export SULDUZ_SUB_THEME_CURRENT="$CASE_DIR/current"
    # Globals the extracted function expects install.sh to have set.
    export red='' green='' blue='' yellow='' plain='' release=ubuntu
    # What the panel's environment file says. XUI_DB_FOLDER is deliberately not
    # inherited: only load_xui_env may supply it, or a stray value from the outer
    # environment would hide the lookup this whole integration depends on.
    STUB_DB_FOLDER="$CASE_DIR/db" STUB_DB_TYPE='' STUB_DB_DSN=''
    MISSING_TOOLS=''
    PRESENT_TOOLS='systemctl python3 curl tar psql pg_dump'
    DOWNLOAD="$COMPATIBLE_INSTALLER"
    INSTALLER_EXIT=0
    SETTING="$CASE_DIR/current/theme/"
    unset XUI_DB_FOLDER XUI_DB_TYPE XUI_DB_DSN
    unset SULDUZ_SUB_THEME SULDUZ_SUB_THEME_REPO SULDUZ_SUB_THEME_REF
    # The panel is installed and running by the time this function is called, so
    # its database exists; the missing-database case removes it again.
    : > "$CASE_DIR/db/sulduz_xui.db"
}

# The panel's env file, as the installer reads it before naming any path.
# shellcheck disable=SC2317,SC2329
load_xui_env() {
    echo load-env >> "$CASE_DIR/events"
    [[ -z "$STUB_DB_FOLDER" ]] || XUI_DB_FOLDER="$STUB_DB_FOLDER"
    [[ -z "$STUB_DB_TYPE" ]] || XUI_DB_TYPE="$STUB_DB_TYPE"
    [[ -z "$STUB_DB_DSN" ]] || XUI_DB_DSN="$STUB_DB_DSN"
    export XUI_DB_FOLDER XUI_DB_TYPE XUI_DB_DSN
}

# Tool availability, decided per case instead of by whatever the CI image or the
# developer's shell happens to have -- Git Bash, for instance, has no systemctl.
# shellcheck disable=SC2317,SC2329
command() {
    if [[ "${1:-}" == -v ]]; then
        if [[ " $MISSING_TOOLS " == *" ${2:-} "* ]]; then return 1; fi
        if [[ " $PRESENT_TOOLS " == *" ${2:-} "* ]]; then return 0; fi
    fi
    builtin command "$@"
}

# shellcheck disable=SC2317,SC2329
curl() {
    local args=("$@") output='' url='' i
    for ((i = 0; i < ${#args[@]}; i++)); do
        case "${args[i]}" in
            -o) output=${args[i + 1]:-} ;;
            http*) url=${args[i]} ;;
        esac
    done
    printf 'curl %s\n' "$url" >> "$CASE_DIR/events"
    if [[ "$DOWNLOAD" == fail ]]; then
        return 22
    fi
    [[ -n "$output" ]] || return 0
    if [[ "$DOWNLOAD" == empty ]]; then
        : > "$output"
    else
        printf '%s\n' "$DOWNLOAD" > "$output"
    fi
    return 0
}

# The template's installer: records the panel it was pointed at.
# shellcheck disable=SC2317,SC2329
run_subscription_theme_installer() {
    printf '%s\n' "$@" > "$CASE_DIR/args"
    {
        printf 'XUI_SOURCE_DB=%s\n' "${XUI_SOURCE_DB:-}"
        printf 'XUI_DB_TYPE=%s\n' "${XUI_DB_TYPE:-}"
        printf 'XUI_DB_DSN=%s\n' "${XUI_DB_DSN:-}"
        printf 'THEME_PANEL_SERVICE=%s\n' "${THEME_PANEL_SERVICE:-}"
    } > "$CASE_DIR/env"
    echo installer >> "$CASE_DIR/events"
    [[ "$INSTALLER_EXIT" == 0 ]] || return "$INSTALLER_EXIT"
}

# The panel's answer about its own subThemeDir after the run.
# shellcheck disable=SC2317,SC2329
subscription_theme_setting() {
    echo setting >> "$CASE_DIR/events"
    printf '%s\n' "$SETTING"
}

# shellcheck disable=SC2317,SC2329
python3() {
    printf '%s\n' "$@" > "$CASE_DIR/python3-args"
}

run_theme() {
    # install.sh runs with no errexit and setup_subscription_theme must not abort
    # it, so the function is called exactly the way install.sh calls it.
    status=0
    set +e
    setup_subscription_theme > "$CASE_DIR/output" 2>&1
    status=$?
    set -e
    [[ "$status" == 0 ]] || {
        printf 'setup_subscription_theme returned %s, expected 0\n' "$status"
        return 1
    }
}

expect_output() { grep -qF -- "$1" "$CASE_DIR/output"; }
expect_no_output() { ! grep -qF -- "$1" "$CASE_DIR/output"; }

# Nothing was run against the panel, and no downloaded script was left behind.
expect_refused() {
    [[ ! -f "$CASE_DIR/args" ]] || return 1
    grep -q '^installer$' "$CASE_DIR/events" && return 1
    [[ -z "$(ls -A "$CASE_DIR/tmp")" ]]
}

expect_attached() {
    [[ -f "$CASE_DIR/args" ]] || return 1
    # The downloaded script, and nothing else.
    [[ $(wc -l < "$CASE_DIR/args") == 1 ]] || return 1
    [[ $(head -1 "$CASE_DIR/args") == "$CASE_DIR/tmp/"* ]] || return 1
    [[ -z "$(ls -A "$CASE_DIR/tmp")" ]]
    grep -q '^load-env$' "$CASE_DIR/events"
}

env_is() { [[ $(grep -F -- "$1=" "$CASE_DIR/env") == "$1=$2" ]]; }

# This fork's database and unit -- never the upstream panel it shares a host with.
expect_names_this_panel() {
    env_is XUI_SOURCE_DB "$CASE_DIR/db/sulduz_xui.db"
    env_is THEME_PANEL_SERVICE sulduz_xui.service
    ! grep -Eq 'x-ui\.(db|service)' "$CASE_DIR/env"
}

# ----------------------------------------------------------------- cases -----

opt_out() {
    new_case
    SULDUZ_SUB_THEME=$1
    run_theme
    expect_refused
    expect_output 'skipping the Sulduz subscription page'
    expect_output "SULDUZ_SUB_THEME=$1"
    ! grep -q '^load-env$' "$CASE_DIR/events"
}

no_systemd() {
    new_case
    case "$1" in
        alpine) release=alpine ;;
        unit) MISSING_TOOLS=systemctl ;;
    esac
    run_theme
    expect_refused
    expect_output 'needs systemd'
}

missing_tool() {
    new_case
    MISSING_TOOLS=$1
    run_theme
    expect_refused
    expect_output "needs $1, which is not installed"
}

missing_database() {
    new_case
    rm -f "$CASE_DIR/db/sulduz_xui.db"
    run_theme
    expect_refused
    expect_output "$CASE_DIR/db/sulduz_xui.db does not exist yet"
    expect_no_output 'x-ui.db'
}

postgres_without_dsn() {
    new_case
    STUB_DB_TYPE=postgres
    run_theme
    expect_refused
    expect_output 'XUI_DB_DSN is not in the service env file'
}

postgres_missing_client_tool() {
    new_case
    STUB_DB_TYPE=postgres STUB_DB_DSN='postgres://user@127.0.0.1:5432/sulduz'
    MISSING_TOOLS=$1
    run_theme
    expect_refused
    expect_output "needs $1 for a PostgreSQL panel"
}

sqlite_happy_path() {
    new_case
    run_theme
    expect_attached
    expect_names_this_panel
    env_is XUI_DB_TYPE sqlite
    env_is XUI_DB_DSN ''
    expect_output 'is now the panel'
    expect_output 'No panel restart was needed'
    expect_no_output 'Traffic history API'
}

custom_database_folder() {
    new_case
    STUB_DB_FOLDER="$CASE_DIR/data"
    mkdir -p "$STUB_DB_FOLDER"
    : > "$STUB_DB_FOLDER/sulduz_xui.db"
    run_theme
    expect_attached
    env_is XUI_SOURCE_DB "$STUB_DB_FOLDER/sulduz_xui.db"
}

postgres_happy_path() {
    new_case
    STUB_DB_TYPE=postgres STUB_DB_DSN='postgres://user@127.0.0.1:5432/sulduz'
    run_theme
    expect_attached
    env_is XUI_DB_TYPE postgres
    env_is XUI_DB_DSN 'postgres://user@127.0.0.1:5432/sulduz'
    env_is XUI_SOURCE_DB ''
    env_is THEME_PANEL_SERVICE sulduz_xui.service
}

custom_source() {
    new_case
    # setup_subscription_theme is eval'd out of install.sh, so the linter cannot
    # see that the extracted function is the one reading these knobs.
    # shellcheck disable=SC2034
    SULDUZ_SUB_THEME_REPO=example/other-template SULDUZ_SUB_THEME_REF=v1.2.3
    run_theme
    expect_attached
    grep -qF -- 'curl https://raw.githubusercontent.com/example/other-template/v1.2.3/install.sh' \
        "$CASE_DIR/events"
}

already_serves_other_panel() {
    new_case
    printf '%s\n' x-ui.service > "$CASE_DIR/config/panel_service"
    run_theme
    expect_refused
    expect_output 'already serves x-ui.service'
    expect_output 'SULDUZ_SUB_THEME=takeover'
    expect_no_output 'is now the panel'
}

takeover_moves_it() {
    new_case
    # shellcheck disable=SC2034
    SULDUZ_SUB_THEME=takeover
    printf '%s\n' x-ui.service > "$CASE_DIR/config/panel_service"
    run_theme
    expect_attached
    expect_names_this_panel
    expect_output 'moving the subscription dashboard from x-ui.service'
}

other_databases_record() {
    # With no panel_service file, an older install is recognised only by the
    # database its reporter reads. history.env quotes its values, so the
    # comparison has to unquote them first.
    new_case
    printf 'XUI_SOURCE_DB_TYPE="sqlite"\nXUI_SOURCE_DB="/etc/x-ui/x-ui.db"\n' \
        > "$CASE_DIR/config/history.env"
    run_theme
    expect_refused
    expect_output 'already serves the database /etc/x-ui/x-ui.db'
}

own_database_record_is_not_a_conflict() {
    new_case
    printf 'XUI_SOURCE_DB_TYPE="sqlite"\nXUI_SOURCE_DB="%s"\n' "$CASE_DIR/db/sulduz_xui.db" \
        > "$CASE_DIR/config/history.env"
    run_theme
    expect_attached
    expect_names_this_panel
    expect_no_output 'already serves'
}

postgres_record_matches_dsn() {
    new_case
    STUB_DB_TYPE=postgres STUB_DB_DSN='postgres://user@127.0.0.1:5432/sulduz'
    # A PostgreSQL dashboard still records an XUI_SOURCE_DB default, so only the
    # DSN says which panel it really reads.
    printf 'XUI_SOURCE_DB_TYPE="postgres"\nXUI_SOURCE_DB="/etc/x-ui/x-ui.db"\nPGDATABASE="postgres://user@127.0.0.1:5432/sulduz"\n' \
        > "$CASE_DIR/config/history.env"
    run_theme
    expect_attached
    expect_no_output 'already serves'
}

postgres_record_names_another_database() {
    new_case
    STUB_DB_TYPE=postgres STUB_DB_DSN='postgres://user@127.0.0.1:5432/sulduz'
    printf 'PGDATABASE="postgres://user@127.0.0.1:5432/xui"\n' > "$CASE_DIR/config/history.env"
    run_theme
    expect_refused
    expect_output 'already serves the database postgres://user@127.0.0.1:5432/xui'
}

panel_service_wins_over_record() {
    new_case
    printf '%s\n' x-ui.service > "$CASE_DIR/config/panel_service"
    printf 'XUI_SOURCE_DB="%s"\n' "$CASE_DIR/db/sulduz_xui.db" > "$CASE_DIR/config/history.env"
    run_theme
    expect_refused
    expect_output 'already serves x-ui.service'
}

old_template_is_refused() {
    new_case
    # Literal installer text: the ${} inside must not expand here.
    # shellcheck disable=SC2016
    DOWNLOAD='#!/usr/bin/env bash
export XUI_SOURCE_DB="${XUI_DB_FOLDER:-/etc/x-ui}/x-ui.db"'
    run_theme
    expect_refused
    expect_output 'does not accept an explicit panel database and service'
    expect_output '1.0.2 or newer'
    # The panel menu has no entry for the dashboard (it belongs to its own repo),
    # so a refusal has to print the exact command that names this panel.
    expect_output 'sudo THEME_PANEL_SERVICE=sulduz_xui.service XUI_SOURCE_DB='
    expect_output "$CASE_DIR/db/sulduz_xui.db bash <(curl -fsSL https://raw.githubusercontent.com/rezafazli1375/sulduz-subscription-template/main/install.sh) --no-panel-restart"
}

download_failure() {
    new_case
    DOWNLOAD=$1
    run_theme
    expect_refused
    expect_output 'Failed to download'
    expect_output 'the panel keeps its current subscription template'
    expect_no_output 'is now the panel'
    grep -qF -- 'curl https://raw.githubusercontent.com/rezafazli1375/sulduz-subscription-template/main/install.sh' \
        "$CASE_DIR/events"
}

installer_failure_is_a_warning() {
    new_case
    INSTALLER_EXIT=7
    run_theme
    [[ -f "$CASE_DIR/args" ]] || return 1
    expect_output 'exited 7'
    expect_output 'sudo THEME_PANEL_SERVICE=sulduz_xui.service XUI_SOURCE_DB='
    expect_no_output 'is now the panel'
    ! grep -q '^setting$' "$CASE_DIR/events"
}

postgres_retry_command_names_the_dsn() {
    new_case
    STUB_DB_TYPE=postgres STUB_DB_DSN='postgres://user@127.0.0.1:5432/sulduz'
    INSTALLER_EXIT=1
    run_theme
    expect_output "sudo THEME_PANEL_SERVICE=sulduz_xui.service XUI_DB_TYPE=postgres XUI_DB_DSN='postgres://user@127.0.0.1:5432/sulduz'"
    expect_no_output 'XUI_SOURCE_DB='
}

unverified_setting() {
    new_case
    SETTING='/opt/3x-ui-subscription-dashboard/older/theme/'
    run_theme
    grep -q '^setting$' "$CASE_DIR/events" || return 1
    expect_output "subThemeDir='$SETTING'"
    expect_output 'this panel is not using it'
    expect_no_output 'is now the panel'
}

empty_setting() {
    new_case
    SETTING=''
    run_theme
    expect_output "subThemeDir=''"
    expect_output 'this panel is not using it'
}

history_port_is_reported() {
    new_case
    printf '%s\n' 2097 > "$CASE_DIR/config/history_port"
    run_theme
    expect_attached
    expect_output 'Traffic history API listens on 2097/tcp'
}

# The setting is read through the helper of the release that was just installed,
# not through a copy of it vendored into the panel.
setting_helper_from_the_release() {
    new_case
    real_subscription_theme_setting subThemeDir > /dev/null 2>&1
    [[ $(sed -n '1p' "$CASE_DIR/python3-args") == "$CASE_DIR/current/tools/panel_settings.py" ]] || return 1
    [[ $(sed -n '2p' "$CASE_DIR/python3-args") == get ]] || return 1
    [[ $(sed -n '3p' "$CASE_DIR/python3-args") == subThemeDir ]]
}

# The template installer is always run with --no-panel-restart: subThemeDir is
# read per request, so attaching the page must never drop a tunnel on a host that
# may be running the upstream panel too.
# shellcheck disable=SC2317,SC2329
bash() {
    printf '%s\n' "$@" > "$CASE_DIR/bash-args"
}

installer_runs_without_restarting_the_panel() {
    new_case
    # The seam reads this global, and it is eval'd out of install.sh.
    # shellcheck disable=SC2034
    panel_unit=sulduz_xui.service
    real_run_subscription_theme_installer "$CASE_DIR/theme-install.sh" > "$CASE_DIR/seam" 2>&1
    [[ $(sed -n '1p' "$CASE_DIR/bash-args") == "$CASE_DIR/theme-install.sh" ]] || return 1
    [[ $(sed -n '2p' "$CASE_DIR/bash-args") == --no-panel-restart ]] || return 1
    [[ $(wc -l < "$CASE_DIR/bash-args") == 2 ]] || return 1
    grep -qF -- 'for sulduz_xui.service' "$CASE_DIR/seam"
    ! grep -qF -- 'for x-ui.service' "$CASE_DIR/seam"
}

passed=0 failed=0
check() {
    local name=$1
    local case_dir
    shift
    # Keep the test body out of an if/|| condition: those disable errexit
    # throughout called functions and can hide a failed intermediate assertion.
    set +e
    (set -e; "$@")
    local result=$?
    set -e
    if [[ "$result" == 0 ]]; then
        printf 'PASS %s\n' "$name"
        passed=$((passed + 1))
    else
        printf 'FAIL %s\n' "$name" >&2
        case_dir=$(cat "$test_dir/last-case" 2> /dev/null || printf '')
        if [[ -n "$case_dir" && -f "$case_dir/output" ]]; then
            sed 's/^/    | /' "$case_dir/output" >&2
        fi
        failed=$((failed + 1))
    fi
}

for value in off 0 false no skip OFF Skip; do
    check "opt out with SULDUZ_SUB_THEME=$value" opt_out "$value"
done
for host in alpine unit; do check "no systemd ($host)" no_systemd "$host"; done
for tool in python3 curl tar; do check "missing $tool" missing_tool "$tool"; done
check 'panel database not created yet' missing_database
check 'postgres panel without a DSN' postgres_without_dsn
for tool in psql pg_dump; do check "postgres panel without $tool" postgres_missing_client_tool "$tool"; done
check 'attaches to this fork by default' sqlite_happy_path
check 'honours XUI_DB_FOLDER' custom_database_folder
check 'postgres panel passes its DSN' postgres_happy_path
check 'repository and ref are overridable' custom_source
check 'dashboard on another panel stays put' already_serves_other_panel
check 'takeover moves the dashboard' takeover_moves_it
check 'recorded foreign database blocks the move' other_databases_record
check 'recorded own database is not a conflict' own_database_record_is_not_a_conflict
check 'postgres record matches the DSN' postgres_record_matches_dsn
check 'postgres record of another database blocks' postgres_record_names_another_database
check 'panel_service record wins over history.env' panel_service_wins_over_record
check 'template too old to name a panel is refused' old_template_is_refused
for mode in fail empty; do check "download $mode" download_failure "$mode"; done
check 'template installer failure only warns' installer_failure_is_a_warning
check 'postgres retry command carries the DSN' postgres_retry_command_names_the_dsn
check 'setting not applied only warns' unverified_setting
check 'unreadable setting only warns' empty_setting
check 'history port is reported' history_port_is_reported
check 'setting read through the release helper' setting_helper_from_the_release
check 'template installer is told not to restart' installer_runs_without_restarting_the_panel

printf '%s passed, %s failed\n' "$passed" "$failed"
[[ "$failed" == 0 ]]
