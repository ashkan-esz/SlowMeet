#!/usr/bin/env bash
# SlowMeet VPS regression diagnostics — READ-ONLY captures, safe during a live call.
#
# Run ON THE VPS (as root or a user in the docker group):
#
#   ./scripts/diagnose-vps-regression.sh baseline    # step 1: snapshot limits/logs/CPU counters
#   ./scripts/diagnose-vps-regression.sh watch 180   # step 2: start this, then reproduce the
#                                                    #         Reconnecting cycle; captures a
#                                                    #         live filtered log timeline
#   SLOWMEET_ADMIN_PASSWORD=... ./scripts/diagnose-vps-regression.sh profile  # step 3: 30s CPU
#                                                    #         profile + heap + goroutine dump
#                                                    #         WHILE the repro is active
#   ./scripts/diagnose-vps-regression.sh summary     # step 4: deltas vs the baseline snapshot
#                                                    #         (throttling, sockets, restarts)
#
#   SLOWMEET_CAPTURE_NOTE="five-device call" \
#     ./scripts/diagnose-vps-regression.sh capture 300
#                                                    # one-shot live-call capture (handoff
#                                                    # step 2): per-interval CPU (user/system
#                                                    # split), throttling, pressure, packet
#                                                    # rates, /metrics quality gauges, and a
#                                                    # filtered log timeline in ONE directory.
#                                                    # Optional binary CPU profile:
#                                                    # SLOWMEET_CAPTURE_PROFILE=1 (+ password).
#
#   ./scripts/diagnose-vps-regression.sh snapshot    # stable text description of the host
#                                                    # (non-secret env, overrides, listeners,
#                                                    # ufw, certs, hooks, sysctls, UDP drops,
#                                                    # metrics, revision) for diffing hosts
#   ./scripts/diagnose-vps-regression.sh doctor [FILE|-]
#                                                    # WARN lines for known misconfigurations,
#                                                    # from a live snapshot or a saved one;
#                                                    # exits 1 when anything warns
#   (scripts/compare-deployments.sh runs both over ssh for two hosts.)
#
# Outputs land in /tmp/slowmeet-diag-<timestamp>-<random>/ (mode 0700) — archive
# that directory and share it (it contains meeting IDs/names from logs; strip
# those if needed). Never put the admin password in shared output; inspect.json
# is saved with the container environment removed.

set -u

CONTAINER="${SLOWMEET_CONTAINER:-}"
ENV_FILE="${SLOWMEET_ENV_FILE:-/opt/slowmeet/.env}"

# Value of KEY in the installer's .env (empty when missing or unreadable).
env_value() {
  [ -r "$ENV_FILE" ] || return 0
  sed -n "s/^$1=//p" "$ENV_FILE" | tail -n 1 | tr -d "\"'\r"
}

# The installer stores the host port it chose in .env; the shell value wins
# when set, and 8080 is the default when neither is present.
HTTP_PORT="${HTTP_PUBLISH_PORT:-$(env_value HTTP_PUBLISH_PORT)}"
HTTP_PORT="${HTTP_PORT:-8080}"
ADMIN_PASSWORD="${SLOWMEET_ADMIN_PASSWORD:-}"
BASELINE_DIR="${SLOWMEET_DIAG_BASELINE_DIR:-}"
DURATION="${2:-180}"
EVENT_RE='webrtc_state_changed|webrtc_connected|webrtc_path|webrtc_closed_by_participant|network_degraded|webrtc_failed|ice_failure_teardown|participant_joined|participant_left|participant_disconnected|participant_reconnect_expired|media_publication_read_stopped|media_publication_replaced_track|ice_candidate_write_failed|video_keyframe_request_failed|sdp_offer_sent|sdp_answer_received|level=(ERROR|WARN)'

# localhost curls must bypass any ambient HTTP proxy (proxy env breaks 127.0.0.1).
export no_proxy="localhost,127.0.0.1" NO_PROXY="localhost,127.0.0.1"

# Sets CONTAINER to the running SlowMeet container. Exits when there is none,
# unless called as `find_container soft`, which returns 1 instead.
find_container() {
  if [ -n "$CONTAINER" ]; then return 0; fi
  CONTAINER="$(docker ps --format '{{.Names}}' 2>/dev/null | grep -i slowmeet | head -1)"
  if [ -z "$CONTAINER" ]; then
    [ "${1:-}" = soft ] && return 1
    echo "error: no running container matching 'slowmeet' found (set SLOWMEET_CONTAINER)" >&2
    exit 1
  fi
}

outdir() {
  # Private from the start: the captures include meeting names and config.
  umask 077
  OUT="$(mktemp -d "/tmp/slowmeet-diag-$(date +%Y%m%d-%H%M%S)-XXXXXX")"
  chmod 700 "$OUT"
}

# Per-user directory holding the baseline pointer. It is not a fixed name in
# /tmp, where another local user could pre-create the file.
state_dir() {
  printf '%s\n' "${HOME:-/root}/.local/state/slowmeet-diag"
}

# Prints `docker inspect` JSON without the container environment, which holds
# ADMIN_PASSWORD, TURN_SHARED_SECRET and MEETING_PASSWORD. Falls back to
# blanking secret-looking variables when jq is not installed.
inspect_redacted() {
  if command -v jq >/dev/null 2>&1; then
    docker inspect "$CONTAINER" | jq 'del(.[].Config.Env)'
  else
    docker inspect "$CONTAINER" | sed -E 's/"(([A-Za-z0-9_]*(PASSWORD|SECRET|TOKEN)[A-Za-z0-9_]*)=)([^"\\]|\\.)*"/"\1REDACTED"/g'
  fi
}

# curl reads the admin password from stdin (a pipe), so it never appears in argv
# (visible to other users through ps) and is never written to disk, even when
# the script is interrupted mid-request.
admin_curl() {
  curl -sf -H @/dev/stdin "$@" < <(printf 'X-Admin-Password: %s\n' "$ADMIN_PASSWORD")
}

cgroup_cpu_stat() {
  # cgroup v2 paths differ by driver: systemd creates docker-<id>.scope under
  # system.slice; cgroupfs driver uses docker/<id>. Try both, fall back to a
  # broad search.
  local id; id="$(docker inspect --format '{{.Id}}' "$CONTAINER")"
  for p in "/sys/fs/cgroup/system.slice/docker-${id}.scope/cpu.stat" \
           "/sys/fs/cgroup/docker/${id}/cpu.stat"; do
    if [ -r "$p" ]; then cat "$p"; return 0; fi
  done
  f="$(find /sys/fs/cgroup -maxdepth 4 -name cpu.stat -path "*${id:0:12}*" 2>/dev/null | head -1)"
  [ -n "$f" ] && cat "$f"
}

