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
  ps)
    case "$*" in
      *" -a "*) echo 'slowmeet-slowmeet-1|slowmeet|running|slowmeet-slowmeet' ;;
      *) echo slowmeet ;;
    esac ;;
  inspect)
    case "$*" in
      *NetworkMode*) echo "${FAKE_NETWORK_MODE:-bridge}" ;;
      *Config.Env*) [ -n "${FAKE_CONTAINER_ENV:-}" ] && cat "$FAKE_CONTAINER_ENV" ;;
      *--format*) echo 0123456789abcdef0123 ;;
      *) echo '[]' ;;
    esac ;;
  exec)
    case "$*" in
      *"/proc/net/udp"*) cat "$FAKE_UDP" 2>/dev/null ;;
      *config.json*) cat "${FAKE_CONFIG_JSON:-/nonexistent}" 2>/dev/null ;;
      *"/proc/net/snmp"*) cat "${FAKE_SNMP:-/nonexistent}" 2>/dev/null ;;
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
case "$url" in */metrics) cat "${FAKE_METRICS:-/nonexistent}" 2>/dev/null; exit 0 ;; esac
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

# ---- snapshot / doctor / compare-deployments --------------------------------

# Seeded fake secrets. None of them may appear in any snapshot, doctor or
# compare output, wherever the script finds them.
CANARY_ENV='canary-env-Q7x9Lm2'
CANARY_TURN='canary-turn-R4k8Pz1'
CANARY_UNLISTED='canary-unlisted-W3j6Hn5'
CANARY_CONTAINER='canary-container-T2v5Bc8'
CANARY_CONFIG='canary-config-Y8d1Fs4'
CANARIES="$CANARY_ENV $CANARY_TURN $CANARY_UNLISTED $CANARY_CONTAINER $CANARY_CONFIG sekret"

assert_no_canary() {
  local name="$1" file="$2" c leaked=""
  for c in $CANARIES; do grep -rqF -- "$c" "$file" && leaked="$leaked $c"; done
  if [ -z "$leaked" ]; then pass "$name leaks no secret"; else fail "$name leaks:$leaked"; fi
}

# A host tree with every kind of problem doctor knows about, plus secrets in
# .env, the container env, config.json, /metrics and a renewal hook.
make_host_root() {
  local r="$1"
  mkdir -p "$r/etc/slowmeet/certs" "$r/etc/letsencrypt/renewal-hooks/deploy" \
    "$r/etc/letsencrypt/renewal" "$r/opt/slowmeet" "$r/proc/sys/net/core" "$r/proc/sys/net/ipv4"
  cat >"$r/opt/slowmeet/.env" <<EOF
ADMIN_PASSWORD=$CANARY_ENV
MEETING_PASSWORD="$CANARY_ENV"
TURN_SHARED_SECRET=$CANARY_TURN
TURN_SERVER_TLS_KEY_FILE=/certs/$CANARY_TURN.pem
CUSTOM_DEPLOY_NOTE=$CANARY_UNLISTED
TRUSTED_PROXY_CIDRS=
TURN_SERVER_ENABLED=true
TURN_URLS=turns:meet.example.test:443?transport=tcp,turn:user:$CANARY_ENV@meet.example.test:3478?transport=tcp
TURN_CONFIG_FILE=/etc/coturn/turnserver.conf
TURN_CPUS=0.5
ICE_UDP_PORT_MIN=50000
EOF
  echo caddy >"$r/etc/slowmeet/proxy-mode"
  echo docker >"$r/etc/slowmeet/container-engine"
  cat >"$r/etc/letsencrypt/renewal-hooks/deploy/old-coturn" <<EOF
#!/bin/sh
# restart coturn so it picks up the new certificate
docker compose -f /opt/slowmeet/docker-compose.yml restart -t 5 coturn --env TOKEN=$CANARY_TURN
EOF
  printf 'renew_hook = docker restart slowmeet-slowmeet-1\n' >"$r/etc/letsencrypt/renewal/meet.example.test.conf"
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 5 \
    -subj /CN=meet.example.test -addext subjectAltName=DNS:meet.example.test \
    -keyout "$r/key.pem" -out "$r/etc/slowmeet/certs/fullchain.pem" >/dev/null 2>&1
  rm -f "$r/key.pem"
  echo 4194304 >"$r/proc/sys/net/core/rmem_max"
  echo fq >"$r/proc/sys/net/core/default_qdisc"
  echo bbr >"$r/proc/sys/net/ipv4/tcp_congestion_control"
  git -C "$r/opt/slowmeet" init -q
  git -C "$r/opt/slowmeet" -c user.name=t -c user.email=t@example.test commit -q --allow-empty -m fixture
}

