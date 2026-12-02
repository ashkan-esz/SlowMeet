#!/usr/bin/env bash
# Checks for scripts/diagnose-vps-regression.sh. docker and curl are replaced by
# fakes on PATH, so nothing touches a real container or the network.
set -u

root="$(cd "$(dirname "$0")/.." && pwd)"
script="$root/scripts/diagnose-vps-regression.sh"
tmp="$(mktemp -d)"
bin="$tmp/bin"
mkdir -p "$bin" "$tmp/home" "$tmp/tmpdir"
failures=0
# The script writes its output directories under /tmp (documented); remember
# which ones existed so the checks only remove what they created.
existing_outdirs="$(ls -d /tmp/slowmeet-diag-* 2>/dev/null || true)"

cleanup() {
  local d
  for d in /tmp/slowmeet-diag-*; do
    [ -e "$d" ] || continue
    case "
$existing_outdirs
" in
      *"
$d
"*) ;;
      *) rm -rf "$d" ;;
    esac
  done
  rm -rf "$tmp"
}
trap cleanup EXIT

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; failures=$((failures + 1)); }

# Fake docker: `ps` names a container, `inspect` returns an id, `exec` of the
# UDP table prints $FAKE_UDP, `logs -f` records its pid and blocks.
cat >"$bin/docker" <<'EOF'
#!/bin/sh
case "$1" in
  ps) echo slowmeet ;;
  inspect)
    case "$*" in
      *--format*) echo 0123456789abcdef0123 ;;
      *) echo '[]' ;;
    esac ;;
  exec)
    case "$*" in
      *"/proc/net/udp"*) cat "$FAKE_UDP" 2>/dev/null ;;
    esac ;;
  logs)
    case "$*" in
      *" -f "*) echo $$ >"$FAKE_LOGS_PID"; exec sleep 300 ;;
    esac ;;
esac
exit 0
EOF

# Fake curl: records its arguments (the header file content is read from stdin
# or a file when given as @file), answers only on $FAKE_CURL_PORT.
cat >"$bin/curl" <<'EOF'
#!/bin/sh
out=""; url=""; hdr=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift ;;
    -H) case "$2" in @*) hdr="$(cat "${2#@}" 2>/dev/null)" ;; esac; shift ;;
    http*) url="$1" ;;
  esac
  shift
done
printf '%s\n' "$url" >>"$FAKE_CURL_LOG"
printf '%s\n' "$hdr" >>"$FAKE_CURL_LOG"
[ -n "${FAKE_CURL_HANG:-}" ] && sleep 3
case "$url" in
  *":${FAKE_CURL_PORT}/"*)
    [ -n "$out" ] && echo profile-bytes >"$out"
    exit 0 ;;
esac
exit 7
EOF
chmod +x "$bin/docker" "$bin/curl"

# Runs the script with the fakes; extra variables come from the caller's env.
run_script() {
  env -u HTTP_PUBLISH_PORT \
    PATH="$bin:$PATH" HOME="$tmp/home" TMPDIR="$tmp/tmpdir" \
    SLOWMEET_CONTAINER=fakecontainer SLOWMEET_ADMIN_PASSWORD=sekret \
    FAKE_CURL_LOG="$tmp/curl.log" FAKE_UDP="$tmp/udp" FAKE_LOGS_PID="$tmp/logs.pid" \
    bash "$script" "$@"
}

: >"$tmp/curl.log"

# 11: the profile must reach the port the installer chose (HTTP_PUBLISH_PORT in
# .env), and a failed profile request must not be reported as saved.
test_profile_port_from_env() {
  printf 'HTTP_PUBLISH_PORT=18080\n' >"$tmp/env"
  : >"$tmp/curl.log"
  out="$(export SLOWMEET_ENV_FILE="$tmp/env" FAKE_CURL_PORT=18080; run_script profile 2>&1)"
  rc=$?
  if [ "$rc" -eq 0 ] && grep -q '127.0.0.1:18080/debug/pprof/profile' "$tmp/curl.log"; then
    pass "profile uses HTTP_PUBLISH_PORT from .env"
  else
    fail "profile uses HTTP_PUBLISH_PORT from .env (rc=$rc)"; echo "$out" | sed 's/^/  /'
  fi
}

test_profile_failure_not_reported() {
  : >"$tmp/curl.log"
  out="$(export SLOWMEET_ENV_FILE="$tmp/missing.env" FAKE_CURL_PORT=18080; run_script profile 2>&1)"
  rc=$?
  if [ "$rc" -ne 0 ] && ! printf '%s' "$out" | grep -q 'profiles saved'; then
    pass "failed profile request exits non-zero and is not reported as saved"
  else
    fail "failed profile request exits non-zero and is not reported as saved (rc=$rc)"
  fi
}

test_profile_port_from_env
test_profile_failure_not_reported

echo
if [ "$failures" -eq 0 ]; then
  echo "all diagnose-vps-regression checks passed"
else
  echo "$failures diagnose-vps-regression check(s) failed"
  exit 1
fi