cgroup_cpu_pressure() {
  local id; id="$(docker inspect --format '{{.Id}}' "$CONTAINER")"
  for p in "/sys/fs/cgroup/system.slice/docker-${id}.scope/cpu.pressure" \
           "/sys/fs/cgroup/docker/${id}/cpu.pressure"; do
    if [ -r "$p" ]; then cat "$p"; return 0; fi
  done
  true
}

capture_limits() {
  inspect_redacted >"$OUT/inspect.json"
  docker inspect --format 'started_at={{.State.StartedAt}} image={{.Image}} restarts={{.RestartCount}}' "$CONTAINER" | tee "$OUT/state.txt"
  docker inspect --format 'nano_cpus={{.HostConfig.NanoCpus}} cpu_quota={{.HostConfig.CpuQuota}} cpu_period={{.HostConfig.CpuPeriod}} memory={{.HostConfig.Memory}}' "$CONTAINER" | tee -a "$OUT/state.txt"
  docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$CONTAINER" | grep -E 'GOMEMLIMIT|GOMAXPROCS|GOGC' | tee -a "$OUT/state.txt"
  docker inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}} {{index .Config.Labels "org.opencontainers.image.version"}} {{index .Config.Labels "org.opencontainers.image.created"}}' "$CONTAINER" | tee -a "$OUT/state.txt"
  echo '--- runtime view from inside the container ---' >>"$OUT/state.txt"
  docker exec "$CONTAINER" sh -c 'cat /proc/cpuinfo | grep -c processor; cat /sys/fs/cgroup/cpu.max 2>/dev/null || true; cat /sys/fs/cgroup/memory.max 2>/dev/null || true' >>"$OUT/state.txt" 2>&1 || true
}

capture_cpu() {
  cgroup_cpu_stat >"$OUT/cpu.stat.$$" 2>/dev/null
  [ -s "$OUT/cpu.stat.$$" ] && mv "$OUT/cpu.stat.$$" "$1/cpu.stat" || rm -f "$OUT/cpu.stat.$$"
  cgroup_cpu_pressure >"$1/cpu.pressure" 2>/dev/null
  docker stats --no-stream --format '{{.Name}} cpu={{.CPUPerc}} mem={{.MemUsage}}' 2>/dev/null | grep -iE 'slowmeet|coturn' >"$1/docker-stats.txt"
  # UDP sockets in the configured ICE range, from inside the container. The
  # deployment may have moved the range (e.g. 50000-50100 -> something else to
  # dodge path policing); read the bounds from the container env when present.
  ice_min="${ICE_UDP_PORT_MIN:-$(env_value ICE_UDP_PORT_MIN)}"
  ice_min="${ice_min:-50000}"
  ice_max="${ICE_UDP_PORT_MAX:-$(env_value ICE_UDP_PORT_MAX)}"
  ice_max="${ice_max:-50100}"
  docker exec "$CONTAINER" sh -c 'cat /proc/net/udp /proc/net/udp6 2>/dev/null' 2>/dev/null \
    | awk -v min="$ice_min" -v max="$ice_max" '
        # mawk (the Debian/Ubuntu default awk) has no strtonum, so parse the hex port here.
        function hexval(s,   i, v) { v = 0; s = tolower(s); for (i = 1; i <= length(s); i++) v = v * 16 + index("0123456789abcdef", substr(s, i, 1)) - 1; return v }
        { split($2, a, ":"); port = hexval(a[2]); if (port >= min && port <= max) n++ }
        END { print "ice_udp_sockets=" n + 0 " range=" min "-" max }' \
    >"$1/udp-sockets.txt" 2>/dev/null || echo 'ice_udp_sockets=unknown' >"$1/udp-sockets.txt"
}

capture_logs_recent() {
  docker logs -t --since "${LOG_HOURS:-6}h" "$CONTAINER" 2>&1 \
    | grep -E "$EVENT_RE" >"$OUT/logs-recent-filtered.txt" || true
  wc -l "$OUT/logs-recent-filtered.txt"
  for ev in webrtc_failed network_degraded webrtc_connected webrtc_path \
            webrtc_closed_by_participant ice_failure_teardown \
            participant_reconnect_expired participant_disconnected \
            media_publication_read_stopped media_publication_replaced_track; do
    printf '%-40s %s\n' "$ev" "$(grep -c "$ev" "$OUT/logs-recent-filtered.txt" || true)"
  done | tee "$OUT/log-event-counts.txt"
}

# ---------------------------------------------------------------------------
# snapshot / doctor
#
# `snapshot` prints one stable, line-oriented description of the deployment
# (KEY=VALUE lines under "== section ==" headers) so two hosts can be diffed.
# `doctor` reads a snapshot (live, or a saved file) and prints WARN lines for
# known misconfigurations. Neither writes anything on the host.
#
# Secrets never reach the output: env values are printed only for allowlisted
# keys, any key that looks secret is shown as <redacted:set|empty>, and as a
# last pass every secret value found in .env or the container environment is
# replaced wherever it appears in the text.

# Host paths are read below this prefix (the tests point it at a fixture tree).
DIAG_ROOT="${SLOWMEET_DIAG_ROOT:-}"
INSTALL_DIR="${SLOWMEET_INSTALL_DIR:-$DIAG_ROOT/opt/slowmeet}"
SECRET_KEY_RE='PASSWORD|SECRET|CREDENTIAL|KEY|TOKEN'
RETIRED_ENV_KEYS='TURN_CONFIG_FILE TURN_CPUS TURN_MEMORY_LIMIT TURN_PIDS_LIMIT'
CERT_WARN_DAYS="${SLOWMEET_CERT_WARN_DAYS:-21}"
# Non-secret .env keys whose values are printed. Any other key is listed with
# its presence only, so a stale or unknown key still shows up in a diff.
ENV_ALLOWLIST="APP_ENV APP_NAME COMPOSE_FILE CONFIG_FILE DEFAULT_AUDIO_BITRATE \
DEFAULT_VIDEO_CODEC DEFAULT_VIDEO_FPS DEFAULT_VIDEO_QUALITY ENABLE_SCREEN_SHARE \
HTTP_ADDR HTTP_PUBLISH_ADDRESS HTTP_PUBLISH_PORT ICE_IPV4_ONLY ICE_PUBLIC_IP \
ICE_TRANSPORT_POLICY ICE_UDP_PORT_MAX ICE_UDP_PORT_MIN LOG_LEVEL \
MAX_AUDIO_BITRATE MAX_PARTICIPANTS MAX_VIDEO_BITRATE MAX_VIDEO_FPS \
MAX_VIDEO_QUALITY OPUS_DTX_ENABLED RECONNECT_TIMEOUT_SECONDS SIMULCAST_ENABLED \
SLOWMEET_CPUS SLOWMEET_GOGC SLOWMEET_GOMEMLIMIT SLOWMEET_MEMORY_LIMIT \
SLOWMEET_PIDS_LIMIT STUN_SERVERS TRUSTED_PROXY_CIDRS TURN_CERT_DIR \
TURN_CREDENTIAL_TTL_SECONDS TURN_SERVER_ENABLED TURN_SERVER_LISTEN_IP \
TURN_SERVER_PORT TURN_SERVER_REALM TURN_SERVER_RELAY_IP \
TURN_SERVER_RELAY_PORT_MAX TURN_SERVER_RELAY_PORT_MIN TURN_SERVER_TLS_CERT_FILE \
TURN_SERVER_TLS_PORT TURN_TCP_ROTATE_SECONDS TURN_URL TURN_URLS VIDEO_CODECS \
$RETIRED_ENV_KEYS"
SNAPSHOT_METRICS_RE='^slowmeet_(active_participants|peer_connections|turn_allocations|turn_stream_connections|connection_failures_total|reconnects_total|ice_restarts_total|audio_(admission|queue_overflow|queue_expired)_drops_total|audio_write_failures_total|video_frames_dropped_total|video_mailbox_drops_total|last_rtt_ms|last_packet_loss_percent)'

