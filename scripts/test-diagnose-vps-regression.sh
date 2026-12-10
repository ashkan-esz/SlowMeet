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
  if [ "$rc" -eq 0 ] && grep -q '127.0.0.1:18080/debug/pprof/profile' "$tmp/curl.log" \
    && grep -q 'X-Admin-Password: sekret' "$tmp/curl.log"; then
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

# 50: the UDP socket count must not depend on gawk. Debian and Ubuntu ship mawk
# as awk, which rejects strtonum(). Without mawk this check cannot guard that
# regression (gawk would mask it), so a missing mawk is a failure, not a pass.
test_udp_socket_count_portable_awk() {
  if ! command -v mawk >/dev/null 2>&1; then
    fail "UDP socket count is computed with mawk (mawk not installed; install it to run this check)"
    return
  fi
  mkdir -p "$tmp/awkbin"
  ln -sf "$(command -v mawk)" "$tmp/awkbin/awk"
  # Ports 0xC350 (50000) and 0xC364 (50020) are in range; 0x1F90 (8080) is not.
  cat >"$tmp/udp" <<'EOF'
  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
   0: 00000000:C350 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 1 2 3 4
   1: 00000000:C364 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 5 2 3 4
   2: 00000000:1F90 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 6 2 3 4
EOF
  out="$(export PATH="$tmp/awkbin:$bin:$PATH" FAKE_UDP="$tmp/udp"; run_script baseline 2>&1)"
  rc=$?
  outdir="$(printf '%s\n' "$out" | sed -n 's/^baseline saved in \(.*\) (snapshot.*/\1/p')"
  got="$(cat "${outdir:-/nonexistent}/udp-sockets.txt" 2>/dev/null)"
  if [ "$rc" -eq 0 ] && [ "$got" = "ice_udp_sockets=2 range=50000-50100" ]; then
    pass "UDP socket count is computed with mawk"
  else
    fail "UDP socket count is computed with mawk (rc=$rc, got '$got')"
  fi
}

# 52: when the watch window ends, the `docker logs -f` stream must stop too,
# not only the subshell that started it.
test_watch_stops_log_stream() {
  rm -f "$tmp/logs.pid"
  run_script watch 1 >"$tmp/watch.out" 2>&1
  rc=$?
  pid="$(cat "$tmp/logs.pid" 2>/dev/null)"
  if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
    kill "$pid" 2>/dev/null
    fail "watch leaves docker logs -f running after the window (rc=$rc)"
  elif [ "$rc" -eq 0 ] && [ -n "$pid" ]; then
    pass "watch stops docker logs -f when the window ends"
  else
    fail "watch stops docker logs -f when the window ends (rc=$rc, pid='$pid')"
  fi
}

# 53: the baseline pointer lives in the user's state directory, not at a fixed
# name in world-writable /tmp where another local user could plant a path.
test_baseline_pointer_in_user_state() {
  rm -rf "$tmp/home/.local"
  out="$(export FAKE_UDP="$tmp/udp"; run_script baseline 2>&1)"
  rc=$?
  ptr="$tmp/home/.local/state/slowmeet-diag/baseline-dir"
  dir="$(cat "$ptr" 2>/dev/null)"
  if [ "$rc" -eq 0 ] && [ -n "$dir" ] && [ -d "$dir" ]; then
    pass "baseline pointer is recorded in the user state directory"
  else
    fail "baseline pointer is recorded in the user state directory (rc=$rc)"
    echo "$out" | sed 's/^/  /'
  fi
  # Remove the directory this run made (the path is under /tmp by design).
  [ -n "$dir" ] && rm -rf "$dir"
}

# 58: an interrupted profile must not leave the admin password on disk. The
# script is stopped with SIGTERM while the (slow) profile request is running.
# The fake curl logs the profile URL and the -H input it received, so the TERM
# is sent only after the request is in flight with the password header attached.
test_no_password_file_after_interrupt() {
  rm -f "$tmp/tmpdir"/* 2>/dev/null
  : >"$tmp/curl.log"
  (
    export FAKE_CURL_PORT=8080 FAKE_CURL_HANG=1 SLOWMEET_ENV_FILE="$tmp/none.env"
    exec env -u HTTP_PUBLISH_PORT PATH="$bin:$PATH" HOME="$tmp/home" TMPDIR="$tmp/tmpdir" \
      SLOWMEET_CONTAINER=fakecontainer SLOWMEET_ADMIN_PASSWORD=sekret \
      FAKE_CURL_LOG="$tmp/curl.log" FAKE_UDP="$tmp/udp" FAKE_LOGS_PID="$tmp/logs.pid" \
      bash "$script" profile
  ) >"$tmp/int.out" 2>&1 &
  pid=$!
  # Bounded poll until the fake curl has logged the profile URL and the header
  # it was handed (a bare sleep could send TERM before the request starts).
  in_flight=0
  for _ in $(seq 1 100); do
    if grep -q 'debug/pprof/profile' "$tmp/curl.log" 2>/dev/null \
      && grep -q 'X-Admin-Password: sekret' "$tmp/curl.log" 2>/dev/null; then
      in_flight=1
      break
    fi
    sleep 0.1
  done
  if [ "$in_flight" -ne 1 ]; then
    kill -TERM "$pid" 2>/dev/null
    wait "$pid" 2>/dev/null
    fail "interrupted profile leaves no password header file (request never reached curl)"
    return
  fi
  kill -TERM "$pid" 2>/dev/null
  wait "$pid" 2>/dev/null
  sleep 3
  left="$(ls -A "$tmp/tmpdir")"
  if [ -z "$left" ]; then
    pass "interrupted profile leaves no password header file"
  else
    fail "interrupted profile leaves no password header file (left: $left)"
  fi
}

test_profile_port_from_env
test_profile_failure_not_reported
test_udp_socket_count_portable_awk
test_watch_stops_log_stream
test_baseline_pointer_in_user_state
test_no_password_file_after_interrupt

# ICE bounds come from the deployment .env, not the operator's shell. Port
# 0x9C40 (40000) is inside the .env range; 0xC350 (50000) is only in the default.
test_ice_range_from_env() {
  printf 'ICE_UDP_PORT_MIN=40000\nICE_UDP_PORT_MAX=40100\n' >"$tmp/ice.env"
  cat >"$tmp/udp" <<'EOF'
  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
   0: 00000000:9C40 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 1 2 3 4
   1: 00000000:C350 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 5 2 3 4
EOF
  out="$(unset ICE_UDP_PORT_MIN ICE_UDP_PORT_MAX; export SLOWMEET_ENV_FILE="$tmp/ice.env" FAKE_UDP="$tmp/udp"; run_script baseline 2>&1)"
  rc=$?
  outdir="$(printf '%s\n' "$out" | sed -n 's/^baseline saved in \(.*\) (snapshot.*/\1/p')"
  got="$(cat "${outdir:-/nonexistent}/udp-sockets.txt" 2>/dev/null)"
  if [ "$rc" -eq 0 ] && [ "$got" = "ice_udp_sockets=1 range=40000-40100" ]; then
    pass "UDP socket count uses ICE_UDP_PORT_MIN/MAX from .env"
  else
    fail "UDP socket count uses ICE_UDP_PORT_MIN/MAX from .env (rc=$rc, got '$got')"
  fi
}
test_ice_range_from_env

echo
if [ "$failures" -eq 0 ]; then
  echo "all diagnose-vps-regression checks passed"
else
  echo "$failures diagnose-vps-regression check(s) failed"
  exit 1
fi