snapshot_env_fixtures() {
  printf 'ADMIN_PASSWORD=%s\nTURN_SHARED_SECRET=%s\nGOMEMLIMIT=200MiB\n' "$CANARY_ENV" "$CANARY_CONTAINER" >"$tmp/container.env"
  printf '{"max_participants":8,"admin_token":"%s","default_video_codec":"vp8"}\n' "$CANARY_CONFIG" >"$tmp/config.json"
  printf 'Udp: InDatagrams NoPorts InErrors OutDatagrams RcvbufErrors\nUdp: 100 2 7 90 7\n' >"$tmp/snmp"
  cat >"$tmp/metrics" <<EOF
slowmeet_active_participants 3
slowmeet_reconnects_total{reason="$CANARY_CONTAINER"} 4
slowmeet_unrelated_gauge 9
EOF
}

# Runs the diagnose script against the fixture host root.
run_on_root() {
  local r="$1"; shift
  (
    export SLOWMEET_DIAG_ROOT="$r" SLOWMEET_ENV_FILE="$r/opt/slowmeet/.env" \
      SLOWMEET_DIAG_TLS_ADDR=127.0.0.1:1 SLOWMEET_ADMIN_PASSWORD=sekret \
      FAKE_CONTAINER_ENV="$tmp/container.env" FAKE_CONFIG_JSON="$tmp/config.json" \
      FAKE_SNMP="$tmp/snmp" FAKE_METRICS="$tmp/metrics"
    run_script "$@"
  )
}

test_snapshot_redacts_and_collects() {
  snapshot_env_fixtures
  make_host_root "$tmp/hostA"
  run_on_root "$tmp/hostA" snapshot >"$tmp/snap.out" 2>&1
  rc=$?
  assert_no_canary "snapshot" "$tmp/snap.out"
  local missing="" want
  for want in 'env.ADMIN_PASSWORD=<redacted:set>' 'env.TURN_SERVER_TLS_KEY_FILE=<redacted:set>' \
              'env.CUSTOM_DEPLOY_NOTE=<unlisted:set>' 'env.TURN_CPUS=0.5' 'override.max_participants=8' \
              'override.default_video_codec="vp8"' 'container.nstat.UdpRcvbufErrors=7' \
              'sysctl.net.core.rmem_max=4194304' 'sysctl.net.ipv4.tcp_congestion_control=bbr' \
              'cert.file.san=meet.example.test' 'hook.restart_target=coturn' \
              'hook.restart_target=slowmeet-slowmeet-1' 'metric: slowmeet_active_participants 3' \
              'container=slowmeet-slowmeet-1 service=slowmeet state=running image=slowmeet-slowmeet' \
              'revision.label=0123456789abcdef0123'; do
    grep -qF -- "$want" "$tmp/snap.out" || missing="$missing
    $want"
  done
  if grep -q 'admin_token\|unrelated_gauge' "$tmp/snap.out"; then missing="$missing
    (secret config key or unselected metric printed)"; fi
  if [ "$rc" -eq 0 ] && [ -z "$missing" ]; then
    pass "snapshot collects env, overrides, certs, hooks, sysctls, UDP counters and metrics"
  else
    fail "snapshot collects the expected facts (rc=$rc), missing:$missing"
  fi
}