section() { printf '\n== %s ==\n' "$1"; }

# Values of secret-looking keys in KEY=VALUE lines on stdin, one per line.
secret_values() {
  awk -v re="$SECRET_KEY_RE" '
    /^[[:space:]]*#/ { next }
    /^[A-Za-z_][A-Za-z0-9_]*=/ {
      k = $0; sub(/=.*/, "", k); v = substr($0, length(k) + 2)
      gsub(/["\047\r]/, "", v)
      if (toupper(k) ~ re && v != "") print v
    }'
}

# Last line of defence on everything snapshot prints: KEY=VALUE lines with a
# secret-looking key lose their value, and each value in $DIAG_SCRUB (passed
# through the environment, not argv) is replaced wherever it occurs.
scrub_secrets() {
  awk -v re="$SECRET_KEY_RE" '
    BEGIN { n = split(ENVIRON["DIAG_SCRUB"], s, "\n") }
    {
      line = $0
      if (match(line, /^[A-Za-z0-9_.]+=/)) {
        key = substr(line, 1, RLENGTH - 1)
        if (toupper(key) ~ re && substr(line, RLENGTH + 1) !~ /^<redacted:(set|empty)>$/) line = key "=<redacted>"
      }
      for (i = 1; i <= n; i++) {
        if (length(s[i]) < 4) continue
        out = ""; rest = line
        while ((p = index(rest, s[i])) > 0) {
          out = out substr(rest, 1, p - 1) "<redacted>"
          rest = substr(rest, p + length(s[i]))
        }
        line = out rest
      }
      print line
    }'
}

# .env as env.KEY=VALUE lines, sorted, with the rules described above.
snapshot_env() {
  section "env ($ENV_FILE)"
  if [ ! -r "$ENV_FILE" ]; then echo "env.file=unreadable"; return; fi
  awk -v re="$SECRET_KEY_RE" -v allow=" $ENV_ALLOWLIST " '
    /^[[:space:]]*#/ { next }
    /^[A-Za-z_][A-Za-z0-9_]*=/ {
      k = $0; sub(/=.*/, "", k); v = substr($0, length(k) + 2)
      gsub(/["\047\r]/, "", v)
      if (!(k in val)) order[++n] = k
      val[k] = v
    }
    END {
      for (i = 1; i <= n; i++) {
        k = order[i]; v = val[k]; state = (v == "" ? "empty" : "set")
        if (toupper(k) ~ re) print "env." k "=<redacted:" state ">"
        else if (index(allow, " " k " ")) print "env." k "=" v
        else print "env." k "=<unlisted:" state ">"
      }
    }' "$ENV_FILE" | LC_ALL=C sort
}

# Settings the admin page persisted in data/config.json, which override .env.
snapshot_overrides() {
  section "admin overrides (data/config.json)"
  if [ -z "$CONTAINER" ]; then echo "overrides.source=no-container"; return; fi
  json="$(docker exec "$CONTAINER" sh -c 'cat "${CONFIG_FILE:-/app/data/config.json}" 2>/dev/null || cat /app/data/config.json 2>/dev/null' 2>/dev/null)"
  if [ -z "$json" ]; then echo "overrides.file=absent"; return; fi
  if ! command -v jq >/dev/null 2>&1; then echo "overrides.file=present (jq missing; values not shown)"; return; fi
  printf '%s' "$json" | jq -r --arg re "$SECRET_KEY_RE" '
    to_entries[]
    | select(.key | ascii_upcase | test($re) | not)
    | "override.\(.key)=\(.value | tojson)"' 2>/dev/null | LC_ALL=C sort \
    || echo "overrides.file=unparseable"
}

snapshot_install_state() {
  section "installer state"
  local etc="$DIAG_ROOT/etc/slowmeet" f
  for f in proxy-mode container-engine; do
    if [ -r "$etc/$f" ]; then echo "install.$f=$(head -1 "$etc/$f")"; else echo "install.$f=missing"; fi
  done
  if [ -r "$etc/domain" ]; then
    echo "install.domain_file=present"
    echo "install.domain=$(head -1 "$etc/domain")"
  else
    echo "install.domain_file=missing"
  fi
  if [ -e "$INSTALL_DIR/.turn-enabled" ]; then echo "install.turn_marker=present"; else echo "install.turn_marker=missing"; fi
}

snapshot_containers() {
  section "containers"
  if ! command -v docker >/dev/null 2>&1; then echo "containers.available=no"; return; fi
  echo "containers.available=yes"
  echo "container.selected=${CONTAINER:-none}"
  docker ps -a --format '{{.Names}}|{{.Label "com.docker.compose.service"}}|{{.State}}|{{.Image}}' 2>/dev/null \
    | awk -F'|' 'NF >= 3 { printf "container=%s service=%s state=%s image=%s\n", $1, $2, $3, $4 }' | LC_ALL=C sort
}

# The running build next to the checkout it should come from. Installer builds
# carry no revision label, so the image creation time is compared with the
# HEAD commit time as well.
snapshot_revision() {
  section "revision"
  local img created tag_img
  if [ -n "$CONTAINER" ]; then
    echo "revision.label=$(docker inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$CONTAINER" 2>/dev/null)"
    echo "revision.started_at=$(docker inspect --format '{{.State.StartedAt}}' "$CONTAINER" 2>/dev/null)"
    img="$(docker inspect --format '{{.Image}}' "$CONTAINER" 2>/dev/null)"
    echo "revision.container_image_id=$img"
    tag_img="$(docker image inspect --format '{{.Id}}' "$(docker inspect --format '{{.Config.Image}}' "$CONTAINER" 2>/dev/null)" 2>/dev/null)"
    echo "revision.tag_image_id=$tag_img"
    created="$(docker image inspect --format '{{.Created}}' "$img" 2>/dev/null)"
    echo "revision.image_created=$created"
    [ -n "$created" ] && echo "revision.image_created_epoch=$(date -d "$created" +%s 2>/dev/null)"
  fi
  if git -c safe.directory="$INSTALL_DIR" -C "$INSTALL_DIR" rev-parse HEAD >/dev/null 2>&1; then
    echo "revision.checkout_head=$(git -c safe.directory="$INSTALL_DIR" -C "$INSTALL_DIR" rev-parse HEAD)"
    echo "revision.checkout_head_epoch=$(git -c safe.directory="$INSTALL_DIR" -C "$INSTALL_DIR" log -1 --format=%ct)"
    echo "revision.checkout_subject=$(git -c safe.directory="$INSTALL_DIR" -C "$INSTALL_DIR" log -1 --format=%s)"
    echo "revision.checkout_modified_files=$(git -c safe.directory="$INSTALL_DIR" -C "$INSTALL_DIR" status --porcelain --untracked-files=no | wc -l | tr -d ' ')"
  else
    echo "revision.checkout_head=unavailable"
  fi
}

snapshot_host() {
  section "host"
  local virt
  virt="$(systemd-detect-virt 2>/dev/null)"
  echo "host.virt=${virt:-unknown}"
  echo "host.kernel=$(uname -r)"
  echo "host.cpus=$(nproc 2>/dev/null)"
  section "sysctl"
  local k f
  for k in net.core.rmem_max net.core.wmem_max net.core.rmem_default net.core.wmem_default \
           net.core.netdev_max_backlog net.core.default_qdisc net.ipv4.tcp_congestion_control; do
    f="$DIAG_ROOT/proc/sys/$(printf '%s' "$k" | tr . /)"
    if [ -r "$f" ]; then echo "sysctl.$k=$(cat "$f")"; else echo "sysctl.$k=unavailable"; fi
  done
}

# Listening sockets as `listen=PROTO ADDRESS PROCESS`, without pids, so the
# same service on two hosts diffs as equal.
snapshot_listeners() {
  section "listeners (ss -lntup)"
  ss -lntupH 2>/dev/null | awk '{
      proc = "-"
      if (match($0, /users:\(\("[^"]+"/)) { proc = substr($0, RSTART + 9, RLENGTH - 10) }
      print "listen=" $1 " " $5 " " proc
    }' | LC_ALL=C sort -u
  section "firewall (ufw status)"
  # Rules sorted: hosts that added the same rules in another order diff equal.
  ufw status 2>&1 | awk 'NR <= 3 || /^(Status|To|--)/ { print; next } NF { print | "LC_ALL=C sort" }' | sed 's/^/ufw: /'
}

# Each certificate's names and expiry. Days left is what doctor checks.
cert_lines() {
  local label="$1" pem="$2" end san
  end="$(printf '%s\n' "$pem" | openssl x509 -noout -enddate 2>/dev/null | sed 's/^notAfter=//')"
  [ -n "$end" ] || { echo "cert.$label.status=unparseable"; return; }
  san="$(printf '%s\n' "$pem" | openssl x509 -noout -text 2>/dev/null \
    | grep -o 'DNS:[^,]*' | sed 's/^DNS://' | tr '\n' ',' | sed 's/,$//')"
  echo "cert.$label.san=$san"
  echo "cert.$label.not_after=$end"
  echo "cert.$label.days_left=$(( ( $(date -d "$end" +%s) - $(date +%s) ) / 86400 ))"
}

snapshot_certs() {
  section "certificates"
  local domain file pem
  domain="$(head -1 "$DIAG_ROOT/etc/slowmeet/domain" 2>/dev/null)"
  file="$DIAG_ROOT/etc/slowmeet/certs/fullchain.pem"
  if [ ! -r "$file" ] && [ -n "$domain" ]; then file="$DIAG_ROOT/etc/letsencrypt/live/$domain/fullchain.pem"; fi
  if [ -r "$file" ]; then
    echo "cert.file.path=${file#"$DIAG_ROOT"}"
    cert_lines file "$(cat "$file")"
    # Older installs have no domain file; the certificate still names the host.
    [ -n "$domain" ] || domain="$(openssl x509 -noout -text <"$file" 2>/dev/null | grep -o 'DNS:[^,]*' | head -1 | sed 's/^DNS://')"
  else
    echo "cert.file.path=none"
  fi
  # The certificate actually served on 443 (Caddy may manage its own).
  if [ -n "$domain" ] && command -v openssl >/dev/null 2>&1; then
    pem="$(timeout 5 openssl s_client -connect "${SLOWMEET_DIAG_TLS_ADDR:-127.0.0.1:443}" \
      -servername "$domain" </dev/null 2>/dev/null | sed -n '/BEGIN CERTIFICATE/,/END CERTIFICATE/p')"
    if [ -n "$pem" ]; then cert_lines served "$pem"; else echo "cert.served.status=no-answer"; fi
  fi
}

# Container names a hook line restarts with docker/podman (compose or not).
hook_restart_targets() {
  awk '{
    sub(/#.*/, "")
    n = split($0, t, /[[:space:]]+/); engine = 0
    for (i = 1; i <= n; i++) {
      w = t[i]; sub(/.*\//, "", w)
      if (w ~ /^(docker|podman|docker-compose|podman-compose)$/) { engine = 1; continue }
      if (!engine || w != "restart") continue
      for (j = i + 1; j <= n; j++) {
        a = t[j]
        if (a == "" ) continue
        if (a ~ /^(;|&&|\|\||\||\)|>.*|2>.*)$/) break
        if (a ~ /^-/) { if (a ~ /^(-t|--time|--timeout)$/) j++; continue }
        stop = (a ~ /;$/); gsub(/[;"\047]/, "", a)
        if (a != "" && a !~ /^\$/) print a
        if (stop) break
      }
      engine = 0
    }
  }'
}

snapshot_hooks() {
  section "certbot renewal hooks"
  local le="$DIAG_ROOT/etc/letsencrypt" f found=0
  for f in "$le"/renewal-hooks/pre/* "$le"/renewal-hooks/deploy/* "$le"/renewal-hooks/post/*; do
    [ -f "$f" ] || continue
    found=1
    echo "hook.file=${f#"$DIAG_ROOT"}"
    grep -E '(docker|podman|systemctl|service|restart|reload|kill)' "$f" | grep -vE '^[[:space:]]*#' \
      | sed -E 's/^[[:space:]]+//' | sed "s|^|hook.cmd=${f#"$DIAG_ROOT"}: |"
    hook_restart_targets <"$f" | sed 's/^/hook.restart_target=/'
  done
  for f in "$le"/renewal/*.conf; do
    [ -f "$f" ] || continue
    grep -qE '^(renew_hook|deploy_hook|post_hook|pre_hook)[[:space:]]*=' "$f" && found=1
    grep -E '^(renew_hook|deploy_hook|post_hook|pre_hook)[[:space:]]*=' "$f" | while IFS= read -r line; do
      echo "hook.cmd=${f#"$DIAG_ROOT"}: $line"
      printf '%s\n' "${line#*=}" | hook_restart_targets | sed 's/^/hook.restart_target=/'
    done
  done
  [ "$found" = 1 ] || echo "hook.file=none"
}

# UDP receive-buffer drops: host counters (nstat, not updating its history),
# per-socket drops (ss -uanm), and the container's own network namespace.
snapshot_udp() {
  section "udp counters"
  nstat -asz 2>/dev/null | awk '$1 ~ /^Udp6?(InDatagrams|NoPorts|InErrors|OutDatagrams|RcvbufErrors|SndbufErrors|InCsumErrors|MemErrors)$/ { print "nstat." $1 "=" $2 }'
  local raw
  raw="$(ss -uanmH 2>/dev/null)"
  printf '%s\n' "$raw" | awk '
    /skmem:/ {
      s = $0; sub(/.*skmem:\(/, "", s); sub(/\).*/, "", s)
      n = split(s, f, ","); rb = ""; d = 0
      for (i = 1; i <= n; i++) { if (f[i] ~ /^rb[0-9]+$/) rb = substr(f[i], 3); else if (f[i] ~ /^d[0-9]+$/) d = substr(f[i], 2) + 0 }
      total++; if (d > 0) { with++; sum += d }
      next
    }
    NF >= 4 { local = $4 }
    END { printf "udp.sockets=%d\nudp.sockets_with_drops=%d\nudp.socket_drops_sum=%d\n", total, with, sum }'
  printf '%s\n' "$raw" | awk '
    /skmem:/ { s = $0; if (match(s, /,d[0-9]+\)/)) { d = substr(s, RSTART + 2, RLENGTH - 3) + 0; if (d > 0) { rb = s; sub(/.*,rb/, "", rb); sub(/,.*/, "", rb); print d "\t" local "\t" rb } } next }
    NF >= 4 { local = $4 }' | sort -rn | head -20 \
    | awk -F'\t' '{ printf "udp.socket_drops=%s drops=%s rcvbuf=%s\n", $2, $1, $3 }'
  [ -n "$CONTAINER" ] || return 0
  # What SlowMeet's own open sockets dropped, which the counters above cannot
  # tell from other software on the host. On the host network the container
  # sees every socket of the host, so they are picked by process there.
  local app_drops
  if [ "$(docker inspect --format '{{.HostConfig.NetworkMode}}' "$CONTAINER" 2>/dev/null)" = host ]; then
    app_drops="$(ss -uanmpH 2>/dev/null | awk '
      /users:/ { own = /\(\("slowmeet",/; if (own) n++ }
      /skmem:/ { if (own && match($0, /,d[0-9]+\)/)) sum += substr($0, RSTART + 2, RLENGTH - 3); own = 0 }
      END { if (n) print sum + 0 }')"
  else
    app_drops="$(docker exec "$CONTAINER" sh -c 'cat /proc/net/udp /proc/net/udp6 2>/dev/null' 2>/dev/null \
      | awk '$1 ~ /^[0-9]+:$/ { n++; sum += $NF } END { if (n) print sum + 0 }')"
  fi
  [ -z "$app_drops" ] || echo "udp.app_socket_drops_sum=$app_drops"
  docker exec "$CONTAINER" sh -c 'cat /proc/net/snmp 2>/dev/null' 2>/dev/null | awk '
    $1 == "Udp:" { if (!h) { for (i = 2; i <= NF; i++) name[i] = $i; h = 1 } else { for (i = 2; i <= NF; i++) print "container.nstat.Udp" name[i] "=" $i } }'
  docker exec "$CONTAINER" sh -c 'cat /proc/net/udp /proc/net/udp6 2>/dev/null' 2>/dev/null \
    | awk '$1 ~ /^[0-9]+:$/ { n++; d = $NF + 0; if (d > 0) { w++; s += d } }
      END { printf "container.udp.sockets=%d\ncontainer.udp.sockets_with_drops=%d\ncontainer.udp.socket_drops_sum=%d\n", n, w, s }'
}

snapshot_metrics() {
  section "metrics (selected /metrics values)"
  local m
  m="$(curl -s --noproxy '*' --max-time 5 "http://127.0.0.1:${HTTP_PORT}/metrics" 2>/dev/null | grep -E "$SNAPSHOT_METRICS_RE")"
  if [ -n "$m" ]; then printf '%s\n' "$m" | sed 's/^/metric: /'; else echo "metric: unavailable"; fi
}

snapshot_raw() {
  echo "snapshot.version=1"
  echo "snapshot.taken_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "snapshot.hostname=$(hostname 2>/dev/null)"
  snapshot_host
  snapshot_install_state
  snapshot_env
  snapshot_overrides
  snapshot_containers
  snapshot_revision
  snapshot_listeners
  snapshot_certs
  snapshot_hooks
  snapshot_udp
  snapshot_metrics
}

run_snapshot() {
  # Soft: a host whose app container is down still gets a host snapshot.
  find_container soft || CONTAINER=""
  if [ -n "$CONTAINER" ] && ! docker inspect "$CONTAINER" >/dev/null 2>&1; then CONTAINER=""; fi
  local scrub
  scrub="$( { [ -r "$ENV_FILE" ] && secret_values <"$ENV_FILE"
              [ -n "$CONTAINER" ] && docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$CONTAINER" 2>/dev/null | secret_values
              [ -n "$ADMIN_PASSWORD" ] && printf '%s\n' "$ADMIN_PASSWORD"; } )"
  # stdin is /dev/null: under `ssh host 'bash -s'` the script itself is stdin,
  # and a command reading it would swallow the rest of the script.
  snapshot_raw </dev/null 2>/dev/null | DIAG_SCRUB="$scrub" scrub_secrets
}

# ---- doctor: checks over a snapshot ----------------------------------------
snap_get() { sed -n "s/^$1=//p" "$SNAP" | tail -n 1; }

doctor_report() {
  SNAP="$1"
  warnings=0
  warn() { echo "WARN $1: $2"; warnings=$((warnings + 1)); }
  ok() { echo "ok   $1: $2"; }
  skip() { echo "skip $1: $2"; }

  # 1. Proxy in front of the app, but the app trusts no proxy: client IPs in
  #    logs and rate limits all collapse to the proxy's address.
  local proxies trusted proxy_mode
  proxies="$(sed -n 's/^listen=tcp [^ ]* \(caddy\|haproxy\|nginx\)$/\1/p' "$SNAP" | sort -u | tr '\n' ' ' | sed 's/ $//')"
  proxy_mode="$(snap_get install.proxy-mode)"
  case "$proxy_mode" in caddy|nginx) case " $proxies " in *" $proxy_mode "*) ;; *) proxies="${proxies:+$proxies }$proxy_mode" ;; esac ;; esac
  trusted="$(snap_get env.TRUSTED_PROXY_CIDRS)"
  if [ -z "$proxies" ]; then
    skip trusted-proxy "no caddy, haproxy or nginx in front of the app"
  elif ! grep -q '^env\.' "$SNAP"; then
    skip trusted-proxy ".env not readable"
  elif [ -z "$trusted" ]; then
    warn trusted-proxy "TRUSTED_PROXY_CIDRS is empty while the app sits behind $(printf '%s' "$proxies" | sed 's/ / and /g') (set it to the proxy's source address, e.g. 127.0.0.1/32,::1/128)"
  else
    ok trusted-proxy "TRUSTED_PROXY_CIDRS=$trusted behind $proxies"
  fi

  # 2. Keys from the coturn era that nothing reads any more.
  local retired="" k
  for k in $RETIRED_ENV_KEYS; do grep -q "^env\.$k=" "$SNAP" && retired="$retired $k"; done
  if [ -n "$retired" ]; then
    warn retired-env "retired keys still in .env:$retired (coturn was replaced by the built-in relay; remove them)"
  else
    ok retired-env "no retired keys"
  fi

  # 3. Built-in TURN on, but browsers are never offered UDP TURN.
  local turn_on urls udp="" u
  turn_on="$(snap_get env.TURN_SERVER_ENABLED | tr '[:upper:]' '[:lower:]')"
  case "$turn_on" in
    1|t|true|yes|on)
      urls="$(snap_get env.TURN_URLS)"; [ -n "$urls" ] || urls="$(snap_get env.TURN_URL)"
      for u in $(printf '%s' "$urls" | tr ',' ' '); do
        case "$u" in turn:*transport=tcp*) ;; turn:*) udp="$u" ;; esac
      done
      if [ -z "$udp" ]; then
        warn turn-udp "TURN_SERVER_ENABLED=true but TURN_URLS has no UDP turn: URL (got '${urls:-empty}'); clients relay over TCP/TLS only"
      else
        ok turn-udp "UDP TURN offered ($udp)"
      fi ;;
    *) skip turn-udp "built-in TURN is off" ;;
  esac

  # 4. A renewal hook that restarts a container that is not there: renewal
  #    fails (or silently does nothing) on the next run.
  local targets t
  targets="$(sed -n 's/^hook\.restart_target=//p' "$SNAP" | sort -u)"
  if [ -z "$targets" ]; then
    ok renewal-hook "no hook restarts a container"
  elif [ "$(snap_get containers.available)" != yes ]; then
    skip renewal-hook "container list unavailable; hooks restart: $(echo $targets)"
  else
    for t in $targets; do
      if grep -qE "^container=$t |^container=[^ ]* service=$t " "$SNAP"; then
        ok renewal-hook "hook restarts existing container $t"
      else
        warn renewal-hook "a certbot renewal hook restarts '$t', but no such container exists ($(grep -E "^hook\.cmd=.*restart.*$t" "$SNAP" | head -1 | sed 's/^hook\.cmd=//'))"
      fi
    done
  fi

  # 5. The deploy hook matches renewals on /etc/slowmeet/domain; without it,
  #    every certificate renewal on the host refreshes SlowMeet's copies.
  if [ "$(snap_get install.domain_file)" = missing ]; then
    if [ "$(snap_get install.proxy-mode)" != missing ] || grep -q '^hook\.file=/' "$SNAP" || grep -q '^cert\.file\.path=/' "$SNAP"; then
      warn domain-file "/etc/slowmeet/domain is missing (the certbot deploy hook cannot tell SlowMeet's certificate from others; re-run the installer update)"
    else
      skip domain-file "not an installer-managed HTTPS host"
    fi
  else
    ok domain-file "$(snap_get install.domain)"
  fi

  # 6. Certificates close to expiry (file copy and the one served on 443).
  local label days any=0
  for label in file served; do
    days="$(snap_get "cert.$label.days_left")"
    [ -n "$days" ] || continue
    any=1
    if [ "$days" -lt "$CERT_WARN_DAYS" ]; then
      warn cert-expiry "$label certificate expires in $days day(s) ($(snap_get "cert.$label.not_after"); renewal should have run by now)"
    else
      ok cert-expiry "$label certificate: $days days left"
    fi
  done
  [ "$any" = 1 ] || skip cert-expiry "no certificate found"

  # 7. Running build vs the checkout it should come from.
  local head label_rev created head_epoch cid tid
  head="$(snap_get revision.checkout_head)"
  label_rev="$(snap_get revision.label)"
  created="$(snap_get revision.image_created_epoch)"
  head_epoch="$(snap_get revision.checkout_head_epoch)"
  cid="$(snap_get revision.container_image_id)"
  tid="$(snap_get revision.tag_image_id)"
  if [ -z "$head" ] || [ "$head" = unavailable ]; then
    skip revision "no git checkout at /opt/slowmeet"
  elif printf '%s' "$label_rev" | grep -Eq '^[0-9a-f]{7,40}$'; then
    case "$head" in
      "$label_rev"*) ok revision "running ${label_rev:0:12} = checkout HEAD" ;;
      *) warn revision "running revision ${label_rev:0:12} differs from checkout HEAD ${head:0:12}" ;;
    esac
  elif [ -n "$cid" ] && [ -n "$tid" ] && [ "$cid" != "$tid" ]; then
    warn revision "the container runs an older image than the one now tagged (rebuilt but not restarted; HEAD ${head:0:12})"
  elif [ -n "$created" ] && [ -n "$head_epoch" ] && [ "$created" -lt "$head_epoch" ]; then
    warn revision "the running image was built $(( (head_epoch - created) / 60 )) min before checkout HEAD ${head:0:12} was committed (HEAD is not deployed)"
  elif [ -n "$created" ] && [ -n "$head_epoch" ]; then
    ok revision "image built after checkout HEAD ${head:0:12}"
  else
    skip revision "running image has no revision label or build time"
  fi

  # 8. UDP datagrams dropped because one of SlowMeet's sockets had a full
  #    receive buffer. The host's own counter also counts other software, so
  #    it is only shown.
  local drops host_drops rmem
  drops="$(snap_get udp.app_socket_drops_sum)"
  host_drops="$(snap_get nstat.UdpRcvbufErrors)"
  rmem="$(snap_get sysctl.net.core.rmem_max)"
  host_drops="whole host since boot, other software included: ${host_drops:-?}"
  if [ -z "$drops" ]; then
    skip udp-rcvbuf "SlowMeet's UDP sockets were not readable ($host_drops)"
  elif [ "$drops" -gt "${SLOWMEET_RCVBUF_WARN:-100}" ]; then
    warn udp-rcvbuf "SlowMeet's open UDP sockets dropped $drops datagrams on a full receive buffer (net.core.rmem_max=${rmem:-?}; $host_drops); raise rmem_max, or check what else uses the CPU"
  else
    ok udp-rcvbuf "SlowMeet's open UDP sockets dropped $drops datagrams ($host_drops)"
  fi

  echo "doctor: $warnings warning(s)"
  [ "$warnings" -eq 0 ]
}

