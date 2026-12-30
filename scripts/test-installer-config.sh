#!/usr/bin/env bash
set -Eeuo pipefail

readonly INSTALLER=deploy/install.sh
# Read by installer functions sourced dynamically below.
# shellcheck disable=SC2034
readonly CADDY_XRAY_BACKEND_PORT=9080
TEMP_DIR=$(mktemp -d)
readonly TEMP_DIR
trap 'rm -rf "$TEMP_DIR"' EXIT

fail() {
    printf 'installer config test failed: %s\n' "$*" >&2
    exit 1
}

assert_contains() {
    local file=$1 expected=$2
    grep -Fq -- "$expected" "$file" || fail "expected '$expected' in $file"
}

assert_not_contains() {
    local file=$1 unexpected=$2
    if grep -Fq -- "$unexpected" "$file"; then
        fail "did not expect '$unexpected' in $file"
    fi
}

mkdir -p "$TEMP_DIR/bin" "$TEMP_DIR/caddy"
for command_name in caddy chown chmod nginx systemctl; do
    cat > "$TEMP_DIR/bin/$command_name" <<'STUB'
#!/usr/bin/env bash
case "${0##*/}" in
    caddy)
        if [[ "${1:-}" == version ]]; then
            [[ -z "${CADDY_VERSION_OUTPUT:-}" ]] || printf '%s\n' "$CADDY_VERSION_OUTPUT"
            exit 0
        fi
        [[ "${FAIL_CADDY_VALIDATE:-no}" != yes ]] || exit 1
        # Caddy older than v2.7.0 rejects the directive it does not know.
        if [[ "${1:-}" == validate && "${CADDY_REJECTS_STREAM_CLOSE_DELAY:-no}" == yes ]] \
            && grep -q stream_close_delay "$3"; then
            exit 1
        fi
        ;;
    chown)
        [[ "${FAIL_CHOWN:-no}" != yes ]] || exit 1
        [[ -z "${CHOWN_LOG:-}" ]] || printf '%s\n' "$*" >> "$CHOWN_LOG"
        ;;
    chmod)
        [[ "${FAIL_CHMOD:-no}" != yes ]] || exit 1
        exec /bin/chmod "$@"
        ;;
    systemctl)
        case "$*" in
            'reload caddy')
                if [[ "${FAIL_CADDY_RELOAD_ONCE:-no}" == yes && ! -e "${RELOAD_COUNT_FILE:-}" ]]; then
                    : > "$RELOAD_COUNT_FILE"
                    exit 1
                fi
                ;;
            'reload nginx')
                if [[ "${FAIL_NGINX_RELOAD_ONCE:-no}" == yes && ! -e "${RELOAD_COUNT_FILE:-}" ]]; then
                    : > "$RELOAD_COUNT_FILE"
                    exit 1
                fi
                ;;
        esac
        ;;
esac
exit 0
STUB
    chmod +x "$TEMP_DIR/bin/$command_name"
done
export PATH="$TEMP_DIR/bin:$PATH"

readonly CADDY_BEGIN_MARKER='# BEGIN SlowMeet installer managed site'
# Read by installer functions sourced dynamically below.
# shellcheck disable=SC2034
readonly CADDY_END_MARKER='# END SlowMeet installer managed site'
# shellcheck disable=SC2034
domain=meet.example.com
# shellcheck disable=SC2034
app_port=8080
# shellcheck disable=SC2034
readonly CERT_DIR=/etc/slowmeet/certs

# shellcheck disable=SC1090
source <(sed -n '/^write_expected_caddyfile() {/,/^uninstall_existing_install() {/p' "$INSTALLER" | sed '$d')
# shellcheck disable=SC1090
source <(sed -n '/^detect_proxy_mode() {/,/^assert_nginx_domain_available() {/p' "$INSTALLER" | sed '$d')
# shellcheck disable=SC1090
source <(sed -n '/^mark_https_unavailable() {/,/^print_https_warning() {/p' "$INSTALLER" | sed '$d')
# shellcheck disable=SC1090
source <(sed -n '/^reload_caddy_after_config_change() {/,/^uninstall_existing_install() {/p' "$INSTALLER" | sed '$d')
# shellcheck disable=SC1090
source <(awk '/^write_nginx_site\(\) \{/ { copying=1 } copying { if (/^\[\[ -r \/etc\/os-release/) exit; print }' "$INSTALLER")

# Called by the installer functions sourced above, which shellcheck cannot see.
# shellcheck disable=SC2317
log() { :; }
caddy_https_port_conflicts() { printf '%s\n' "${HTTPS_CONFLICTS:-}"; }

# Every reverse_proxy block must keep WebSockets open across a Caddy reload
# (certificate renewal), or every call is torn down and rebuilt.
assert_reverse_proxy_stream_close_delay() {
    local file=$1
    awk '
        /^[[:space:]]*reverse_proxy[[:space:]]/ { blocks++; inside = 1; depth = 0; found = 0 }
        inside {
            if ($0 ~ /^[[:space:]]*stream_close_delay 4h$/ && depth == 1) found = 1
            depth += gsub(/\{/, "{") - gsub(/\}/, "}")
            if (depth == 0) { inside = 0; if (found) ok++ }
        }
        END { exit !(blocks > 0 && ok == blocks) }
    ' "$file" || fail "expected stream_close_delay 4h in every reverse_proxy block of $file"
}

assert_reverse_proxy_stream_close_delay deploy/caddy/Caddyfile
assert_reverse_proxy_stream_close_delay deploy/caddy/lan.Caddyfile.example

caddyfile="$TEMP_DIR/caddy/Caddyfile"
cat > "$caddyfile" <<'CADDY'
{
    email admin@example.com
}

https://other.example.com {
    respond "existing site"
}
CADDY
chmod 0600 "$caddyfile"

write_caddy_site bootstrap "$caddyfile"
[[ $(stat -c '%a' "$caddyfile") == 640 ]] || fail 'expected merged Caddyfile mode 0640'
assert_contains "$caddyfile" 'email admin@example.com'
assert_contains "$caddyfile" 'respond "existing site"'
write_caddy_site final "$caddyfile"
[[ $(grep -Fc "$CADDY_BEGIN_MARKER" "$caddyfile") -eq 1 ]] || fail 'expected one managed Caddy block'
caddy_config_matches_install "$caddyfile" || fail 'expected managed Caddy block to be recognized'
assert_reverse_proxy_stream_close_delay "$caddyfile"

cat >> "$caddyfile" <<'CADDY'

https://later.example.com {
    respond "added later"
}
CADDY
remove_caddy_site "$caddyfile"
assert_contains "$caddyfile" 'email admin@example.com'
assert_contains "$caddyfile" 'respond "existing site"'
assert_contains "$caddyfile" 'respond "added later"'
assert_not_contains "$caddyfile" "$CADDY_BEGIN_MARKER"
assert_not_contains "$caddyfile" 'https://meet.example.com'
[[ $(stat -c '%a' "$caddyfile") == 640 ]] || fail 'expected remaining Caddyfile mode 0640'

write_caddy_site final "$caddyfile"
sed 's/reverse_proxy 127.0.0.1:8080/reverse_proxy 127.0.0.1:9000/' "$caddyfile" > "$TEMP_DIR/caddy/edited"
if (remove_caddy_site "$TEMP_DIR/caddy/edited") 2>/dev/null; then
    fail 'uninstall accepted a modified managed Caddy block'
fi
assert_contains "$TEMP_DIR/caddy/edited" 'reverse_proxy 127.0.0.1:9000'

assert_no_caddy_staging_files() {
    if compgen -G "$TEMP_DIR/caddy/.Caddyfile.slowmeet.*" >/dev/null; then
        fail 'Caddy operation left staging files behind'
    fi
}

assert_caddy_failure_is_atomic() {
    local failure_name=$1 snapshot="$TEMP_DIR/caddy/before-failure"
    cp "$caddyfile" "$snapshot"
    case "$failure_name" in
        FAIL_CADDY_VALIDATE)
            if FAIL_CADDY_VALIDATE=yes write_caddy_site final "$caddyfile" 2>/dev/null; then
                fail "Caddy write unexpectedly succeeded with $failure_name"
            fi
            ;;
        FAIL_CHOWN)
            if FAIL_CHOWN=yes write_caddy_site final "$caddyfile" 2>/dev/null; then
                fail "Caddy write unexpectedly succeeded with $failure_name"
            fi
            ;;
        FAIL_CHMOD)
            if FAIL_CHMOD=yes write_caddy_site final "$caddyfile" 2>/dev/null; then
                fail "Caddy write unexpectedly succeeded with $failure_name"
            fi
            ;;
    esac
    cmp -s "$snapshot" "$caddyfile" || fail "Caddy write changed the active file after $failure_name failed"
    rm -f "$snapshot"
    assert_no_caddy_staging_files
}