# Live doctor on the problem host: every WARN case is found end to end.
test_live_doctor_finds_problems() {
  run_on_root "$tmp/hostA" doctor >"$tmp/doctor.out" 2>&1
  rc=$?
  assert_no_canary "live doctor" "$tmp/doctor.out"
  local missing="" tag
  for tag in trusted-proxy retired-env turn-udp renewal-hook domain-file cert-expiry revision; do
    grep -q "^WARN $tag:" "$tmp/doctor.out" || missing="$missing $tag"
  done
  # The hook restarting the existing container must not warn.
  if grep -q "^WARN renewal-hook: .*'slowmeet-slowmeet-1'" "$tmp/doctor.out"; then missing="$missing (false renewal-hook warning)"; fi
  if [ "$rc" -eq 1 ] && [ -z "$missing" ]; then
    pass "live doctor warns about every seeded problem"
  else
    fail "live doctor warns about every seeded problem (rc=$rc, missing:$missing)"; sed 's/^/  /' "$tmp/doctor.out"
  fi
}

# A snapshot of a healthy host; each case below appends lines that break one
# thing (doctor reads the last value of a key).
healthy_snapshot() {
  cat <<'EOF'
install.proxy-mode=caddy
install.domain_file=present
install.domain=meet.example.test
env.TRUSTED_PROXY_CIDRS=127.0.0.1/32,::1/128
env.TURN_SERVER_ENABLED=true
env.TURN_URLS=turn:meet.example.test:3478?transport=udp,turns:meet.example.test:443?transport=tcp
containers.available=yes
container=slowmeet-slowmeet-1 service=slowmeet state=running image=slowmeet-slowmeet
revision.label=unknown
revision.container_image_id=sha256:aaaa
revision.tag_image_id=sha256:aaaa
revision.image_created_epoch=2000000000
revision.checkout_head=1111111111111111111111111111111111111111
revision.checkout_head_epoch=1900000000
listen=tcp 0.0.0.0:443 caddy
hook.file=/etc/letsencrypt/renewal-hooks/deploy/slowmeet
hook.cmd=/etc/letsencrypt/renewal-hooks/deploy/slowmeet: systemctl reload "$proxy_mode"
hook.restart_target=slowmeet
cert.file.path=/etc/slowmeet/certs/fullchain.pem
cert.file.not_after=Mar  1 00:00:00 2027 GMT
cert.file.days_left=84
EOF
}

doctor_case() {
  local name="$1" extra="$2" want="$3"
  { healthy_snapshot; printf '%s\n' "$extra"; } >"$tmp/case.snap"
  out="$(bash "$script" doctor "$tmp/case.snap" 2>&1)"
  rc=$?
  warns="$(printf '%s\n' "$out" | grep -c '^WARN')"
  if [ -z "$want" ]; then
    if [ "$rc" -eq 0 ] && [ "$warns" -eq 0 ]; then pass "doctor: $name"; else fail "doctor: $name (rc=$rc)"; printf '%s\n' "$out" | sed 's/^/  /'; fi
  elif [ "$rc" -eq 1 ] && [ "$warns" -eq 1 ] && printf '%s\n' "$out" | grep -q "^WARN $want:"; then
    pass "doctor: $name"
  else
    fail "doctor: $name (rc=$rc, want one WARN $want)"; printf '%s\n' "$out" | sed 's/^/  /'
  fi
}