case "${1:-}" in
  baseline)
    find_container; outdir
    echo "== container: $CONTAINER =="
    capture_limits
    capture_cpu "$OUT"
    capture_logs_recent
    if mkdir -p -m 700 "$(state_dir)" && printf '%s\n' "$OUT" >"$(state_dir)/baseline-dir"; then
      echo "baseline saved in $OUT (snapshot reference for 'summary')"
    else
      echo "error: could not record the baseline in $(state_dir); summary needs SLOWMEET_DIAG_BASELINE_DIR=$OUT" >&2
      exit 1
    fi
    ;;
  watch)
    find_container; outdir
    echo "== watching $CONTAINER logs for ${DURATION}s — reproduce the Reconnecting cycle NOW =="
    # The pipeline runs inside a subshell so its members are its children; killing
    # only the subshell would leave docker logs -f and grep running.
    (
      docker logs -f -t --since 1s "$CONTAINER" 2>&1 \
        | grep -E "$EVENT_RE" --line-buffered \
        | while IFS= read -r line; do echo "$line" | tee -a "$OUT/logs-during-repro.txt"; done
    ) &
    WATCH_PID=$!
    sleep 2
    capture_cpu "$OUT"
    sleep "$DURATION"
    pkill -P "$WATCH_PID" 2>/dev/null
    kill "$WATCH_PID" 2>/dev/null
    wait "$WATCH_PID" 2>/dev/null
    capture_cpu "$OUT"
    echo "repro window captured: $OUT/logs-during-repro.txt ($(wc -l < "$OUT/logs-during-repro.txt" 2>/dev/null || echo 0) lines)"
    ;;
  profile)
    find_container; outdir
    if [ -z "$ADMIN_PASSWORD" ]; then
      echo "error: set SLOWMEET_ADMIN_PASSWORD (the app's admin password)" >&2; exit 1
    fi
    echo "== capturing 30s CPU profile — keep the repro active =="
    profile_fail() {
      echo "error: $1 (SlowMeet is expected on 127.0.0.1:${HTTP_PORT}; set HTTP_PUBLISH_PORT if it differs)" >&2
      exit 1
    }
    admin_curl "http://127.0.0.1:${HTTP_PORT}/debug/pprof/profile?seconds=30" -o "$OUT/cpu-pprof.pb" \
      || profile_fail "CPU profile request failed"
    admin_curl "http://127.0.0.1:${HTTP_PORT}/debug/pprof/heap?seconds=1" -o "$OUT/heap-pprof.pb" \
      || profile_fail "heap profile request failed"
    admin_curl "http://127.0.0.1:${HTTP_PORT}/debug/pprof/goroutine?debug=1" -o "$OUT/goroutines.raw" \
      || profile_fail "goroutine dump request failed"
    head -1 "$OUT/goroutines.raw" >"$OUT/goroutines.txt"
    rm -f "$OUT/goroutines.raw"
    cat "$OUT/goroutines.txt"
    echo "profiles saved in $OUT (analyze locally with: go tool pprof -http=:0 cpu-pprof.pb)"
    ;;
  capture)
    # One-shot live-call capture (handoff step 2): per-interval, timestamped
    # samples of everything the investigation needs, in one directory.
    find_container; outdir
    CAPTURE_INTERVAL="${SLOWMEET_CAPTURE_INTERVAL:-2}"
    PROFILE_SECONDS="${SLOWMEET_CAPTURE_PROFILE_SECONDS:-15}"
    start_epoch="$(date +%s)"
    start_iso="$(date -Iseconds)"
    end_epoch=$(( start_epoch + DURATION ))
    {
      echo "capture_start=$start_iso epoch=$start_epoch"
      echo "requested_duration=${DURATION}s interval=${CAPTURE_INTERVAL}s"
      echo "container=$CONTAINER"
      docker inspect --format 'image={{.Image}} revision={{index .Config.Labels "org.opencontainers.image.revision"}} version={{index .Config.Labels "org.opencontainers.image.version"}}' "$CONTAINER"
      docker inspect --format 'nano_cpus={{.HostConfig.NanoCpus}} cpu_quota={{.HostConfig.CpuQuota}} cpu_period={{.HostConfig.CpuPeriod}}' "$CONTAINER"
      docker exec "$CONTAINER" sh -c 'cat /sys/fs/cgroup/cpu.max 2>/dev/null; cat /sys/fs/cgroup/memory.max 2>/dev/null' || true
      bin_path="$(docker exec "$CONTAINER" sh -c 'readlink -f /proc/1/exe' 2>/dev/null || true)"
      if [ -n "$bin_path" ]; then
        docker exec "$CONTAINER" sha256sum "$bin_path" 2>/dev/null | awk '{print "binary_sha256=" $1 " path=" $2}'
      fi
      docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$CONTAINER" | grep -E 'GOMEMLIMIT|GOMAXPROCS|GOGC' || true
      echo "kernel=$(uname -r)"
      [ -n "${SLOWMEET_CAPTURE_NOTE:-}" ] && echo "workload_note=$SLOWMEET_CAPTURE_NOTE"
    } >"$OUT/metadata.txt"

    finalize_capture() {
      end_iso="$(date -Iseconds)"
      {
        echo "capture_end=$end_iso epoch=$(date +%s)"
        echo "actual_duration=$(( $(date +%s) - start_epoch ))s"
      } >>"$OUT/metadata.txt"
      docker logs -t --since "$(( DURATION + 10 ))s" "$CONTAINER" 2>&1 \
        | grep -E "$EVENT_RE" >"$OUT/logs-capture.txt" || true
      echo "capture complete: $OUT (logs-capture.txt: $(wc -l < "$OUT/logs-capture.txt" 2>/dev/null || echo 0) event lines)"
    }
    trap 'finalize_capture; exit 0' INT TERM

    echo "== capturing $CONTAINER for ${DURATION}s (interval ${CAPTURE_INTERVAL}s) — start/keep the five-device call NOW =="
    echo "outputs: $OUT (stop early with Ctrl-C; metadata records the actual window)"

    # Optional binary CPU profile, taken mid-window so it overlaps the load.
    if [ "${SLOWMEET_CAPTURE_PROFILE:-0}" = "1" ]; then
      if [ -z "$ADMIN_PASSWORD" ]; then
        echo "warn: SLOWMEET_CAPTURE_PROFILE=1 but SLOWMEET_ADMIN_PASSWORD is unset — skipping the CPU profile" >&2
      elif [ "$DURATION" -lt $(( PROFILE_SECONDS + 10 )) ]; then
        echo "warn: duration ${DURATION}s too short for a ${PROFILE_SECONDS}s profile — skipping (raise the duration or lower SLOWMEET_CAPTURE_PROFILE_SECONDS)" >&2
      else
        (
          sleep "$(( DURATION / 3 ))"
          admin_curl "http://127.0.0.1:${HTTP_PORT}/debug/pprof/profile?seconds=$PROFILE_SECONDS" -o "$OUT/cpu-pprof.pb" \
            && echo "cpu profile captured at $(date -Iseconds) -> cpu-pprof.pb"
        ) &
      fi
    fi

    while [ "$(date +%s)" -lt "$end_epoch" ]; do
      now_epoch="$(date +%s)"
      now_iso="$(date -Iseconds)"
      # cgroup CPU with the user/system split the handoff asks for.
      cgroup_cpu_stat | awk -v ts="$now_epoch" -v iso="$now_iso" '
        $1=="usage_usec"{u=$2} $1=="user_usec"{us=$2} $1=="system_usec"{sy=$2}
        $1=="nr_periods"{np=$2} $1=="nr_throttled"{nt=$2} $1=="throttled_usec"{tu=$2}
        END { if (u != "") printf "%s\t%s\tusage_usec=%s user_usec=%s system_usec=%s nr_periods=%s nr_throttled=%s throttled_usec=%s\n", ts, iso, u, us, sy, np, nt, tu }' \
        >>"$OUT/cpu-interval.log" 2>/dev/null
      { printf '%s\t%s\t' "$now_epoch" "$now_iso"; cgroup_cpu_pressure 2>/dev/null | tr '\n' ' '; echo; } \
        >>"$OUT/pressure-interval.log"
      # True process-level user/system split (the app is PID 1 in the container).
      docker exec "$CONTAINER" sh -c 'awk "{print \$14, \$15}" /proc/1/stat 2>/dev/null' 2>/dev/null \
        | awk -v ts="$now_epoch" -v iso="$now_iso" '{ printf "%s\t%s\tutime_ticks=%s stime_ticks=%s\n", ts, iso, $1, $2 }' \
        >>"$OUT/process-interval.log" 2>/dev/null
      # Per-interface packet counters (rates are the post-hoc deltas).
      docker exec "$CONTAINER" sh -c 'cat /proc/net/dev 2>/dev/null' 2>/dev/null \
        | awk -v ts="$now_epoch" -v iso="$now_iso" 'NR>2 { split($1, a, ":"); iface=a[1]; gsub(/[ \t]/, "", iface);
            printf "%s\t%s\t%s rx_bytes=%s rx_packets=%s tx_bytes=%s tx_packets=%s\n", ts, iso, iface, $2, $3, $10, $11 }' \
        >>"$OUT/packets-interval.log" 2>/dev/null
      # Media-quality indicators (unauthenticated, room-global gauges).
      curl -s "http://127.0.0.1:${HTTP_PORT}/metrics" 2>/dev/null \
        | grep -E "^slowmeet_" | awk -v ts="$now_epoch" -v iso="$now_iso" '{ printf "%s\t%s\t%s\n", ts, iso, $0 }' \
        >>"$OUT/metrics-interval.log"
      docker stats --no-stream --format '{{.Name}} cpu={{.CPUPerc}} mem={{.MemUsage}}' 2>/dev/null \
        | grep -iE 'slowmeet|coturn' | awk -v ts="$now_epoch" -v iso="$now_iso" '{ printf "%s\t%s\t%s\n", ts, iso, $0 }' \
        >>"$OUT/docker-stats-interval.log"
      sleep "$CAPTURE_INTERVAL"
    done
    finalize_capture
    ;;
  summary)
    find_container; outdir
    if [ -z "$BASELINE_DIR" ] && [ -r "$(state_dir)/baseline-dir" ]; then
      BASELINE_DIR="$(cat "$(state_dir)/baseline-dir")"
    fi
    if [ -z "$BASELINE_DIR" ] || [ ! -r "$BASELINE_DIR/cpu.stat" ]; then
      echo "error: no baseline found (run 'baseline' first, or set SLOWMEET_DIAG_BASELINE_DIR)" >&2; exit 1
    fi
    capture_cpu "$OUT"
    echo "== CPU throttling delta (baseline -> now) =="
    for metric in nr_periods nr_throttled throttled_usec usage_usec; do
      b="$(awk -v m="$metric" '$1==m {print $2}' "$BASELINE_DIR/cpu.stat")"
      n="$(awk -v m="$metric" '$1==m {print $2}' "$OUT/cpu.stat")"
      printf '%-15s %12s -> %-12s delta=%s\n' "$metric" "${b:-?}" "${n:-?}" "$(( ${n:-0} - ${b:-0} ))"
    done
    echo; echo "== sockets now =="; cat "$OUT/udp-sockets.txt"
    echo "== docker stats now =="; cat "$OUT/docker-stats.txt"
    echo; echo "== restarts check (container recreations reset RestartCount) =="
    docker inspect --format 'restarts={{.RestartCount}} started_at={{.State.StartedAt}}' "$CONTAINER"
    ;;
  snapshot)
    run_snapshot
    ;;
  doctor)
    # doctor FILE (or -) checks a saved snapshot; plain doctor takes one now.
    if [ -n "${2:-}" ]; then
      if [ "$2" = - ]; then snap_file="$(mktemp)"; cat >"$snap_file"; else snap_file="$2"; fi
      [ -r "$snap_file" ] || { echo "error: cannot read snapshot $snap_file" >&2; exit 2; }
      doctor_report "$snap_file"; rc=$?
      [ "$2" = - ] && rm -f "$snap_file"
      exit "$rc"
    fi
    snap_file="$(mktemp)"
    trap 'rm -f "$snap_file"' EXIT
    run_snapshot >"$snap_file"
    doctor_report "$snap_file"
    ;;
  *)
    sed -n '2,39p' "$0"; exit 2
    ;;
esac