assert_caddy_failure_is_atomic FAIL_CADDY_VALIDATE
assert_caddy_failure_is_atomic FAIL_CHOWN
assert_caddy_failure_is_atomic FAIL_CHMOD

cp "$caddyfile" "$TEMP_DIR/caddy/before-remove-failure"
if FAIL_CADDY_VALIDATE=yes remove_caddy_site "$caddyfile" 2>/dev/null; then
    fail 'Caddy removal unexpectedly succeeded when validation failed'
fi
cmp -s "$TEMP_DIR/caddy/before-remove-failure" "$caddyfile" \
    || fail 'Caddy removal changed the active file after validation failed'
rm -f "$TEMP_DIR/caddy/before-remove-failure"
assert_no_caddy_staging_files

cp "$caddyfile" "$TEMP_DIR/caddy/before-reload-failure"
if FAIL_CADDY_RELOAD_ONCE=yes RELOAD_COUNT_FILE="$TEMP_DIR/caddy/reload-failed" \
    remove_caddy_site "$caddyfile" 2>/dev/null; then
    fail 'Caddy removal unexpectedly succeeded when its reload failed'
fi
cmp -s "$TEMP_DIR/caddy/before-reload-failure" "$caddyfile" \
    || fail 'Caddy removal did not restore the original file after reload failure'
caddy_config_matches_install "$caddyfile" \
    || fail 'Caddy config was not recognized after reload rollback'
rm -f "$TEMP_DIR/caddy/before-reload-failure" "$TEMP_DIR/caddy/reload-failed"
assert_no_caddy_staging_files
remove_caddy_site "$caddyfile"
assert_not_contains "$caddyfile" "$CADDY_BEGIN_MARKER"

write_expected_caddyfile final yes > "$TEMP_DIR/caddy/legacy"
caddy_config_matches_install "$TEMP_DIR/caddy/legacy" || fail 'legacy Caddy configuration was not recognized'
remove_caddy_site "$TEMP_DIR/caddy/legacy"
assert_contains "$TEMP_DIR/caddy/legacy" 'respond 404'

# Installs written before stream_close_delay existed must still be recognized,
# so an update replaces their block instead of refusing it as hand-edited.
for previous_mode in direct xray http-only; do
    caddy_tls_mode=$previous_mode
    previous_caddyfile="$TEMP_DIR/caddy/previous-$previous_mode"
    {
        cat <<'CADDY'
https://other.example.com {
    respond "existing site"
}

CADDY
        write_caddy_managed_block final | grep -v 'stream_close_delay'
    } > "$previous_caddyfile"
    assert_not_contains "$previous_caddyfile" 'stream_close_delay'
    caddy_config_matches_install "$previous_caddyfile" \
        || fail "previous $previous_mode managed Caddy block was not recognized"
    write_caddy_site final "$previous_caddyfile"
    [[ $(grep -Fc "$CADDY_BEGIN_MARKER" "$previous_caddyfile") -eq 1 ]] \
        || fail "expected one managed Caddy block after upgrading previous $previous_mode block"
    assert_contains "$previous_caddyfile" 'respond "existing site"'
    assert_reverse_proxy_stream_close_delay "$previous_caddyfile"

    # Uninstall must also remove a previous block and keep the operator's site.
    {
        cat <<'CADDY'
https://other.example.com {
    respond "existing site"
}

CADDY
        write_caddy_managed_block final | grep -v 'stream_close_delay'
    } > "$previous_caddyfile"
    remove_caddy_site "$previous_caddyfile"
    assert_contains "$previous_caddyfile" 'respond "existing site"'
    assert_not_contains "$previous_caddyfile" "$CADDY_BEGIN_MARKER"
    assert_not_contains "$previous_caddyfile" 'reverse_proxy'

    write_expected_caddyfile final yes | grep -v 'stream_close_delay' > "$previous_caddyfile"
    caddy_config_matches_install "$previous_caddyfile" \
        || fail "previous $previous_mode legacy Caddyfile was not recognized"
    write_caddy_site final "$previous_caddyfile"
    assert_reverse_proxy_stream_close_delay "$previous_caddyfile"
done
caddy_tls_mode=direct

write_caddy_site final "$TEMP_DIR/caddy/hand-edited"
sed 's/stream_close_delay 4h/stream_close_delay 1m/' "$TEMP_DIR/caddy/hand-edited" > "$TEMP_DIR/caddy/hand-edited.tmp"
mv "$TEMP_DIR/caddy/hand-edited.tmp" "$TEMP_DIR/caddy/hand-edited"
if caddy_config_matches_install "$TEMP_DIR/caddy/hand-edited"; then
    fail 'a hand-edited stream_close_delay was accepted as installer-managed'
fi

# A managed block exactly as the installer wrote it before stream_close_delay
# was added (git show a49681d:deploy/install.sh, direct TLS, final phase). It
# is frozen here, not derived from the current template, so a later template
# edit that breaks recognition of real older installs fails this test.
write_frozen_pre_stream_close_delay_caddyfile() {
    cat <<'CADDY'
https://other.example.com {
    respond "existing site"
}

