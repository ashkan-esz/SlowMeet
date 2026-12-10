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

find_container() {
  if [ -n "$CONTAINER" ]; then return 0; fi
  CONTAINER="$(docker ps --format '{{.Names}}' | grep -i slowmeet | head -1)"
  if [ -z "$CONTAINER" ]; then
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
  *)
    sed -n '2,28p' "$0"; exit 2
    ;;
esac