test_doctor_fixtures() {
  doctor_case "healthy host has no warnings" "" ""
  doctor_case "empty TRUSTED_PROXY_CIDRS behind haproxy" "install.proxy-mode=none
listen=tcp 0.0.0.0:443 haproxy
env.TRUSTED_PROXY_CIDRS=" trusted-proxy
  # No proxy listener and no installer proxy: an empty list is fine. This
  # case also feeds the snapshot on stdin.
  if [ "$( { healthy_snapshot | grep -v '^listen='; printf 'install.proxy-mode=missing\nenv.TRUSTED_PROXY_CIDRS=\n'; } \
        | bash "$script" doctor - | grep -c '^WARN')" = 0 ]; then
    pass "doctor: empty TRUSTED_PROXY_CIDRS without a proxy is fine (snapshot on stdin)"
  else
    fail "doctor: empty TRUSTED_PROXY_CIDRS without a proxy is fine (snapshot on stdin)"
  fi
  doctor_case "retired TURN_CONFIG_FILE" "env.TURN_CONFIG_FILE=/etc/coturn/turnserver.conf" retired-env
  doctor_case "retired TURN_PIDS_LIMIT" "env.TURN_PIDS_LIMIT=" retired-env
  doctor_case "built-in TURN with only TLS/TCP URLs" "env.TURN_URLS=turns:meet.example.test:443?transport=tcp,turn:meet.example.test:3478?transport=tcp" turn-udp
  doctor_case "built-in TURN with no URLs at all" "env.TURN_URLS=" turn-udp
  doctor_case "TURN off needs no UDP URL" "env.TURN_SERVER_ENABLED=false
env.TURN_URLS=" ""
  doctor_case "renewal hook restarts a missing container" "hook.restart_target=coturn
hook.cmd=/etc/letsencrypt/renewal-hooks/deploy/coturn: docker restart coturn" renewal-hook
  doctor_case "missing /etc/slowmeet/domain" "install.domain_file=missing" domain-file
  doctor_case "certificate expiring in 20 days" "cert.file.days_left=20" cert-expiry
  doctor_case "served certificate already expired" "cert.served.days_left=-3" cert-expiry
  doctor_case "revision label differs from HEAD" "revision.label=2222222222222222222222222222222222222222" revision
  doctor_case "revision label matches HEAD" "revision.label=1111111111111111111111111111111111111111" ""
  doctor_case "image built before HEAD was committed" "revision.image_created_epoch=1800000000" revision
  doctor_case "rebuilt image not restarted" "revision.tag_image_id=sha256:bbbb" revision
  doctor_case "UDP drops on SlowMeet's sockets" "sysctl.net.core.rmem_max=4194304
udp.app_socket_drops_sum=5120" udp-rcvbuf
  doctor_case "a few UDP drops are fine" "udp.app_socket_drops_sum=14" ""
  doctor_case "UDP drops of other software are not SlowMeet's" "udp.app_socket_drops_sum=0
nstat.UdpRcvbufErrors=1103312" ""
}

# Drops are counted on SlowMeet's own sockets: by process on the host network,
# where the container sees every socket, and in the container's own namespace
# otherwise.
test_snapshot_counts_own_udp_drops() {
  local fake="$tmp/ssbin" got
  mkdir -p "$fake"
  cat >"$fake/ss" <<'EOF'
#!/bin/sh
case "$*" in *u*) ;; *) exit 0 ;; esac
cat <<'OUT'
UNCONN 0 0 0.0.0.0:3478 0.0.0.0:* users:(("slowmeet",pid=10,fd=7))
	 skmem:(r0,rb212992,t0,tb212992,f0,w0,o0,bl0,d30)
UNCONN 0 0 *:53 *:* users:(("other-dns",pid=11,fd=4))
	 skmem:(r0,rb212992,t0,tb212992,f0,w0,o0,bl0,d9000)
UNCONN 0 0 [::]:50001 [::]:* users:(("slowmeet",pid=10,fd=9))
	 skmem:(r0,rb212992,t0,tb212992,f0,w0,o0,bl0,d12)
OUT
EOF
  chmod +x "$fake/ss"
  printf '  sl  local_address\n   1: 00000000:C351 00000000:0000 07 00000000:00000000 00:00000000 00000000 0 0 1 2 0 5\n' >"$tmp/udp-own"
  got="$(bin="$fake:$bin" FAKE_NETWORK_MODE=host run_on_root "$tmp/hostA" snapshot 2>/dev/null | grep '^udp.app_socket')"
  if [ "$got" = "udp.app_socket_drops_sum=42" ]; then pass "host network: only SlowMeet's sockets are counted"; else fail "host network UDP drops: got '$got'"; fi
  cp "$tmp/udp-own" "$tmp/udp"
  got="$(bin="$fake:$bin" run_on_root "$tmp/hostA" snapshot 2>/dev/null | grep '^udp.app_socket')"
  if [ "$got" = "udp.app_socket_drops_sum=5" ]; then pass "own network: the container's sockets are counted"; else fail "container UDP drops: got '$got'"; fi
}