# BEGIN SlowMeet installer managed site
http://meet.example.com {
    root * /var/www/letsencrypt
    route {
        handle /.well-known/acme-challenge/* {
            file_server
        }
        redir https://{host}{uri} permanent
    }
}

https://meet.example.com {
    tls /etc/slowmeet/certs/fullchain.pem /etc/slowmeet/certs/privkey.pem
    route {
        handle /.well-known/acme-challenge/* {
            root * /var/www/letsencrypt
            file_server
        }
        handle {
            reverse_proxy 127.0.0.1:8080 {
                transport http {
                    keepalive 2m
                }
            }
        }
    }
}
# END SlowMeet installer managed site
CADDY
}

frozen_caddyfile="$TEMP_DIR/caddy/frozen-a49681d"
write_frozen_pre_stream_close_delay_caddyfile > "$frozen_caddyfile"
caddy_config_matches_install "$frozen_caddyfile" \
    || fail 'the frozen pre-stream_close_delay managed Caddy block was not recognized'
write_caddy_site final "$frozen_caddyfile"
[[ $(grep -Fc "$CADDY_BEGIN_MARKER" "$frozen_caddyfile") -eq 1 ]] \
    || fail 'expected one managed Caddy block after upgrading the frozen block'
assert_contains "$frozen_caddyfile" 'respond "existing site"'
assert_reverse_proxy_stream_close_delay "$frozen_caddyfile"

write_frozen_pre_stream_close_delay_caddyfile > "$frozen_caddyfile"
remove_caddy_site "$frozen_caddyfile"
assert_contains "$frozen_caddyfile" 'respond "existing site"'
assert_not_contains "$frozen_caddyfile" "$CADDY_BEGIN_MARKER"
assert_not_contains "$frozen_caddyfile" 'https://meet.example.com'

# Updates never upgrade Caddy. One older than v2.7.0 rejects stream_close_delay,
# so it gets the previous template revision and one warning line instead of a
# stuck update.
[[ $(CADDY_VERSION_OUTPUT='v2.11.9 h1:abcdef=' installed_caddy_version) == 2.11.9 ]] \
    || fail 'expected the release build version to parse as 2.11.9'
[[ $(CADDY_VERSION_OUTPUT='2.6.2' installed_caddy_version) == 2.6.2 ]] \
    || fail 'expected the distribution build version to parse as 2.6.2'
[[ -z $(CADDY_VERSION_OUTPUT='unknown' installed_caddy_version) ]] \
    || fail 'expected an unparseable Caddy version to print nothing'
for supported_version in 2.7.0 2.11.9 3.0.0 ''; do
    caddy_version_supports_stream_close_delay "$supported_version" \
        || fail "expected Caddy '$supported_version' to keep stream_close_delay"
done
for old_version in 2.6.2 2.0.0 1.0.4; do
    if caddy_version_supports_stream_close_delay "$old_version"; then
        fail "expected Caddy $old_version to get the previous template revision"
    fi
done

old_caddy_caddyfile="$TEMP_DIR/caddy/old-caddy"
old_caddy_warnings="$TEMP_DIR/caddy/old-caddy-warnings"
for old_caddy_mode in direct xray http-only; do
    caddy_tls_mode=$old_caddy_mode
    write_caddy_site final "$old_caddy_caddyfile"
    assert_reverse_proxy_stream_close_delay "$old_caddy_caddyfile"
    (
        # shellcheck disable=SC2317
        log() { printf '[slowmeet] %s\n' "$*"; }
        CADDY_VERSION_OUTPUT=2.6.2 CADDY_REJECTS_STREAM_CLOSE_DELAY=yes \
            write_caddy_site final "$old_caddy_caddyfile"
    ) 2> "$old_caddy_warnings" \
        || fail "the $old_caddy_mode Caddy block was not written for Caddy 2.6.2"
    assert_not_contains "$old_caddy_caddyfile" 'stream_close_delay'
    [[ $(grep -c 'WARNING: Caddy 2.6.2 is older than v2.7.0' "$old_caddy_warnings") -eq 1 ]] \
        || fail "expected one Caddy upgrade warning for the $old_caddy_mode block"
    caddy_config_matches_install "$old_caddy_caddyfile" \
        || fail "the $old_caddy_mode block written for Caddy 2.6.2 was not recognized"
    CADDY_VERSION_OUTPUT='v2.11.9 h1:abcdef=' write_caddy_site final "$old_caddy_caddyfile" 2> "$old_caddy_warnings"
    assert_reverse_proxy_stream_close_delay "$old_caddy_caddyfile"
    [[ ! -s "$old_caddy_warnings" ]] || fail 'Caddy v2.11.9 should not print an upgrade warning'
    rm -f "$old_caddy_caddyfile"
done
caddy_tls_mode=direct

NGINX_SITE="$TEMP_DIR/nginx/slowmeet.conf"
mkdir -p "$(dirname "$NGINX_SITE")"
# Read by ensure_nginx_ipv6_listeners, sourced dynamically above.
# shellcheck disable=SC2034
proxy_mode=nginx
cat > "$NGINX_SITE" <<'NGINX'
# Managed by SlowMeet installer
server {
    listen 80;
    listen [::]:80;
    server_name unrelated.example.com;
}
server {
    listen 80;
    server_name untouched.example.com;
}
server {
    listen 80;
    server_name meet.example.com;
}
server {
    listen 443 ssl;
    server_name meet.example.com;
}
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name another-unrelated.example.com;
}
NGINX
cp "$NGINX_SITE" "$TEMP_DIR/nginx/before-reload-failure.conf"
# Invoked by ensure_nginx_ipv6_listeners, sourced dynamically above.
# shellcheck disable=SC2317,SC2329
ipv6_stack_available() { return 0; }
if FAIL_NGINX_RELOAD_ONCE=yes RELOAD_COUNT_FILE="$TEMP_DIR/nginx/reload-failed" \
    ensure_nginx_ipv6_listeners 2>/dev/null; then
    fail 'Nginx IPv6 migration unexpectedly succeeded when its reload failed'
fi
cmp -s "$TEMP_DIR/nginx/before-reload-failure.conf" "$NGINX_SITE" \
    || fail 'Nginx migration did not restore the original file after reload failure'
if compgen -G "$TEMP_DIR/nginx/.slowmeet-nginx*" >/dev/null; then
    fail 'Nginx migration left temporary files after reload rollback'
fi
rm -f "$TEMP_DIR/nginx/reload-failed"
ensure_nginx_ipv6_listeners
cat > "$TEMP_DIR/nginx/expected.conf" <<'NGINX'
# Managed by SlowMeet installer
server {
    listen 80;
    listen [::]:80;
    server_name unrelated.example.com;
}
server {
    listen 80;
    server_name untouched.example.com;
}
server {
    listen 80;
    listen [::]:80;
    server_name meet.example.com;
}
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name meet.example.com;
}
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name another-unrelated.example.com;
}
NGINX
cmp -s "$TEMP_DIR/nginx/expected.conf" "$NGINX_SITE" \
    || fail 'IPv6 migration did not target the SlowMeet HTTP and HTTPS blocks only'

cp "$NGINX_SITE" "$TEMP_DIR/nginx/with-ipv6.conf"
# Invoked by ensure_nginx_ipv6_listeners, sourced dynamically above.
# shellcheck disable=SC2317,SC2329
ipv6_stack_available() { return 1; }
ensure_nginx_ipv6_listeners
cmp -s "$NGINX_SITE" "$TEMP_DIR/nginx/with-ipv6.conf" || fail 'IPv6-disabled update changed the Nginx configuration'

caddy_tls_mode=http-only
write_nginx_site
assert_contains "$NGINX_SITE" 'proxy_pass http://127.0.0.1:8080;'
assert_contains "$NGINX_SITE" 'proxy_set_header X-Forwarded-Proto http;'
assert_not_contains "$NGINX_SITE" 'listen 443 ssl;'
assert_not_contains "$NGINX_SITE" 'return 301 https://'

sed -n '/^report_unexpected_error() {/,/^}/p' "$INSTALLER" > "$TEMP_DIR/error-trap.sh"
set +e
bash -c 'set -Eeuo pipefail; source "$1"; trap report_unexpected_error ERR; false' _ "$TEMP_DIR/error-trap.sh" \
    > "$TEMP_DIR/error-trap-output" 2>&1
trap_status=$?
set -e
[[ "$trap_status" -eq 1 ]] || fail "unexpected-error trap exited with $trap_status instead of 1"
grep -Eq 'command failed near line [0-9]+ \(exit 1\)\.' "$TEMP_DIR/error-trap-output" \
    || fail 'unexpected-error trap did not report the failing line and status'
assert_not_contains "$TEMP_DIR/error-trap-output" 'false'

caddy_tls_mode=xray
caddyfile="$TEMP_DIR/caddy/xray-Caddyfile"
write_caddy_site final "$caddyfile"
caddy_config_matches_install "$caddyfile" || fail 'expected Xray backend Caddy config to be recognized'
assert_contains "$caddyfile" 'http://meet.example.com:9080'
assert_contains "$caddyfile" 'bind 127.0.0.1'
assert_contains "$caddyfile" 'header_up X-Forwarded-Proto https'
assert_not_contains "$caddyfile" 'https://meet.example.com {'
assert_reverse_proxy_stream_close_delay "$caddyfile"

caddy_tls_mode=direct
write_caddy_site final "$caddyfile"
caddy_config_matches_install "$caddyfile" || fail 'expected Xray-to-direct Caddy config migration to be recognized'
assert_contains "$caddyfile" 'https://meet.example.com {'
assert_not_contains "$caddyfile" 'http://meet.example.com:9080'
assert_reverse_proxy_stream_close_delay "$caddyfile"

caddy_tls_mode=http-only
write_caddy_site final "$caddyfile"
assert_contains "$caddyfile" 'http://meet.example.com {'
assert_contains "$caddyfile" 'reverse_proxy 127.0.0.1:8080'
assert_not_contains "$caddyfile" 'https://meet.example.com {'
assert_not_contains "$caddyfile" 'redir https://'
caddy_config_matches_install "$caddyfile" || fail 'expected HTTP-only Caddy config to be recognized'
assert_reverse_proxy_stream_close_delay "$caddyfile"

caddy_tls_mode=direct
https_reason=
HTTPS_CONFLICTS='nipovpn (PID 301)'
export HTTPS_CONFLICTS
FAIL_CADDY_RELOAD_ONCE=yes
RELOAD_COUNT_FILE="$TEMP_DIR/caddy/reload-failed"
export FAIL_CADDY_RELOAD_ONCE RELOAD_COUNT_FILE
activate_caddy_site final "$caddyfile"
[[ "$caddy_tls_mode" == http-only ]] || fail 'a Caddy 443 bind failure did not select HTTP-only mode'
[[ "$https_reason" == 'Caddy could not bind TCP port 443 because it is held by nipovpn (PID 301).' ]] \
    || fail 'a Caddy 443 bind failure did not retain its cause'
assert_not_contains "$caddyfile" 'redir https://'
unset FAIL_CADDY_RELOAD_ONCE RELOAD_COUNT_FILE HTTPS_CONFLICTS

caddy_tls_mode=direct
https_reason=
FAIL_CADDY_RELOAD_ONCE=yes
RELOAD_COUNT_FILE="$TEMP_DIR/caddy/unrelated-reload-failed"
export FAIL_CADDY_RELOAD_ONCE RELOAD_COUNT_FILE
if caddy_err=$( (HTTPS_CONFLICTS=; activate_caddy_site final "$caddyfile") 2>&1 >/dev/null ); then
    fail 'a Caddy activation failure without a 443 conflict was accepted'
fi
case "$caddy_err" in
    *'for a reason other than a TCP port 443 conflict'*) ;;
    *) fail "a Caddy activation failure without a 443 conflict did not report that reason: $caddy_err" ;;
esac
unset FAIL_CADDY_RELOAD_ONCE RELOAD_COUNT_FILE

# COMPOSE_FILE in the install directory's .env makes every installer Compose
# call use the operator's override files (e.g. host networking) without -f.
# shellcheck source=/dev/null
source <(sed -n '/^compose_file_is_configured() {/,/^wait_for_updated_service() {/p' "$INSTALLER" | sed '$d' \
    | awk '/^compose_file_is_configured\(\) \{/ { copying=1 } copying { print } copying && /^\)$/ { exit }')
INSTALL_DIR="$TEMP_DIR/install"
mkdir -p "$INSTALL_DIR"
cat > "$TEMP_DIR/bin/docker" <<'DOCKER'
#!/usr/bin/env bash
printf '%s\n' "$*" > "$DOCKER_ARGS_FILE"
DOCKER
chmod +x "$TEMP_DIR/bin/docker"
export DOCKER_ARGS_FILE="$TEMP_DIR/docker-args"
container_engine=docker
: > "$INSTALL_DIR/.env"
PATH="$TEMP_DIR/bin:$PATH" compose up -d
assert_contains "$DOCKER_ARGS_FILE" "compose -f $INSTALL_DIR/docker-compose.yml up -d"
printf 'COMPOSE_FILE=\n' > "$INSTALL_DIR/.env"
PATH="$TEMP_DIR/bin:$PATH" compose up -d
assert_contains "$DOCKER_ARGS_FILE" "compose -f $INSTALL_DIR/docker-compose.yml up -d"
printf 'HTTP_PUBLISH_PORT=1111\nCOMPOSE_FILE=docker-compose.yml:deploy/compose.host-network.yml\n' > "$INSTALL_DIR/.env"
PATH="$TEMP_DIR/bin:$PATH" compose up -d --build
assert_not_contains "$DOCKER_ARGS_FILE" ' -f '
assert_contains "$DOCKER_ARGS_FILE" 'compose up -d --build'
# The single quotes are deliberate: this matches the installer's literal source.
# shellcheck disable=SC2016
grep -Fq '"http://$h:${HTTP_ADDR##*:}/ready"' "$INSTALLER" \
    || fail 'the readiness check must probe /ready on the port the app listens on, not a fixed 8080'

# The installer chooses host networking by itself only where it is safe, and
# records it as COMPOSE_FILE so later runs keep it.
# shellcheck source=/dev/null
source <(sed -n '/^read_env_value() {/,/^set_admin_password() {/p' "$INSTALLER" | sed '$d')
log() { :; }
for supported in 2.24.0 v2.24.5 2.39.1 5.0.2 v3.0.0; do
    compose_version_supports_reset "$supported" || fail "Compose $supported should support the override file"
done
for unsupported in 2.23.3 v2.9.0 1.29.2 '' unknown; do
    if compose_version_supports_reset "$unsupported"; then
        fail "Compose '$unsupported' must not be treated as supporting the override file"
    fi
done
ENV_FILE="$INSTALL_DIR/.env"
mkdir -p "$INSTALL_DIR/deploy"
: > "$INSTALL_DIR/deploy/compose.host-network.yml"
cat > "$TEMP_DIR/bin/ip" <<'IP'
#!/usr/bin/env bash
printf '2: eth0    inet 203.0.113.7/24 brd 203.0.113.255 scope global eth0\n'
printf '3: docker0    inet 172.17.0.1/16 scope global docker0\n'
IP
cat > "$TEMP_DIR/bin/docker" <<'DOCKER'
#!/usr/bin/env bash
if [[ "$*" == "compose version --short" ]]; then printf '%s\n' "${FAKE_COMPOSE_VERSION:-2.39.1}"; fi
DOCKER
chmod +x "$TEMP_DIR/bin/ip" "$TEMP_DIR/bin/docker"
host_network_choice() {
    # $1: .env contents, $2: container engine, $3: Compose version
    printf '%b' "$1" > "$ENV_FILE"
    container_engine=$2
    PATH="$TEMP_DIR/bin:$PATH" FAKE_COMPOSE_VERSION=$3 enable_host_network_if_supported
    read_env_value COMPOSE_FILE
}
[[ "$(host_network_choice 'ICE_PUBLIC_IP=203.0.113.7\n' docker 2.39.1)" == docker-compose.yml:deploy/compose.host-network.yml ]] \
    || fail 'a Docker host that owns its public IPv4 should get host networking'
[[ -z "$(host_network_choice 'ICE_PUBLIC_IP=198.51.100.9\n' docker 2.39.1)" ]] \
    || fail 'a host behind NAT (public IPv4 not on an interface) must keep the bridge network'
[[ -z "$(host_network_choice 'ICE_PUBLIC_IP=203.0.113.7\n' docker 2.20.0)" ]] \
    || fail 'an old Docker Compose must keep the bridge network'
[[ -z "$(host_network_choice 'ICE_PUBLIC_IP=203.0.113.7\n' podman 2.39.1)" ]] \
    || fail 'Podman installs must keep their network setup'
[[ "$(host_network_choice 'ICE_PUBLIC_IP=203.0.113.7\nCOMPOSE_FILE=docker-compose.yml\n' docker 2.39.1)" == docker-compose.yml ]] \
    || fail "an operator's COMPOSE_FILE must never be overridden"
[[ -z "$(host_network_choice 'ICE_PUBLIC_IP=\n' docker 2.39.1)" ]] \
    || fail 'without a public IPv4 the bridge network stays'
# The relay override is added after the network choice and keeps it: the
# host-network file stays last, so its `!reset` drops the relay's published
# ports. (scripts/test-installer-turn-relay.sh covers the TURN relay setup.)
relay_after_host_network() {
    # $1: .env contents, $2: Compose version
    printf '%b' "$1" > "$ENV_FILE"
    # Read by the installer functions sourced above.
    # shellcheck disable=SC2034
    container_engine=docker
    PATH="$TEMP_DIR/bin:$PATH" FAKE_COMPOSE_VERSION=$2 enable_host_network_if_supported
    : > "$INSTALL_DIR/deploy/compose.turn.yml"
    enable_relay_compose_override
    read_env_value COMPOSE_FILE
}
[[ "$(relay_after_host_network 'ICE_PUBLIC_IP=203.0.113.7\n' 2.39.1)" \
    == docker-compose.yml:deploy/compose.turn.yml:deploy/compose.host-network.yml ]] \
    || fail 'a host-network installation with TURN must list the relay override before the host-network one'
[[ "$(relay_after_host_network 'ICE_PUBLIC_IP=198.51.100.9\n' 2.39.1)" == docker-compose.yml:deploy/compose.turn.yml ]] \
    || fail 'a bridge-network installation with TURN must publish the relay ports through its override'
[[ "$(relay_after_host_network 'ICE_PUBLIC_IP=203.0.113.7\n' 2.20.0)" == docker-compose.yml:deploy/compose.turn.yml ]] \
    || fail 'an old Docker Compose must keep the bridge network and still get the relay override'

# An update refreshes an existing renewal hook, whose TURN part changes with
# the relay (certificate owner, nothing to signal).
update_path=$(sed -n '/Updating the existing SlowMeet checkout/,/write_podman_service/p' "$INSTALLER")
# shellcheck disable=SC2016
if ! grep -Fq 'if [[ -f "$CERT_HOOK" ]]; then' <<<"$update_path" || ! grep -Fq 'write_cert_hook' <<<"$update_path"; then
    fail 'an update must refresh an existing renewal hook'
fi

# --- An operator's own sites, and an SNI router in front of Caddy -------------
#
# A host can carry more than SlowMeet: here a second site that only answers
# ACME challenges for a TURN host name, and HAProxy on TCP 443 that routes by
# SNI and forwards web traffic to Caddy on another port (https_port). An
# update must still know which domain is SlowMeet's, and must not take the
# working HTTPS site down to HTTP because "port 443 is taken".

# shellcheck disable=SC1090
source <(sed -n '/^load_legacy_install_settings() {/,/^}/p' "$INSTALLER")
# The real one from here on; the checks above use a stub.
# shellcheck disable=SC1090
source <(sed -n '/^caddy_https_port_conflicts() {/,/^}/p' "$INSTALLER")
# shellcheck disable=SC1090
source <(sed -n '/^xray_https_port_443_is_active() {/,/^}/p' "$INSTALLER")
declare -F load_legacy_install_settings caddy_https_port caddy_https_port_conflicts xray_https_port_443_is_active >/dev/null \
    || fail 'the installer no longer defines the proxy detection functions'

# Listeners per port, as `ss -H -ltnp "sport = :PORT"` prints them.
declare -A LISTENERS=()
# ss and systemctl stand in for the real commands; the installer functions
# under test call them, nothing in this file does.
# shellcheck disable=SC2317
ss() {
    local port=${*: -1}
    port=${port##*:}
    [[ -z "${LISTENERS[$port]:-}" ]] || printf '%s\n' "${LISTENERS[$port]}"
}
# shellcheck disable=SC2317
systemctl() {
    if [[ "$*" == 'show -p MainPID --value caddy' ]]; then
        printf '4242\n'
        return 0
    fi
    command systemctl "$@"
}

fronted="$TEMP_DIR/caddy/Caddyfile.fronted"
cat > "$fronted" <<'CADDY'
{
	https_port 9443
	servers :9443 {
		listener_wrappers {
			proxy_protocol {
				allow 127.0.0.1/32
			}
			tls
		}
	}
}

http://turn.example.com {
    handle /.well-known/acme-challenge/* {
        root * /var/www/letsencrypt
        file_server
    }
}
CADDY
domain=meet.example.com
app_port=8080
caddy_tls_mode=direct
write_caddy_site final "$fronted"
assert_contains "$fronted" 'http://turn.example.com {'
assert_contains "$fronted" 'https://meet.example.com {'
fronted_before=$(cat "$fronted")

[[ "$(caddy_https_port "$fronted")" == 9443 ]] || fail 'the https_port global option was not read'
[[ "$(caddy_https_port "$caddyfile")" == 443 ]] || fail 'a Caddyfile without https_port serves HTTPS on 443'
[[ "$(caddy_https_port "$TEMP_DIR/caddy/absent")" == 443 ]] || fail 'a missing Caddyfile means the default HTTPS port'

# The domain comes from the managed block, not from the operator's sites.
NGINX_SITE="$TEMP_DIR/nginx/absent.conf"
ENV_FILE="$TEMP_DIR/absent.env"
INSTALL_DIR="$TEMP_DIR/absent-install"
domain=''
app_port=''
load_legacy_install_settings "$fronted"
[[ "$proxy_mode" == caddy && "$domain" == meet.example.com && "$app_port" == 8080 ]] \
    || fail "an operator's site next to the managed block hid the SlowMeet domain: domain=$domain port=$app_port"

# Without the managed block nothing says which site is SlowMeet's.
printf 'http://a.example.com {\n}\nhttp://b.example.com {\n}\n' > "$TEMP_DIR/caddy/Caddyfile.two-sites"
if (load_legacy_install_settings "$TEMP_DIR/caddy/Caddyfile.two-sites") 2>/dev/null; then
    fail 'two unmarked sites must still stop an update as ambiguous'
fi
# A block that was cut in half is not trusted either.
grep -Fxv "$CADDY_END_MARKER" "$fronted" > "$TEMP_DIR/caddy/Caddyfile.half-block"
if (load_legacy_install_settings "$TEMP_DIR/caddy/Caddyfile.half-block") 2>/dev/null; then
    fail 'a managed block without its end marker must stop an update'
fi

# HAProxy on 443 is no conflict for a Caddy that serves HTTPS on 9443 ...
LISTENERS[443]='LISTEN 0 4096 *:443 *:* users:(("haproxy",pid=99,fd=6))'
LISTENERS[9443]='LISTEN 0 4096 *:9443 *:* users:(("caddy",pid=4242,fd=7))'
[[ -z "$(caddy_https_port_conflicts caddy "$fronted")" ]] \
    || fail "a router on 443 was reported as a conflict for Caddy on 9443: $(caddy_https_port_conflicts caddy "$fronted")"
domain=meet.example.com
app_port=8080
proxy_mode=caddy
caddy_tls_mode=direct
https_reason=
detect_caddy_tls_mode "$fronted"
[[ "$caddy_tls_mode" == direct && -z "$https_reason" ]] \
    || fail "an update behind an SNI router would turn HTTPS off: mode=$caddy_tls_mode reason=$https_reason"
# ... and the update writes the Caddyfile back as it was (but for the blank
# line that separates the managed block from what precedes it).
write_caddy_site final "$fronted"
[[ "$(grep -v '^$' "$fronted")" == "$(grep -v '^$' <<<"$fronted_before")" ]] \
    || fail 'an update changed a Caddyfile it had nothing to change in'

# ... but something else on Caddy's own HTTPS port is.
LISTENERS[9443]='LISTEN 0 4096 *:9443 *:* users:(("nipovpn",pid=301,fd=7))'
[[ "$(caddy_https_port_conflicts caddy "$fronted")" == 'nipovpn (PID 301)' ]] \
    || fail 'a foreign listener on the configured HTTPS port was not reported'
caddy_tls_mode=direct
detect_caddy_tls_mode "$fronted"
[[ "$caddy_tls_mode" == http-only && "$https_reason" == 'TCP port 9443 is already in use by nipovpn (PID 301).' ]] \
    || fail "a conflict on the configured HTTPS port was not named: mode=$caddy_tls_mode reason=$https_reason"

# Without https_port everything is as before: 443 is Caddy's, and a foreign
# listener there turns HTTPS off. Nginx always serves on 443.
LISTENERS[9443]=''
[[ "$(caddy_https_port_conflicts caddy "$caddyfile")" == 'haproxy (PID 99)' ]] \
    || fail 'a foreign listener on 443 must stay a conflict for a default Caddy'
[[ "$(caddy_https_port_conflicts nginx "$fronted")" == 'haproxy (PID 99)' ]] \
    || fail 'Nginx serves HTTPS on 443 whatever a Caddyfile says'
caddy_tls_mode=direct
https_reason=
detect_caddy_tls_mode "$caddyfile"
[[ "$caddy_tls_mode" == http-only && "$https_reason" == 'TCP port 443 is already in use by haproxy (PID 99).' ]] \
    || fail "a conflict on 443 was not kept for a default Caddy: mode=$caddy_tls_mode reason=$https_reason"
unset -f ss systemctl

# Camera simulcast stays off: the shipped example, and the fresh install that
# copies it, both switch it off explicitly.
grep -qx 'SIMULCAST_ENABLED=false' .env.example \
    || fail '.env.example must ship SIMULCAST_ENABLED=false'
grep -qx 'set_env SIMULCAST_ENABLED false' "$INSTALLER" \
    || fail 'a fresh install must write SIMULCAST_ENABLED=false'

# An install made while 443 was busy wrote root-only certificate copies for an
# HTTP-only Caddy. An update that turns HTTPS on must let Caddy read them, or
# Caddy fails to start on "permission denied" and the site goes down.
# shellcheck disable=SC1090
source <(sed -n '/^ensure_caddy_cert_access() {/,/^}/p' "$INSTALLER")
cert_parent="$TEMP_DIR/etc-slowmeet"
cert_copy_dir="$cert_parent/certs"
mkdir -p "$cert_copy_dir"
printf 'chain\n' > "$cert_copy_dir/fullchain.pem"
printf 'key\n' > "$cert_copy_dir/privkey.pem"
/bin/chmod 0750 "$cert_parent" "$cert_copy_dir"
/bin/chmod 0600 "$cert_copy_dir/fullchain.pem" "$cert_copy_dir/privkey.pem"
export CHOWN_LOG="$TEMP_DIR/chown.log"
proxy_mode=caddy

caddy_tls_mode=http-only
: > "$CHOWN_LOG"
ensure_caddy_cert_access "$cert_copy_dir"
[[ ! -s "$CHOWN_LOG" && $(stat -c '%a' "$cert_copy_dir/privkey.pem") == 600 ]] \
    || fail 'an HTTP-only Caddy update changed the certificate copies'

caddy_tls_mode=direct
ensure_caddy_cert_access "$cert_copy_dir"
for path in "$cert_parent" "$cert_copy_dir" "$cert_copy_dir/fullchain.pem" "$cert_copy_dir/privkey.pem"; do
    grep -Fqx "root:caddy $path" "$CHOWN_LOG" || fail "a direct-TLS update did not give $path to the caddy group"
done
[[ $(stat -c '%a' "$cert_parent") == 710 && $(stat -c '%a' "$cert_copy_dir") == 750 \
    && $(stat -c '%a' "$cert_copy_dir/fullchain.pem") == 640 \
    && $(stat -c '%a' "$cert_copy_dir/privkey.pem") == 640 ]] \
    || fail 'a direct-TLS update left the certificate copies unreadable by the caddy group'
[[ $(cat "$cert_copy_dir/privkey.pem") == key ]] || fail 'a direct-TLS update changed the certificate contents'

proxy_mode=nginx
: > "$CHOWN_LOG"
ensure_caddy_cert_access "$cert_copy_dir"
[[ ! -s "$CHOWN_LOG" ]] || fail 'an Nginx update gave the certificate copies to the caddy group'

ln -s "$cert_copy_dir" "$TEMP_DIR/linked-certs"
proxy_mode=caddy
if (ensure_caddy_cert_access "$TEMP_DIR/linked-certs") 2>/dev/null; then
    fail 'a symlinked certificate directory was accepted'
fi
unset CHOWN_LOG

sed -n '/^update_existing_install() {/,/^}/p' "$INSTALLER" | grep -A1 -x '        ensure_caddy_cert_access' \
    | grep -qx '        activate_caddy_site final' \
    || fail 'an update must let Caddy read its certificates right before activating the final site'

# --- Updates while calls are in progress --------------------------------------
#
# The update runs against fake git, docker, curl, and sleep commands that
# record every call in one log, with the installer's other steps (proxy, TLS,
# state file, getting the image) stubbed out. The fake docker answers /metrics with
# the next count from a queue, so a test decides how many participants each
# check sees.

update_root="$TEMP_DIR/update"
mkdir -p "$update_root/bin"
export UPDATE_CALLS="$update_root/calls" UPDATE_PARTICIPANTS="$update_root/participants"
readonly OLD_REF=1111111111111111111111111111111111111111
readonly NEW_REF=2222222222222222222222222222222222222222
export OLD_REF NEW_REF

cat > "$update_root/bin/docker" <<'DOCKER'
#!/usr/bin/env bash
printf 'docker %s\n' "$*" >> "$UPDATE_CALLS"
case " $* " in
    *' compose version '*) ;;
    *' exec -T slowmeet '*)
        # One count per /metrics read; the last one stays. "down" means the
        # app does not answer.
        count=$(head -n 1 "$UPDATE_PARTICIPANTS")
        if (($(wc -l < "$UPDATE_PARTICIPANTS") > 1)); then
            sed -i 1d "$UPDATE_PARTICIPANTS"
        fi
        [[ -n "$count" && "$count" != down ]] || exit 1
        printf '# TYPE slowmeet_active_participants gauge\nslowmeet_active_participants %s\nslowmeet_peer_connections 9\n' "$count"
        ;;
    *' ps -q slowmeet '*) [[ "${FAKE_NO_CONTAINER:-no}" == yes ]] || printf 'c0ffee\n' ;;
    *' inspect --format {{.Image}} c0ffee '*) printf 'sha256:0123abcd\n' ;;
    *' inspect --format {{.Config.Image}} c0ffee '*) printf 'localhost/slowmeet:local\n' ;;
    *' image inspect '*'image.revision'*' sha256:0123abcd '*) printf '%s\n' "${FAKE_RUNNING_REF-$OLD_REF}" ;;
    *' images --format '*) printf '%s\n' ${FAKE_IMAGES:-} ;;
esac
exit 0
DOCKER
cat > "$update_root/bin/git" <<'GIT'
#!/usr/bin/env bash
printf 'git %s\n' "$*" >> "$UPDATE_CALLS"
case "$*" in
    *' checkout -B master FETCH_HEAD') : > "$UPDATE_CALLS.moved" ;;
    *' rev-parse HEAD')
        if [[ -e "$UPDATE_CALLS.moved" ]]; then
            printf '%s\n' "$NEW_REF"
        else
            printf '%s\n' "${FAKE_HEAD:-$OLD_REF}"
        fi
        ;;
    *' rev-parse FETCH_HEAD') printf '%s\n' "${FAKE_FETCH_HEAD:-$NEW_REF}" ;;
esac
exit 0
GIT
cat > "$update_root/bin/curl" <<'CURL'
#!/usr/bin/env bash
printf 'curl %s\n' "$*" >> "$UPDATE_CALLS"
[[ -n "${FAKE_CURL_METRICS:-}" ]] || exit 7
printf '%s\n' "$FAKE_CURL_METRICS"
CURL
cat > "$update_root/bin/sleep" <<'SLEEP'
#!/usr/bin/env bash
printf 'sleep %s\n' "$*" >> "$UPDATE_CALLS"
SLEEP
chmod +x "$update_root/bin/"*

# shellcheck disable=SC1090
source <(sed -n '/^validate_slowmeet_ref() {/,/^write_expected_caddyfile() {/p' "$INSTALLER" | sed '$d')
declare -F validate_slowmeet_ref fetch_slowmeet_source active_participant_count wait_for_no_active_participants \
    tag_rollback_image prune_rollback_images rollback_command update_existing_install >/dev/null \
    || fail 'the installer no longer defines the update safety functions'

update_install="$update_root/install"
reset_update_install() {
    # $1: the ADMIN_PASSWORD line of .env
    rm -rf "$update_install"
    mkdir -p "$update_install"
    printf '%s\n' "${1-ADMIN_PASSWORD='admin-secret-4821'}" MEETING_PASSWORD=meeting-secret-7354 \
        ICE_PUBLIC_IP=203.0.113.7 TURN_URLS=turn:meet.example.com:3478 > "$update_install/.env"
}

# run_update QUEUE [ADMIN_PASSWORD line]: runs update_existing_install with the
# participant counts QUEUE (one per /metrics read) and the environment the
# caller exports; its output goes to $update_out and every command it ran to
# $UPDATE_CALLS.
update_out="$update_root/out"
run_update() {
    reset_update_install "${2-ADMIN_PASSWORD='admin-secret-4821'}"
    : > "$UPDATE_CALLS"
    rm -f "$UPDATE_CALLS.moved"
    tr ' ' '\n' <<<"$1" > "$UPDATE_PARTICIPANTS"
    # The sourced installer functions read these variables.
    # shellcheck disable=SC2034
    (
        # Stubs for steps covered elsewhere, and the installer's own fail().
        # shellcheck disable=SC2317
        {
            fail() { printf '[slowmeet] ERROR: %s\n' "$*" >&2; exit 1; }
            log() { printf '[slowmeet] %s\n' "$*"; }
            detect_caddy_tls_mode() { :; }
            write_install_state() { printf 'state %s\n' "$1" >> "$UPDATE_CALLS"; }
            obtain_direct_tls_certificate() { :; }
            ensure_caddy_cert_access() { :; }
            activate_caddy_site() { :; }
            activate_nginx_site() { :; }
            enable_container_engine() { :; }
            systemctl() { :; }
            ensure_nginx_ipv6_listeners() { :; }
            enable_host_network_if_supported() { :; }
            migrate_coturn_relay() { :; }
            enable_relay_compose_override() { :; }
            write_podman_service() { :; }
            remove_coturn_container() { :; }
            wait_for_updated_service() { printf 'ready\n' >> "$UPDATE_CALLS"; }
            print_https_warning() { :; }
            # scripts/test-installer-image.sh covers the real one.
            prepare_image() { replaced_image=sha256:0123abcd; compose build; }
            remove_replaced_image() { :; }
        }
        LOCAL_IMAGE=localhost/slowmeet:local
        PATH="$update_root/bin:$PATH"
        INSTALL_DIR=$update_install
        ENV_FILE="$update_install/.env"
        CERT_HOOK="$update_root/absent-hook"
        container_engine=docker
        proxy_mode=caddy
        https_required=yes
        caddy_tls_mode=direct
        caddy_install_method=apt
        domain=meet.example.com
        app_port=8080
        public_ipv4=203.0.113.7
        enable_turn=no
        validate_slowmeet_ref
        update_existing_install
    ) > "$update_out" 2>&1
}

line_in_calls() {
    # $1: fixed text; prints the number of the first recorded call holding it
    { grep -nF -- "$1" "$UPDATE_CALLS" || true; } | head -n 1 | cut -d: -f1
}
assert_called_before() {
    local first second
    first=$(line_in_calls "$1")
    second=$(line_in_calls "$2")
    if [[ -z "$first" || -z "$second" ]] || ((first >= second)); then
        fail "expected '$1' before '$2' in the update's calls: $(cat "$UPDATE_CALLS")"
    fi
}
assert_not_called() {
    if grep -Fq -- "$1" "$UPDATE_CALLS"; then
        fail "the update must not run '$1': $(cat "$UPDATE_CALLS")"
    fi
}
metrics_reads() { grep -c '/metrics' "$UPDATE_CALLS" || true; }
compose_build="compose -f $update_install/docker-compose.yml build"
compose_up="compose -f $update_install/docker-compose.yml up -d"

# Nobody in a call: the update checks before it starts and again before the
# restart, keeps the old image, drops the ones older updates kept but not an
# operator's own, and prints no password.
old_rollback=slowmeet:rollback-3333333333333333333333333333333333333333
FAKE_IMAGES="localhost/slowmeet:local slowmeet:rollback-$OLD_REF $old_rollback localhost/$old_rollback slowmeet:rollback-pre-update-1" \
    run_update '0' || fail "an update with nobody in a call failed: $(cat "$update_out")"
[[ "$(metrics_reads)" -eq 2 ]] || fail "an update must read the participant count twice: $(cat "$UPDATE_CALLS")"
assert_called_before '/metrics' "docker tag sha256:0123abcd slowmeet:rollback-$OLD_REF"
assert_called_before "docker tag sha256:0123abcd slowmeet:rollback-$OLD_REF" "$compose_build"
assert_called_before 'ready' "docker image rm $old_rollback"
assert_called_before 'ready' "docker image rm localhost/$old_rollback"
[[ "$(grep -c '^docker image rm ' "$UPDATE_CALLS")" -eq 2 ]] \
    || fail "only older rollback images may be removed: $(cat "$UPDATE_CALLS")"
assert_called_before 'fetch --depth=1 origin master' 'checkout -B master FETCH_HEAD'
build_line=$(line_in_calls "$compose_build")
second_read=$({ grep -n '/metrics' "$UPDATE_CALLS" || true; } | sed -n 2p | cut -d: -f1)
up_line=$(line_in_calls "$compose_up")
if [[ -z "$build_line" || -z "$second_read" || -z "$up_line" ]] \
    || ((build_line >= second_read || second_read >= up_line)); then
    fail "the participant check must run between the build and the restart: $(cat "$UPDATE_CALLS")"
fi
assert_not_contains "$update_out" 'admin-secret-4821'
assert_not_contains "$update_out" 'meeting-secret-7354'
assert_not_contains "$update_out" 'Admin password:'
assert_not_contains "$update_out" 'Meeting password:'
assert_not_contains "$update_out" 'ADMIN_PASSWORD is empty'
assert_contains "$update_out" "the admin and meeting passwords are in $update_install/.env"
assert_contains "$update_out" "The previous version is kept as image slowmeet:rollback-$OLD_REF."
assert_contains "$update_out" "cd $update_install && git checkout -B master $OLD_REF && docker tag slowmeet:rollback-$OLD_REF localhost/slowmeet:local && docker compose up -d"
# The rollback command is printed before the image changes, too, in case the
# update fails part way.
[[ "$(grep -Fc "docker tag slowmeet:rollback-$OLD_REF localhost/slowmeet:local" "$update_out")" -eq 2 ]] \
    || fail "the rollback command must be printed when the image is kept and at the end: $(cat "$update_out")"

# With ADMIN_PASSWORD empty the update warns about the default password.
run_update '0' 'ADMIN_PASSWORD=' || fail "an update without an admin password failed: $(cat "$update_out")"
assert_contains "$update_out" 'Warning: ADMIN_PASSWORD is empty, so the admin password is "admin". Set your own.'

# People in a call before the build: nothing runs, nothing changes.
if run_update '2'; then
    fail 'an update went ahead with two participants in a call'
fi
assert_contains "$update_out" '2 participant(s) are in a call, and updating SlowMeet now would disturb it'
assert_contains "$update_out" 'SLOWMEET_UPDATE_WAIT_SECONDS=1800'
assert_contains "$update_out" 'SLOWMEET_UPDATE_DURING_CALLS=yes'
assert_contains "$update_out" 'The update stopped before changing anything.'
for step in 'state incomplete' 'docker tag' 'fetch' 'build' 'up -d' 'sleep'; do
    assert_not_called "$step"
done

# A call that starts during the build stops the update before the restart and
# before any setting changes; the checkout goes back to where it was.
if run_update '0 1'; then
    fail 'an update restarted SlowMeet with a participant in a call'
fi
assert_contains "$update_out" '1 participant(s) are in a call, and restarting SlowMeet now would disturb it: the restart ends every call.'
assert_contains "$update_out" 'The update stopped before restarting SlowMeet'
assert_called_before "$compose_build" "checkout -B master $OLD_REF"
assert_called_before "$compose_build" 'docker tag sha256:0123abcd localhost/slowmeet:local'
assert_not_called 'up -d'
assert_not_called 'image rm'
assert_not_contains "$update_install/.env" 'HTTP_PUBLISH_ADDRESS'

# After an update that failed half way the checkout is ahead of what runs: the
# rollback goes to the commit the running image names. Installing the commit
# that already runs keeps the rollback image there is.
FAKE_HEAD=$NEW_REF run_update '0' || fail "an update after a failed one failed: $(cat "$update_out")"
assert_contains "$update_out" "git checkout -B master $OLD_REF && docker tag slowmeet:rollback-$OLD_REF "
FAKE_RUNNING_REF=$NEW_REF FAKE_IMAGES=$old_rollback run_update '0' \
    || fail "installing the running commit again failed: $(cat "$update_out")"
assert_not_called 'docker tag'
assert_not_called 'image rm'
# An image without a commit is named after the checkout.
FAKE_RUNNING_REF=unknown run_update '0' || fail "an update from an unlabelled image failed: $(cat "$update_out")"
assert_contains "$UPDATE_CALLS" "docker tag sha256:0123abcd slowmeet:rollback-$OLD_REF"

# SLOWMEET_UPDATE_WAIT_SECONDS waits for the call to end, 15 s at a time ...
if ! SLOWMEET_UPDATE_WAIT_SECONDS=30 run_update '1 1 0'; then
    fail "an update did not go ahead once the call ended: $(cat "$update_out")"
fi
[[ "$(grep -c '^sleep 15$' "$UPDATE_CALLS")" -eq 2 ]] || fail "expected two 15 s waits: $(cat "$UPDATE_CALLS")"
assert_called_before 'sleep 15' "$compose_build"
assert_contains "$update_out" 'waiting for them to end before updating SlowMeet (0s of 30s)'
assert_called_before "$compose_up" 'ready'
# ... and gives up when it does not.
if SLOWMEET_UPDATE_WAIT_SECONDS=15 run_update '3'; then
    fail 'an update went ahead after its wait ran out'
fi
[[ "$(grep -c '^sleep 15$' "$UPDATE_CALLS")" -eq 1 ]] || fail "expected one 15 s wait: $(cat "$UPDATE_CALLS")"
assert_not_called 'build'
if SLOWMEET_UPDATE_WAIT_SECONDS=soon run_update '3'; then
    fail 'a malformed SLOWMEET_UPDATE_WAIT_SECONDS was accepted'
fi
assert_contains "$update_out" 'SLOWMEET_UPDATE_WAIT_SECONDS must be a whole number of seconds.'

# SLOWMEET_UPDATE_DURING_CALLS=yes updates anyway, and says so.
SLOWMEET_UPDATE_DURING_CALLS=yes run_update '4' \
    || fail "SLOWMEET_UPDATE_DURING_CALLS=yes did not update: $(cat "$update_out")"
assert_contains "$update_out" 'SLOWMEET_UPDATE_DURING_CALLS=yes: restarting SlowMeet with 4 participant(s) in calls; the restart ends every call.'
assert_called_before "$compose_build" "$compose_up"
assert_not_called 'sleep'

# Without an answer from inside the container the count comes from the
# published loopback port ...
if FAKE_CURL_METRICS='slowmeet_active_participants 5' run_update 'down'; then
    fail 'an update ignored the count on the published port'
fi
assert_contains "$UPDATE_CALLS" 'curl -fsS --max-time 5 http://127.0.0.1:8080/metrics'
assert_contains "$update_out" '5 participant(s) are in a call'
# ... and with no answer at all (no container, or the app is down) nobody can
# be in a call on it: the update goes ahead without a rollback image.
FAKE_NO_CONTAINER=yes run_update 'down' || fail "an update without a running app failed: $(cat "$update_out")"
assert_contains "$update_out" 'Could not read the number of participants in calls from SlowMeet; continuing with updating SlowMeet.'
assert_not_contains "$update_out" 'The previous version is kept'
assert_not_called 'docker tag'
assert_called_before "$compose_build" "$compose_up"

# SLOWMEET_REF pins the update to one commit, given as its full SHA.
SLOWMEET_REF=$NEW_REF run_update '0' || fail "an update pinned with SLOWMEET_REF failed: $(cat "$update_out")"
assert_contains "$UPDATE_CALLS" "fetch --depth=1 origin $NEW_REF"
assert_not_called 'origin master'
assert_called_before "fetch --depth=1 origin $NEW_REF" 'checkout -B master FETCH_HEAD'
SLOWMEET_REF=${NEW_REF^^} run_update '0' || fail 'an upper-case SLOWMEET_REF was refused'
assert_contains "$UPDATE_CALLS" "fetch --depth=1 origin $NEW_REF"
if FAKE_FETCH_HEAD=$OLD_REF SLOWMEET_REF=$NEW_REF run_update '0'; then
    fail 'an update went ahead although the fetched commit was not SLOWMEET_REF'
fi
assert_contains "$update_out" "Fetching $NEW_REF returned a different commit."
assert_not_called 'checkout -B master FETCH_HEAD'
for bad_ref in master v1.2.0 2222222 "${NEW_REF}2" "${NEW_REF:1}g" " $NEW_REF"; do
    if SLOWMEET_REF=$bad_ref run_update '0'; then
        fail "SLOWMEET_REF '$bad_ref' was accepted"
    fi
    assert_contains "$update_out" 'SLOWMEET_REF must be a full 40-character commit SHA'
    [[ ! -s "$UPDATE_CALLS" ]] || fail "an invalid SLOWMEET_REF still ran: $(cat "$UPDATE_CALLS")"
done
# The fresh install honors it too, for an existing checkout and a new clone,
# and checks it before asking anything.
fresh_fetch=$(sed -n '/is not a SlowMeet checkout; move it before installing/,/^check_app_port_available$/p' "$INSTALLER")
[[ "$(grep -c '^ *fetch_slowmeet_source$' <<<"$fresh_fetch")" -eq 2 ]] \
    || fail 'a fresh install must fetch SLOWMEET_REF for both an existing checkout and a new clone'
grep -qx 'validate_slowmeet_ref' "$INSTALLER" || fail 'the installer must validate SLOWMEET_REF before it starts'

# Podman's rollback starts the containers from the kept image the way the
# update does: down first, with the relay override when TURN is on.
# shellcheck disable=SC2034
podman_rollback=$(
    INSTALL_DIR=$update_install
    container_engine=podman
    touch "$update_install/.turn-enabled"
    rollback_command "$OLD_REF" "slowmeet:rollback-$OLD_REF" localhost/slowmeet_slowmeet:latest
)
[[ "$podman_rollback" == "cd $update_install && git checkout -B master $OLD_REF && podman tag slowmeet:rollback-$OLD_REF localhost/slowmeet_slowmeet:latest && podman-compose -f podman-compose.yml -f deploy/podman-compose.turn.yml down && podman-compose -f podman-compose.yml -f deploy/podman-compose.turn.yml up -d" ]] \
    || fail "the Podman rollback command is wrong: $podman_rollback"

printf 'Installer configuration checks passed.\n'

# An Xray-mode managed block has two site headers: the HTTP redirect on the
# domain and the backend on its own port. Both name the SlowMeet host, so an
# update or uninstall must still find exactly one domain in that block.
caddy_tls_mode=xray
xray_legacy_caddyfile="$TEMP_DIR/caddy/xray-legacy-Caddyfile"
write_caddy_site final "$xray_legacy_caddyfile"
ENV_FILE="$TEMP_DIR/absent.env"
INSTALL_DIR="$TEMP_DIR/absent-install"
NGINX_SITE="$TEMP_DIR/nginx/absent.conf"
domain=''
app_port=''
load_legacy_install_settings "$xray_legacy_caddyfile"
[[ "$domain" == meet.example.com && "$app_port" == 8080 ]] \
    || fail "an Xray-mode managed block was not read as one SlowMeet site: domain=$domain port=$app_port"

# An HTTP-only Nginx site has no 443 ssl block. The IPv6 migration must not
# require one (that aborted every update of such installs), and must add only
# the port-80 IPv6 listener.
caddy_tls_mode=http-only
proxy_mode=nginx
domain=meet.example.com
NGINX_SITE="$TEMP_DIR/nginx/http-only.conf"
cat > "$NGINX_SITE" <<'NGINX'
# Managed by SlowMeet installer
server {
    listen 80;
    server_name meet.example.com;
}
NGINX
# Invoked by ensure_nginx_ipv6_listeners, sourced dynamically above.
# shellcheck disable=SC2317,SC2329
ipv6_stack_available() { return 0; }
ensure_nginx_ipv6_listeners \
    || fail 'HTTP-only Nginx IPv6 migration aborted because no 443 ssl block exists'
assert_contains "$NGINX_SITE" '    listen [::]:80;'
assert_not_contains "$NGINX_SITE" 'listen 443'

# A fresh Nginx install with HTTPS disabled must run the same existing-vhost
# and managed-file check as the HTTPS path before it writes the site. The
# top-level install flow cannot be sourced, so check its branch structure.
nginx_branch=$(awk '/^elif \[\[ "\$https_required" == yes \]\]; then$/ && !seen { seen=1; f=1 } f { print } f && /^fi$/ { exit }' "$INSTALLER")
printf '%s\n' "$nginx_branch" | grep -q '^    write_nginx_acme_site$' \
    || fail 'the Nginx HTTPS branch no longer calls write_nginx_acme_site'
printf '%s\n' "$nginx_branch" | grep -q '^    assert_nginx_domain_available$' \
    || fail 'the HTTP-only Nginx fresh install does not check for an existing vhost before writing its site'

# An installation first made in Xray mode never got a certificate copy. An update
# that finds Caddy in direct TLS mode without one must obtain it the way a fresh
# install does (bootstrap site, certbot, copy) before the final site, whose tls
# line needs those files, is activated. A certbot failure must stop the update
# and must not leave a tls directive for missing files behind.
# shellcheck disable=SC1090
source <(sed -n '/^request_https_certificate() {/,/^}/p' "$INSTALLER")
# shellcheck disable=SC1090
source <(sed -n '/^install_proxy_certificate_copies() {/,/^}/p' "$INSTALLER")
# shellcheck disable=SC1090
source <(sed -n '/^obtain_direct_tls_certificate() {/,/^}/p' "$INSTALLER")

# Each scenario runs in a subshell so its stubs of install, systemctl and certbot
# do not reach the checks that follow.
# The stubs below are invoked by obtain_direct_tls_certificate, sourced
# dynamically above.
# shellcheck disable=SC2317,SC2329
run_obtain_scenario() {
    local certbot_status=$1 log_file=$2
    (
        proxy_mode=caddy
        caddy_tls_mode=direct
        domain=meet.example.com
        CERT_LOG=$log_file
        certbot() { printf 'certbot %s\n' "$*" >> "$CERT_LOG"; return "$certbot_status"; }
        install() { printf 'install %s\n' "$*" >> "$CERT_LOG"; }
        activate_caddy_site() { printf 'activate %s\n' "$1" >> "$CERT_LOG"; }
        write_domain_file() { printf 'domain-file\n' >> "$CERT_LOG"; }
        write_cert_hook() { printf 'cert-hook\n' >> "$CERT_LOG"; }
        systemctl() { printf 'systemctl %s\n' "$*" >> "$CERT_LOG"; }
        obtain_direct_tls_certificate
    )
}

: > "$TEMP_DIR/obtain-ok.log"
run_obtain_scenario 0 "$TEMP_DIR/obtain-ok.log" \
    || fail 'an update with no direct-TLS certificate copies did not obtain them'
bootstrap_line=$(grep -n -x 'activate bootstrap' "$TEMP_DIR/obtain-ok.log" | cut -d: -f1)
certbot_line=$(grep -n -x 'certbot certonly --webroot --webroot-path /var/www/letsencrypt --non-interactive --agree-tos --register-unsafely-without-email --keep-until-expiring -d meet.example.com' "$TEMP_DIR/obtain-ok.log" | cut -d: -f1)
[[ -n "$bootstrap_line" && -n "$certbot_line" && "$bootstrap_line" -lt "$certbot_line" ]] \
    || fail 'the bootstrap site must serve the ACME challenge before certbot requests the certificate the way a fresh install does'
assert_contains "$TEMP_DIR/obtain-ok.log" 'install -o root -g caddy -m 0640 /etc/letsencrypt/live/meet.example.com/fullchain.pem /etc/slowmeet/certs/fullchain.pem'
assert_contains "$TEMP_DIR/obtain-ok.log" 'install -o root -g caddy -m 0640 /etc/letsencrypt/live/meet.example.com/privkey.pem /etc/slowmeet/certs/privkey.pem'
assert_contains "$TEMP_DIR/obtain-ok.log" 'cert-hook'
assert_contains "$TEMP_DIR/obtain-ok.log" 'systemctl enable --now certbot.timer'
assert_not_contains "$TEMP_DIR/obtain-ok.log" 'activate final'

: > "$TEMP_DIR/obtain-fail.log"
if run_obtain_scenario 1 "$TEMP_DIR/obtain-fail.log" > "$TEMP_DIR/obtain-fail.out" 2>&1; then
    fail 'a failed certbot request did not stop the update'
fi
assert_contains "$TEMP_DIR/obtain-fail.out" 'Could not obtain the HTTPS certificate for meet.example.com'
assert_not_contains "$TEMP_DIR/obtain-fail.log" '/etc/letsencrypt/live/meet.example.com/'
assert_not_contains "$TEMP_DIR/obtain-fail.log" 'activate final'
assert_not_contains "$TEMP_DIR/obtain-fail.log" 'cert-hook'

# The update must obtain the copies only when direct TLS needs them, and before
# ensure_caddy_cert_access and the final activation read or reference them.
update_body=$(sed -n '/^update_existing_install() {/,/^}/p' "$INSTALLER")
# shellcheck disable=SC2016
grep -Fq 'if [[ "$caddy_tls_mode" == direct && ( ! -f "$CERT_DIR/fullchain.pem" || ! -f "$CERT_DIR/privkey.pem" ) ]]; then' <<<"$update_body" \
    || fail 'an update must obtain the certificate only when direct TLS has no copies'
obtain_line=$(grep -n -x '            obtain_direct_tls_certificate' <<<"$update_body" | head -n1 | cut -d: -f1 || true)
cert_access_line=$(grep -n -x '        ensure_caddy_cert_access' <<<"$update_body" | head -n1 | cut -d: -f1 || true)
[[ -n "$obtain_line" && -n "$cert_access_line" && "$obtain_line" -lt "$cert_access_line" ]] \
    || fail 'an update must obtain missing direct-TLS certificate copies before Caddy is pointed at them'

# The certbot request and the copy exist once each, shared by a fresh install
# and the update path, rather than being written out twice.
[[ $(grep -c 'certbot certonly' "$INSTALLER") == 1 ]] \
    || fail 'the certbot request must exist once, shared by the fresh and update paths'
grep -Fxq '    request_https_certificate' "$INSTALLER" \
    || fail 'a fresh install no longer requests its certificate through request_https_certificate'
grep -Fxq '    install_proxy_certificate_copies' "$INSTALLER" \
    || fail 'a fresh install no longer copies its certificate through install_proxy_certificate_copies'

printf 'Direct-TLS certificate update checks passed.\n'

# In direct TLS mode the bootstrap phase redirects HTTP to HTTPS, so a failed
# certificate request must not describe the site as HTTP-only.
assert_not_contains "$TEMP_DIR/obtain-fail.out" 'HTTP-only bootstrap'
assert_contains "$TEMP_DIR/obtain-fail.out" 'the site redirects HTTP to HTTPS'
