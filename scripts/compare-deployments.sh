#!/usr/bin/env bash
# Compare two SlowMeet deployments from this machine. Read-only on both hosts.
#
#   scripts/compare-deployments.sh HOST_A HOST_B
#
# For each host it streams scripts/diagnose-vps-regression.sh over
# `ssh root@HOST 'bash -s snapshot'` (nothing is copied to or written on the
# host), runs `doctor` on the snapshot locally, and measures the link from
# here: ping summary, a STUN Binding probe to :3478 (loss and median RTT), an
# HTTPS request timed with curl (HTTP version included), and the tracepath PMTU.
# Then it prints a unified diff of the two snapshots.
#
# HOST may be `user@host`; a bare host means root@host. Snapshots carry no
# secret values (see the snapshot notes in diagnose-vps-regression.sh).
#
# Knobs: COMPARE_OUT_DIR (where snapshots and the report are kept; default a
# new private directory under $TMPDIR), COMPARE_SKIP_LINK=1 (no link
# measurements), COMPARE_PING_COUNT (10), COMPARE_STUN_COUNT (50 requests,
# 20 ms apart), COMPARE_STUN_PORT (3478), COMPARE_SSH (ssh command).
#
# Link numbers are direct: curl runs with --noproxy '*' so an HTTPS_PROXY in
# this shell (for example a local proxy on localhost:2080) is not measured.
set -u

if [ "$#" -ne 2 ]; then
  sed -n '2,23p' "$0"; exit 2
fi

root="$(cd "$(dirname "$0")/.." && pwd)"
diag="$root/scripts/diagnose-vps-regression.sh"
SSH="${COMPARE_SSH:-ssh}"
PING_COUNT="${COMPARE_PING_COUNT:-10}"
STUN_COUNT="${COMPARE_STUN_COUNT:-50}"
STUN_PORT="${COMPARE_STUN_PORT:-3478}"

umask 077
if [ -n "${COMPARE_OUT_DIR:-}" ]; then
  out="$COMPARE_OUT_DIR"; mkdir -p "$out"
else
  out="$(mktemp -d "${TMPDIR:-/tmp}/slowmeet-compare-XXXXXX")"
fi

target() { case "$1" in *@*) printf '%s\n' "$1" ;; *) printf 'root@%s\n' "$1" ;; esac; }
address() { printf '%s\n' "${1#*@}"; }

# One STUN Binding Request every 20 ms; answers are matched by transaction
# id, so loss and RTT are per request. last_answered_seq shows a path that
# lets the first packets of a flow through and then cuts it.
stun_probe() {
  python3 - "$1" "$2" "$3" <<'EOF'
import os, socket, statistics, struct, sys, time
host, port, count = sys.argv[1], int(sys.argv[2]), int(sys.argv[3])
try:
    dst = (socket.gethostbyname(host), port)
except OSError as e:
    print(f"stun.error=resolve {host}: {e}")
    sys.exit(0)
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.setblocking(False)
pending, rtts, last_seq = {}, [], -1

def drain(until):
    global last_seq
    while time.monotonic() < until:
        try:
            data, _ = s.recvfrom(2048)
        except BlockingIOError:
            time.sleep(0.002)
            continue
        except OSError:
            continue
        if len(data) >= 20 and data[:2] == b"\x01\x01":
            hit = pending.pop(data[8:20], None)
            if hit:
                seq, sent_at = hit
                rtts.append((time.monotonic() - sent_at) * 1000)
                last_seq = max(last_seq, seq)

for seq in range(count):
    tx = os.urandom(12)
    pending[tx] = (seq, time.monotonic())
    try:
        s.sendto(struct.pack(">HHI", 0x0001, 0, 0x2112A442) + tx, dst)
    except OSError:
        pass
    drain(time.monotonic() + 0.02)
drain(time.monotonic() + 1.5)

answered = len(rtts)
line = f"stun.sent={count} stun.answered={answered} stun.loss_pct={100.0 * (count - answered) / count:.1f}"
if rtts:
    rtts.sort()
    p90 = rtts[min(len(rtts) - 1, int(0.9 * len(rtts)))]
    line += f" stun.rtt_median_ms={statistics.median(rtts):.1f} stun.rtt_p90_ms={p90:.1f} stun.last_answered_seq={last_seq}"
print(line)
EOF
}

# Link measurements from this machine to one host.
measure_link() {
  local addr="$1" domain="$2" ip url
  echo "-- ping ($PING_COUNT probes) --"
  ping -n -q -c "$PING_COUNT" -i 0.2 -W 2 "$addr" 2>&1 | tail -n 2
  echo "-- STUN binding to $addr:$STUN_PORT --"
  if command -v python3 >/dev/null 2>&1; then
    stun_probe "$addr" "$STUN_PORT" "$STUN_COUNT"
  else
    echo "stun.error=python3 not installed"
  fi
  echo "-- HTTPS timing (curl --noproxy '*', 3 requests) --"
  ip="$(getent ahostsv4 "$addr" 2>/dev/null | awk 'NR == 1 { print $1 }')"
  ip="${ip:-$addr}"
  if [ -n "$domain" ]; then
    url="https://$domain/health"
  else
    url="http://$addr/health"
  fi
  for _ in 1 2 3; do
    # --resolve pins the name to this host even when DNS points elsewhere.
    curl --noproxy '*' -s -o /dev/null --max-time 15 \
      ${domain:+--resolve "$domain:443:$ip"} \
      -w 'http=%{http_version} code=%{http_code} connect=%{time_connect}s tls=%{time_appconnect}s ttfb=%{time_starttransfer}s total=%{time_total}s\n' \
      "$url" 2>&1 || true
  done
  echo "-- tracepath PMTU --"
  timeout 60 tracepath -n -m 25 "$addr" 2>&1 | tail -n 1
}

snapshot_host() {
  local label="$1" host="$2"
  "$SSH" -o BatchMode=yes -o ConnectTimeout=10 "$(target "$host")" 'bash -s snapshot' \
    <"$diag" >"$out/$label.snapshot" 2>"$out/$label.ssh-stderr"
}

host_a="$1"; host_b="$2"
for pair in "A $host_a" "B $host_b"; do
  set -- $pair
  printf 'snapshotting %s (%s)...\n' "$2" "$(target "$2")" >&2
  if ! snapshot_host "$1" "$2" || [ ! -s "$out/$1.snapshot" ]; then
    echo "error: snapshot of $2 failed:" >&2
    sed 's/^/  /' "$out/$1.ssh-stderr" >&2
    exit 1
  fi
done

{
  for pair in "A $host_a" "B $host_b"; do
    set -- $pair
    domain="$(sed -n 's/^install\.domain=//p' "$out/$1.snapshot" | tail -n 1)"
    # No domain file (older installs): use the certificate's first name.
    [ -n "$domain" ] || domain="$(sed -n 's/^cert\.file\.san=\([^,]*\).*/\1/p' "$out/$1.snapshot" | tail -n 1)"
    echo "==================== $1: $2 ${domain:+($domain)} ===================="
    echo "-- doctor --"
    bash "$diag" doctor "$out/$1.snapshot" || true
    if [ "${COMPARE_SKIP_LINK:-0}" != 1 ]; then
      measure_link "$(address "$2")" "$domain"
    fi
    echo
  done
  echo "==================== snapshot diff (A: $host_a, B: $host_b) ===================="
  diff -u --label "A $host_a" --label "B $host_b" "$out/A.snapshot" "$out/B.snapshot" || true
} | tee "$out/report.txt"

echo >&2
echo "snapshots and report kept in $out" >&2