# compare-deployments end to end: a fake ssh runs `bash -s snapshot` locally
# against a per-host fixture root, ping/tracepath are fakes, and the STUN
# probe talks to a local responder.
test_compare_deployments() {
  local roots="$tmp/sshroots" stun_pid port
  mkdir -p "$roots"
  make_host_root "$roots/root@127.0.0.1"
  make_host_root "$roots/root@127.0.0.2"
  # Host B is healthy in the ways A is not.
  printf 'TRUSTED_PROXY_CIDRS=127.0.0.1/32\nTURN_URLS=turn:meet.example.test:3478\n' >>"$roots/root@127.0.0.2/opt/slowmeet/.env"
  sed -i '/^TURN_CONFIG_FILE\|^TURN_CPUS/d' "$roots/root@127.0.0.2/opt/slowmeet/.env"
  echo meet.example.test >"$roots/root@127.0.0.2/etc/slowmeet/domain"
  cat >"$bin/ssh" <<'EOF'
#!/bin/sh
while [ "$#" -gt 0 ]; do case "$1" in -o) shift 2 ;; -*) shift ;; *) break ;; esac; done
r="$FAKE_SSH_ROOTS/$1"; shift
exec env SLOWMEET_DIAG_ROOT="$r" SLOWMEET_ENV_FILE="$r/opt/slowmeet/.env" sh -c "$*"
EOF
  printf '#!/bin/sh\necho "10 packets transmitted, 10 received, 0%% packet loss, time 1800ms"\necho "rtt min/avg/max/mdev = 0.1/0.2/0.3/0.05 ms"\n' >"$bin/ping"
  printf '#!/bin/sh\necho "     Resume: pmtu 1500 hops 1 back 1"\n' >"$bin/tracepath"
  chmod +x "$bin/ssh" "$bin/ping" "$bin/tracepath"
  python3 -c '
import socket, struct, sys
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.bind(("127.0.0.1", 0))
open(sys.argv[1], "w").write(str(s.getsockname()[1]))
while True:
    d, a = s.recvfrom(2048)
    if len(d) >= 20: s.sendto(struct.pack(">HHI", 0x0101, 0, 0x2112A442) + d[8:20], a)
' "$tmp/stun.port" &
  stun_pid=$!
  for _ in $(seq 1 50); do [ -s "$tmp/stun.port" ] && break; sleep 0.1; done
  port="$(cat "$tmp/stun.port" 2>/dev/null)"
  (
    export PATH="$bin:$PATH" HOME="$tmp/home" FAKE_SSH_ROOTS="$roots" COMPARE_OUT_DIR="$tmp/compare" \
      COMPARE_STUN_COUNT=5 COMPARE_STUN_PORT="$port" SLOWMEET_CONTAINER=fakecontainer \
      SLOWMEET_DIAG_TLS_ADDR=127.0.0.1:1 FAKE_CONTAINER_ENV="$tmp/container.env" \
      FAKE_CONFIG_JSON="$tmp/config.json" FAKE_SNMP="$tmp/snmp" FAKE_METRICS="$tmp/metrics" \
      FAKE_CURL_LOG="$tmp/curl.log" FAKE_UDP="$tmp/udp"
    bash "$root/scripts/compare-deployments.sh" 127.0.0.1 root@127.0.0.2
  ) >"$tmp/compare.out" 2>&1
  rc=$?
  kill "$stun_pid" 2>/dev/null; wait "$stun_pid" 2>/dev/null
  assert_no_canary "compare-deployments output" "$tmp/compare.out"
  assert_no_canary "compare-deployments saved files" "$tmp/compare"
  local missing="" want
  for want in '==================== A: 127.0.0.1 (meet.example.test)' '==================== B: root@127.0.0.2 (meet.example.test)' \
              'WARN retired-env' 'stun.sent=5 stun.answered=5 stun.loss_pct=0.0 stun.rtt_median_ms=' \
              'rtt min/avg/max/mdev' 'Resume: pmtu 1500' '-env.TURN_CPUS=0.5' '+install.domain=meet.example.test' \
              '+env.TRUSTED_PROXY_CIDRS=127.0.0.1/32'; do
    grep -qF -- "$want" "$tmp/compare.out" || missing="$missing
    $want"
  done
  if [ "$rc" -eq 0 ] && [ -z "$missing" ]; then
    pass "compare-deployments snapshots both hosts, runs doctor, measures links and diffs"
  else
    fail "compare-deployments (rc=$rc), missing:$missing"; sed 's/^/  /' "$tmp/compare.out" | head -80
  fi
}

test_snapshot_redacts_and_collects
test_snapshot_counts_own_udp_drops
test_live_doctor_finds_problems
test_doctor_fixtures
test_compare_deployments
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
