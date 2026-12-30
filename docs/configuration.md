# Configuration

The complete environment-variable template is [`.env.example`](../.env.example).
Compose reads a neighboring `.env` file; native `go run .` deployments read
environment variables from the shell and do not load `.env` automatically.
Keep files containing credentials private. Environment variables configure
deployment-time settings and secrets; an optional JSON file stores validated
runtime settings changed through `/admin`.

## Passwords and administration

- Set `MEETING_PASSWORD` to require a password when joining the meeting.
- Set `ADMIN_PASSWORD` to use `/admin`. The page shows nothing else until
  it is accepted. If it is unset or empty, the password is `admin`: anyone who
  can reach the page can then change the settings, so set your own on any
  server others can reach. The server logs `admin_password_is_default` at
  startup and keeps `/debug/pprof` off while the default is in use.
- The browser tab keeps the admin password in `sessionStorage` until 1 hour
  after the page was last in use, so a refresh stays signed in; closing the
  tab forgets it.
- Passwords and TURN secrets stay server-side and are not included in public
  configuration responses or application logs.
- Failed password attempts on the join, roster-preview, and admin surfaces are
  throttled per client IP; over the budget, requests are rejected until the
  attempt budget refills.

Each WebSocket connection allows up to five join attempts. Reconnecting clients
can open a fresh connection when needed.

`RECONNECT_TIMEOUT_SECONDS` is how long a disconnected participant keeps their
slot before it is released (default 30, maximum 600). Setting it to `0`
disables the grace period: the slot is released as soon as the connection
drops and reconnects take a fresh slot.

The admin page reports readiness, active participants, peer connections,
reconnects, RTT, packet loss, jitter, and reported audio/video bitrate. It also
controls capacity, media limits, and meeting features. A failed save leaves the
previous settings in place.

## ICE and TURN

`STUN_SERVERS` and `TURN_URLS` accept comma-separated URLs. For networks that
block direct UDP, enable the TURN relay built into SlowMeet and advertise its
UDP, TCP, and TLS transports, for example:

```text
turn:meet.example.com:3478?transport=udp
turn:meet.example.com:3478?transport=tcp
turns:meet.example.com:5349?transport=tcp
```

Set `TURN_SHARED_SECRET` to issue short-lived browser credentials; the relay
verifies them with the same secret. `TURN_CREDENTIAL_TTL_SECONDS` defaults to
24 hours. The built-in relay checks that lifetime when a relay is allocated:
a call that is already relayed goes on past it, and only a new allocation
needs a credential that is still valid. Legacy `TURN_URL`, `TURN_USERNAME`,
and `TURN_PASSWORD` settings remain supported for server-side use; static
credentials are not sent to browsers.

### Built-in TURN relay

SlowMeet relays TURN itself; no separate TURN server is needed. Turn it on
with `TURN_SERVER_ENABLED=true`, or under Docker or Podman Compose by adding
`deploy/compose.turn.yml` or `deploy/podman-compose.turn.yml` (see the
[container deployment guide](container-deployment.md)). It needs
`TURN_SHARED_SECRET`, and `TURN_URLS` naming this host so browsers are told to
use it. With the relay off, none of the settings below are read.

| Setting | Default | Meaning |
| --- | --- | --- |
| `TURN_SERVER_ENABLED` | `false` | Run the relay inside the SlowMeet process |
| `TURN_SERVER_PORT` | `3478` | TURN over UDP and TCP |
| `TURN_SERVER_TLS_PORT` | `5349` | TURN over TLS; `0` turns it off. The listener starts only when both certificate settings are set |
| `TURN_SERVER_TLS_CERT_FILE`, `TURN_SERVER_TLS_KEY_FILE` | empty | PEM certificate chain and key the process can read |
| `TURN_SERVER_REALM` | `slowmeet` | TURN realm; any name works |
| `TURN_SERVER_RELAY_PORT_MIN`, `TURN_SERVER_RELAY_PORT_MAX` | `49152`, `49999` | UDP ports for relay allocations; must not overlap the ICE UDP range |
| `TURN_SERVER_LISTEN_IP` | every address | One local address (IPv4 or IPv6) for the relay's listeners, for host-network and non-container installs |
| `TURN_SERVER_RELAY_IP` | automatic | Local IPv4 address relay sockets bind: one address of this host, not the wildcard, a multicast, or the broadcast address |
| `TURN_SERVER_ALLOCATION_QUOTA` | automatic | Relay allocations one participant's credential may hold at once (1–65535); see below |

What to expect from it:

- **It relays only to this server's media ports.** The only permitted peers
  are `ICE_PUBLIC_IP` and the relay's own address, and only UDP relay
  addresses are offered. On those addresses it forwards only to the SFU's
  port range (`ICE_UDP_PORT_MIN`-`ICE_UDP_PORT_MAX`). Another relay socket is
  reachable only when the SFU itself allocates on the relay, which it does
  only with `ICE_TRANSPORT_POLICY=relay`: under any other policy a
  participant's relay socket reaches the SFU's own ports on the same host, so
  the SFU needs no relay of its own. Relay sockets then belong to participants
  alone and one cannot send to another's. A
  TURN credential, which anyone who can join a meeting receives, therefore
  cannot be used to reach other hosts, private networks, other UDP services on
  this server, or other participants. If you set the ICE port range to `0`
  (any port), the port check is off: every UDP port on the server's own
  address is reachable through the relay, except the relay's own
  `TURN_SERVER_PORT`, which is never a peer. Relayed calls still work. Keep a
  range configured; the relay warns at startup when there is none.
- **Only the listen ports face the network.** Clients must reach
  `TURN_SERVER_PORT` over UDP and TCP and `TURN_SERVER_TLS_PORT` over TCP. The
  relay port range carries traffic only between the relay and the SFU on the
  same host, so it needs neither a firewall rule nor published container
  ports.
- **TURN over TLS can be offered on port 443.** Networks that pass only web
  traffic also drop 3478 and 5349, and port 443 of the host's first address
  belongs to the HTTPS proxy. With a second public address there are two ways
  to give it to the relay, and both leave everything else as it is:
  - Docker bridge network: set `TURN_TLS_PUBLISH=<second address>:443`. The
    relay keeps listening on `TURN_SERVER_TLS_PORT` inside the container and
    only the published side changes (see `deploy/compose.turn.yml`).
    `podman-compose` does not resolve that setting; under Podman add an
    override file of your own with the extra mapping, for example
    `"203.0.113.9:443:5349/tcp"` under `services.slowmeet.ports`.
  - Host network or no container: set `TURN_SERVER_LISTEN_IP=<second
    address>` and `TURN_SERVER_TLS_PORT=443`. The relay then binds only that
    address, for UDP and TCP as well. Binding a port below 1024 needs the
    `CAP_NET_BIND_SERVICE` capability, which the shipped container does not
    have.

  Either way, name the address and port in a `turns:` URL of `TURN_URLS`
  (through a host name the certificate covers), and make the HTTPS proxy
  listen on the first address only instead of on every address.
- **It works behind NAT without hairpinning.** Relay sockets bind
  `ICE_PUBLIC_IP` when this host owns that address, otherwise the address of
  the default route, and then translate the public address to the local one
  themselves. Set `TURN_SERVER_RELAY_IP` only if that choice is wrong for your
  host. On a host that does not own `ICE_PUBLIC_IP` the SFU then gathers its
  IPv4 candidates only on that address, instead of the routed one, since the
  relay delivers media for the public address there (a loopback address, or
  one that is on no interface, is ignored for this and the routed one kept).
  Browsers may therefore see a private address in their relay candidate; that
  is expected. On a host that owns its public address nothing is translated,
  whichever relay address is used.
- **It answers from the address it was asked on.** UDP is bound on each local
  address separately at startup. After adding an address to the host, restart
  SlowMeet. An address that disappears while the relay starts is skipped with
  a warning.
- **It asks for a larger UDP receive buffer.** All TURN-over-UDP clients of
  an address share one listen socket, so each of those sockets requests a
  2 MiB receive buffer. Linux grants the request up to `net.core.rmem_max`
  and gives the socket twice what it granted, the extra covering its own
  per-packet bookkeeping; that doubled size is what it reports, logged as
  `udp_read_buffer` in `turn_server_started`. With the default limit of
  212992 bytes the kernel grants 212992 and the socket gets 425984 (about
  416 KB), twice the untuned buffer; granting the full 2 MiB, logged as
  4194304, needs `net.core.rmem_max` of at least 2097152, for example
  `sysctl -w net.core.rmem_max=2097152`. The SFU's own media
  sockets make the same request (see the ICE port range further down). The
  request never shrinks a buffer. Raise the limit if many participants are
  relayed over UDP and the host drops datagrams (`RcvbufErrors` in the `Udp`
  line of `/proc/net/snmp` grows).
- **A relay that cannot listen stops startup.** If a listen port is taken, the
  process exits with an error naming the port instead of running without a
  relay. A missing certificate is not fatal: TURN over UDP and TCP work, and
  TLS handshakes fail until the files exist. The relay reads the certificate
  when it starts and logs `turn_server_certificate_unavailable` then if it
  cannot, so a wrong path shows at startup and not with the first participant
  who needs TURN over TLS.
- **Certificates reload by themselves.** Replaced certificate files are picked
  up within about 30 seconds, without a restart and without dropping calls.
  A certificate with less than 14 days left, or already expired, is logged as
  `turn_server_certificate_expiring` at startup and then at most once a day
  while clients connect over TLS: renewal has stopped, or its result no longer
  reaches these files. Browsers refuse an expired certificate without the
  relay seeing an error.
- **It shares the app's resource limits.** Relayed media passes through the
  SlowMeet process and counts against `SLOWMEET_CPUS` (0.75 by default, which
  the installer does not change) and `SLOWMEET_MEMORY_LIMIT`. Raise them
  yourself if many participants are relayed and the container is throttled.
- **Stream connections are capped.** TURN over TCP and TURN over TLS each
  hold at most 1024 connections at a time, so connections that are opened and
  left idle cannot take the memory the meeting needs. Further connections wait
  until one closes, and the relay logs `turn_server_connection_limit_reached`
  (at most once a minute per transport). The cap is far above what a full
  room needs. A connection whose TLS handshake fails, or does not finish
  within 10 seconds, is closed at once and does not count. After a transient
  error while accepting (for example no free file descriptor) the listeners
  retry instead of stopping.
  A connection must also obtain an allocation within 30 seconds of being
  accepted (for TLS, of finishing its handshake), or it is closed. Binding
  requests and other frames do not extend that time, so connections opened
  and left idle cannot fill the cap. A connection that holds an allocation is
  closed after 61 minutes without a frame (the longest allocation lifetime
  plus a minute); a browser refreshes far sooner. The relay follows the
  lifetime it granted or last refreshed (a resent Allocate request, which the
  relay answers again without extending the allocation, does not move it):
  once that runs out, the allocation is gone and no longer counts against
  the quota, so the connection has 30 seconds from the end of the lifetime
  to allocate again and is then closed, whatever frames it sends. A client
  cannot hold slots by letting short allocations lapse. A connection whose allocation is released (a
  Refresh with lifetime 0) is back under the 30-second limit counted from
  when it was accepted, which has normally passed, so it closes. TURN over
  UDP and direct calls are unaffected.
- **A client that vanishes is given up after a minute.** A phone that left
  Wi-Fi or a laptop that went to sleep does not close its TURN-over-TCP or TLS
  connection. The relay stops waiting once data it sent has gone
  unacknowledged for 60 seconds (`TCP_USER_TIMEOUT`, Linux only) and frees the
  connection slot and the relay port; with the kernel's defaults that took
  ten to fifteen minutes. ICE gives a path up after 30 seconds, so a call on
  such a connection has already moved to new ones.
- **Media piles up less on a slow TCP downlink.** On TURN over TCP and TLS
  the relay sets a 16 KiB unsent low-water mark on each connection
  (`TCP_NOTSENT_LOWAT`, Linux only): once more than that waits unsent, the
  kernel stops accepting writes until it drains. This is a low-water mark,
  not a hard bound; a write already under way can take the unsent data past
  it. Left to the kernel's defaults the send buffer grows to several
  megabytes, and on a downlink slower than the media sent over it every
  packet arrives seconds late. With the mark, the relay stops reading that
  allocation's relay socket while the connection is full, so the backlog is
  bounded by that UDP socket's receive buffer (about 200 KB of kernel
  memory) instead of several megabytes; what does not fit there is dropped,
  so late media is lost instead of delaying everything behind it. Data
  already sent and awaiting acknowledgement is not limited, so a connection
  that keeps up loses no throughput.
- **Stream data is checked before it is processed.** On TURN over TCP and TLS
  the relay reads each frame's type and length itself and hands the TURN
  library whole frames only. A connection that sends anything other than a
  STUN message or TURN ChannelData is closed. A frame of 1600 bytes or more,
  larger than any relayed media packet, is read past without being stored.
- **One participant cannot take every relay port.** Each admitted session
  gets credentials with a subject of its own: a keyed hash of its session
  under `TURN_SHARED_SECRET`, so the username names no one, and the same
  subject every time the session asks for credentials again. The relay
  counts live allocations per subject and refuses more once it holds
  `TURN_SERVER_ALLOCATION_QUOTA`, answering 486 (Allocation Quota Reached).
  The default is three times what one participant holds on a rotating
  method (see `TURN_TCP_ROTATE_SECONDS`) for every URL in `TURN_URLS`, and at
  least 32: 81 with the default 12-second rotation and three URLs. That
  leaves room for a browser on several networks and for a reconnect whose
  earlier allocations have not expired yet. The quota stops a participant,
  or someone holding a removed participant's credential, from filling the
  relay range; it does not stop one who joins again as a new participant.
  Raise it if `slowmeet_turn_quota_rejections_total` climbs during ordinary
  calls.
- **A full relay port range fails fast.** When every port in
  `TURN_SERVER_RELAY_PORT_MIN`-`TURN_SERVER_RELAY_PORT_MAX` is in use, further
  allocations are refused at once and the relay logs
  `turn_server_relay_ports_exhausted` (at most once a minute). Widen the range
  if you see it.
- **Stopping the process disconnects its clients.** On shutdown the relay
  closes its allocations and every open TURN over TCP and TLS connection.

The log line `turn_server_started` lists the bound addresses, the
unsent-data limit of stream connections (`stream_notsent_lowat`), the relay
address, the SFU ports it forwards to, the allocation quota, and whether the
public address is translated. At startup the relay also warns when `TURN_URLS` cannot lead
browsers to it: `turn_server_without_urls` when it is empty,
`turn_server_tls_url_without_listener` for a `turns:` URL while the TLS
listener is off, and `turn_server_urls_miss_listen_ports` when no URL names
`TURN_SERVER_PORT` or `TURN_SERVER_TLS_PORT` (correct only if a port mapping
or SNI router in front forwards to the relay). It warns with
`turn_server_loopback_relay_address` when it found no address but loopback for
relay sockets while `ICE_PUBLIC_IP` is another address: relayed media would
arrive nowhere, so restart once the network is up or set
`TURN_SERVER_RELAY_IP`.

Rejected credentials (`turn_server_credential_rejected`), denied peers
(`turn_server_peer_denied`), and requests the relay could not serve
(`turn_server_request_failed`, for example a malformed packet or a failed
integrity check) are logged only with `LOG_LEVEL=debug`. While the relay runs,
`/metrics` exports `slowmeet_turn_allocations`: one per relay candidate a
browser currently holds (several per participant on a rotating method), so it
shows how much of the relay port range is in use. It also exports
`slowmeet_turn_stream_connections{transport="tcp"}` and `{transport="tls"}`,
the open TURN over TCP and TLS connections, to compare with the cap of 1024,
and `slowmeet_turn_quota_rejections_total`, the allocations refused because
a participant's credential already held `TURN_SERVER_ALLOCATION_QUOTA`. Each
refusal is logged as `turn_server_allocation_quota_reached` with
`LOG_LEVEL=debug`. `slowmeet_turn_auth_failures_total` counts the requests
refused for their credential, by `reason`: `no_expiry` (a username this relay
did not issue), `expired` (an allocation asked for with a credential older
than `TURN_CREDENTIAL_TTL`) and `integrity` (a wrong password, or a
credential made under another `TURN_SHARED_SECRET`). A client's first request, which carries no credential
yet and is answered with a challenge, is not counted.
`slowmeet_turn_peer_denied_total` counts the permissions refused because the
peer is not this server's SFU. Browsers ask for a permission for every
candidate the SFU offers, so a candidate address the relay does not forward
to can make it rise during ordinary calls; a steep climb with no calls
running points to a credential holder trying to relay to other hosts.

To serve TURN over TLS on port 443 next to the HTTPS proxy, put an SNI router
in front of both and forward the TURN name to `TURN_SERVER_TLS_PORT`; the
container cannot bind ports below 1024 itself.

### External TURN server

To use another TURN server instead, leave `TURN_SERVER_ENABLED` off, name the
server in `TURN_URLS`, and give it the same `TURN_SHARED_SECRET` (for coturn:
`use-auth-secret` with `static-auth-secret`). Restrict the peers it relays to;
SlowMeet browsers only ever need to reach this server's media address.

### Rotating TURN methods

Besides `Direct`, `TURN over UDP`, `TURN over TCP`, and `TURN over TLS`, the
connection-method list offers `TURN over TCP (rotating)` and
`TURN over TLS (rotating)` (`turn-tcp-rotate`, `turn-tls-rotate`). A rotating
method uses the same TURN URLs as its plain counterpart; in addition, the
browser asks the server for an ICE restart every `TURN_TCP_ROTATE_SECONDS`
(default `12`, `0` disables the rotating methods, otherwise 10–600). Chrome
allocates fresh TURN connections, moves media onto them before releasing the
old pair, and closes the old connections about 90 seconds later.

Some access networks start dropping uplink packets on a long-lived real-time
TCP flow about 20 seconds after it starts, which turns into multi-second
freezes; a fresh connection is clean again, so rotation keeps every flow inside
that window. Rotation is separate from recovery restarts: it does not count
toward the client's restart attempts or change the connection status. Expect
about `90 / interval + 1` TURN allocations per rotating participant at any
time, so keep the relay port range comfortably larger than that times the room
size (the built-in relay's default range has 848 ports). The relay logs
`turn_server_relay_range_small` at startup when `MAX_PARTICIPANTS` times that
number exceeds the range; it still starts, since a room rarely has everyone
relayed. Plain TURN methods, Direct, and TURN/UDP never rotate.

Rotation does not interrupt media: the server keeps the previous ICE pair
carrying audio and video until the restarted one is selected (a patched
`pion/ice`, see `third_party/README.md`). During each restart the server holds
one extra UDP port per rotating participant for a few seconds, so keep the
`ICE_UDP_PORT_MIN`-`ICE_UDP_PORT_MAX` range larger than twice the room size.

A rotation gathers only on the TURN URL that already carries the call. The
first connection and every recovery restart use all configured URLs of the
method, so listing two `turns:` URLs as fallbacks for each other costs one TLS
handshake and one allocation per rotation, not two.

A rotation that cannot set up its fresh TURN connection (the server takes no
new connection at that moment, or refuses the allocation because a quota or
its relay port range is used up) leaves the call on the connection it has:
the server keeps answering on the previous ICE pair for as long as the browser
uses it. The browser notices that the call did not move within 6 seconds and
rotates again 5 seconds later, this time on every configured URL of the
method, so a second server takes over when the first one is the problem.
Further tries wait 10 and 20 seconds, and never longer than the rotation
interval. Until one succeeds the call stays on an ageing connection, which is
what a plain TURN method does all the time.

Administrators enable or disable each method on the admin page. A settings
file saved before the rotating methods existed enables each rotating method
whose plain counterpart was enabled.

### Automatic

`Automatic` starts direct. When the direct path dies it moves the call to the
first enabled relay of: rotating TCP, rotating TLS, TCP, TLS. A direct path
that dies within 20 seconds of first connecting (the signature of a network
that polices WebRTC UDP) triggers the move at once; otherwise two failed
episodes do. The failure is remembered in the browser for 24 hours so later
joins start on the relay.

While `Automatic` is on a rotating relay, the browser tests once whether a
plain relay would hold up: about 10 seconds into the call it echoes a 64 kbps
stream through the plain relay for 40 seconds on throwaway connections and
judges the part after the 20-second mark. On a pass it stops rotating (fewer
restarts and TURN allocations) and keeps watching the call's round-trip time;
three samples over 500 ms within ten resume rotation immediately. A pass is
remembered for 1 hour and a fail for 6 hours. An explicitly chosen rotating
method always rotates. The test starts only while the browser's bandwidth
estimate shows at least 150 kbps of room above what the call is sending;
without that room rotation simply continues.

### Changing the method during a call

A method change is applied to the live connection: the browser swaps its ICE
servers and policy and the server restarts ICE, so the signaling socket, room
seat, camera, and microphone all stay. Switching between a plain method and
its rotating variant needs no restart at all. If the new path has not
connected within 8 seconds the client falls back to a full rejoin.

An explicitly chosen plain `TURN over TCP` or `TURN over TLS` is never
changed automatically. When its round-trip time keeps exceeding 500 ms (3 of
the last 10 one-second samples, the same signature rotation exists for) and
the server enables the rotating variant, the meeting shows a banner offering
it; accepting switches in place, declining hides the offer until the method
is changed again. A recovery ICE restart on any TURN-only method waits 5
seconds instead of 12, since there is no other pair for ICE to fall back to.

### Reconnecting

After a dropped call the client reconnects with a delay that doubles from 2
to 30 seconds and stops after 5 attempts ("Offline"). An attempt counts as
recovered only once media is connected again, not when the signaling socket
reopens.

### Quality adaptation and round-trip time

The quality ladder and the automatic video pause judge round-trip time
against the connection's own recent minimum, not only against fixed limits. A
relayed path that sits at 150-250 ms while healthy would otherwise only ever
step down. The fixed limits (healthy below 120 ms, poor above 250 ms, critical
above 500 ms) are the minimum of each band; above a floor of 60 ms the bands
are floor + 60 / + 150 / + 400 ms, with the floor capped at 300 ms.

A step up needs 5 healthy samples. If that step has to be taken back within
15 samples, the next attempt needs twice as many (10, 20, 40, at most 60); a
step that holds restores 5. A link whose capacity lies between two levels
therefore settles on the lower one instead of switching every few seconds.

A hidden tab keeps adapting: it samples every third second instead of every
second, since it still publishes its camera and microphone.

If the page cannot fetch `/ice-config`, it falls back to `Automatic` for that
page load only; the saved connection type is kept and used again once the
configuration loads.

`/metrics` exports `slowmeet_ice_restarts_total{reason="recovery"|"rotate"|"switch"}`.

A rotation restart does not request video keyframes (nothing is lost during
it); recovery and method-switch restarts still do. When `ICE_PUBLIC_IP` is set
and the policy is not `relay`, the server's own peer connections do not use
the TURN servers: the server is directly reachable, including from a browser's
relay, so it would otherwise create unused TURN allocations on every ICE
gathering and rotation. With `ICE_PUBLIC_IP` set they do not use
`STUN_SERVERS` either: the host candidates already carry the public address,
and STUN would only add a duplicate candidate, one more port from
`ICE_UDP_PORT_MIN`-`ICE_UDP_PORT_MAX` per participant, and a wait on the
external STUN server on every gathering and rotation. Browsers still receive
every STUN and TURN server.

`/metrics` also exports `slowmeet_rtcp_relayed_total{type=...}`,
`slowmeet_rtcp_relayed_batches_total`, and
`slowmeet_rtcp_relayed_report_only_batches_total`: the RTCP subscribers send
the SFU about its tracks. Only keyframe requests (PLI, FIR) and NACKs are
forwarded to the publisher; `slowmeet_rtcp_forwarded_batches_total` counts
those batches. REMB is counted (`type="remb"`) and dropped: a publisher applies
a REMB as a send-rate cap for every receiver, so one subscriber on a poor link
would lower the stream for the whole room. The SFU no longer negotiates
`goog-remb`, so browsers do not send it and that count stays at zero.
Receiver reports and transport-cc feedback describe the
SFU-to-subscriber leg and are dropped: the SFU sends the publisher its own
reports and transport-cc feedback for the publisher's leg.
`slowmeet_rtcp_read_errors_total` counts subscriber RTCP batches the SFU
could not read, such as one that does not parse. The batch is skipped and the
sender's RTCP keeps being read, so NACK answers, keyframe-request relay and
transport-cc metering for that track go on; the first such error per sender
is logged as `media_rtcp_read_error`. A sender whose reads fail 1000 times in
a row stops reading its RTCP (`media_rtcp_relay_stopped`). The counter can
also count a few failed reads while a sender is torn down: if the sender's
SRTCP session closes before its first read, every read until the sender stops
fails with an error that is not a closure, so a burst there with no other
symptom is not a bad batch from the subscriber.

`slowmeet_nack_resends_total{result=...}` counts the video packets
subscribers asked for with a NACK that the SFU still held. `sent` were
resent. `suppressed` were not, because the same packet had been resent less
than the subscriber's round trip (from its receiver reports) plus 5 ms
earlier: that request was sent before the earlier resend could have arrived.
`refused` were dropped by the per-stream resend budget that bounds what a
subscriber can draw with NACKs. `early` were not asked for: they are second
copies sent 25 ms after the packet to a subscriber whose download loses
packets and has room for them.

`slowmeet_audio_read_errors_total` and `slowmeet_video_read_errors_total`
count publisher packets the SFU read but could not use, such as one that does
not parse. The packet is skipped and the publication goes on; before, one such
packet ended the publication and froze the tile until the publisher
reconnected. The first per publication is logged as
`media_ingress_read_error`. A packet with a payload type the SFU did not
negotiate is skipped without being counted. The publication still ends when
its track closes, and is kept for a resume as before, or after 1000 failed
reads in a row.

`OPUS_DTX_ENABLED=true` (the default) adds `usedtx=1` to the Opus parameters in
every SDP the server sends, so browsers send discontinuous audio: a
comfort-noise packet every 400 ms while a participant is silent or muted
instead of 50 packets per second. Audio is forwarded to every other
participant, so in a room where one person talks this removes most of the
packets the SFU and the TURN relay handle and most of the audio a listener's
downlink carries. Listeners hear generated comfort noise during the gaps. Set
it to `false` to rule it out while debugging an audio problem; the change
applies to participants who join afterwards.

That setting is the default. Each participant can switch it for their own
outgoing audio with **Silence suppression** in the meeting's Settings; the
choice is remembered in their browser and overrides the server default in
either direction. A browser takes this parameter from the description it
receives, so the page rewrites the server's SDP before applying it and
renegotiates once when the switch changes, which applies it to the live call
(`/ice-config` reports the default as `opus_dtx_enabled`).

Signaling uses WebSocket per-message compression when the browser offers it
(all current browsers do). SDP offers and answers are 5-25 KB of repetitive
text and shrink to about a tenth, which matters most with the rotating
methods' offer/answer pair every `TURN_TCP_ROTATE_SECONDS`.

`ICE_IPV4_ONLY=true` is the default. Set it to `false` only after testing IPv6
on the target networks; the SFU then uses IPv4 and IPv6, still over UDP only,
and never dials out to a client's ICE-TCP candidate. `ICE_PUBLIC_IP` can rewrite host ICE candidates for a
server behind 1:1 NAT; the VPS installer detects and sets the public IPv4
address. The rewrite advertises every gathered address under the public one,
so the server gathers on one IPv4 address only: `ICE_PUBLIC_IP` itself when
the host owns it, otherwise the address of the route to it (the one the NAT
delivers to on a single-homed cloud VM), or `TURN_SERVER_RELAY_IP` when the
built-in relay is enabled with it set. Container bridges and tunnels on the
host are then not advertised. IPv6 is not filtered behind NAT, and when no
route is found nothing is filtered. Allow the configured
`ICE_UDP_PORT_MIN`–`ICE_UDP_PORT_MAX` range through host and provider
firewalls.

Each participant's SFU peer binds at least one port of that range, plus one
per `STUN_SERVERS` URL when `ICE_PUBLIC_IP` is not set, and can hold twice that for a few seconds while it
reconnects or restarts ICE. The server logs `ice_udp_port_range_small` at
startup, and after an admin save, when the range is smaller than twice
`MAX_PARTICIPANTS` times that; it still starts and saves. A peer that finds
no free port logs a `webrtc_library` warning starting `Failed to listen` and
offers no direct candidate. With `ICE_TRANSPORT_POLICY=relay` the SFU binds
no port of the range, so there is no warning.

Each of those sockets carries one participant's whole upload and asks for a
2 MiB kernel receive buffer, as the relay's listen sockets do, so a short
pause in reading it is less likely to drop the participant's media. The
same `net.core.rmem_max` limit applies: with the default the socket gets
425984 bytes (about 416 KB, twice the 212992 granted), and 2097152 or more
grants the full 2 MiB, which the socket gets as 4194304. The size the kernel
reports, twice what it granted, is logged once at startup as
`ice_udp_read_buffer` (`reported`). The buffer takes memory only while
datagrams wait in it.

What the WebRTC library itself reports for a participant's peer (ICE, DTLS,
SRTP, data channels, the interceptors) is logged as `webrtc_library` with the
participant's `participant_id`, the library's `scope` and `pion_level`, and
the `message`. Its warnings and errors are logged at warn level, at most
once a minute for each kind per participant; a later record's `suppressed`
says how many were held back. Those it reports in the normal life of every
peer, such as a close racing a read or a connect, a check sent before any
remote candidate arrived, or an IPv6 address `ICE_PUBLIC_IP` does not map,
are logged at debug level with their `pion_level` kept, so a normal session
logs no `webrtc_library` warning. Its info and debug messages appear only
with `LOG_LEVEL=debug`, at most 20 a second for each kind, and its trace
messages are not logged. The remote ICE password the library logs when a
peer starts ICE is replaced with `[redacted]`. `PION_LOG_*` environment
variables no longer affect the SFU's peers.

## Media limits and diagnostics

### Video codecs

`VIDEO_CODECS=av1,vp9,vp8,h264` (the default) lists the video codecs
participants may send, and `DEFAULT_VIDEO_CODEC=av1` names the one browsers use
unless a participant picks another under Settings. `vp8` must stay in the list:
every browser plays it, so a room always has a codec in common. An unset
default is the newest listed codec. Administrators can change both under
"Video codecs" on the admin page; running calls switch codec without rejoining.

Choosing the default:

| Codec | Picture at low bitrate | Cost for the sending device | Missing on |
|---|---|---|---|
| AV1 | Best | Highest; encoded in software on most devices | Many phones, older Firefox, Safari without AV1 hardware |
| VP9 | Clearly better than VP8 | Moderate | Very few current browsers |
| VP8 | Baseline | Low | Nothing |
| H.264 | About VP8 | Lowest on phones, which encode it in hardware | Browsers on systems without an H.264 codec, which is rare |

AV1 suits slow links when most participants use capable devices. If phones get
hot or drop frames, make VP9 the default. VP8 is the floor every room can fall
to.

The server forwards video without transcoding, so the codec a sender uses is
decided in this order:

1. The participant's own choice under Settings, otherwise the default.
2. Only codecs that every device in the room can play. One device without the
   default takes it away from the whole room while it is there; everyone falls
   back to the newest codec they share (AV1, then VP9, then VP8, then H.264).
   A device counts as playing a codec it both sends and receives, and also AV1
   or VP9 when it cannot encode it but the browser's Media Capabilities API
   reports a smooth, power-efficient decoder for it: in practice a hardware
   decoder, as on a phone with an AV1 decoding block but no AV1 encoder. Such
   a device keeps the codec for everyone else and sends the newest codec it
   can encode itself; Settings says "This device cannot send AV1." A codec the
   browser can only decode in software does not count, so a low-end phone
   never ends up decoding every tile on its CPU. VP8 is always counted.
3. In Automatic, a device that lists a codec but cannot encode it in real time
   steps down to an older one by itself and stays there for the session. A
   codec the participant picked explicitly is not overridden this way.
4. With `SIMULCAST_ENABLED=true`, a camera uses a newer codec only in a
   browser that can send it as separate layers. Chromium-based browsers send
   VP9 and AV1 that way; Firefox does not, so its simulcast cameras stay on
   VP8 or H.264 and Settings says "This browser cannot send AV1 as simulcast
   layers." A browser that claims the ability but packs all layers into one
   stream is caught within a few seconds and returns to VP8 for the session.
5. A browser can list a codec it has no working encoder for (Firefox lists
   H.264 where its H.264 component is not installed). A live camera that
   produces no frame for eight seconds in such a codec gives the codec up for
   the session, also when the participant picked it, and Settings says "This
   device cannot send H.264."
6. A codec the administrator removes is given up at once, even when a
   participant had picked it. That participant is on Automatic, which sends
   the default, until the codec is allowed again.

The fallback is immediate when a limiting device joins. The room returns to
the default about 15 seconds after that device leaves, and a participant
inside the reconnect window (`RECONNECT_TIMEOUT_SECONDS`) still counts, so a
short drop does not switch every encoder twice. A switch costs each viewer one
renegotiation; the media lines it frees are used again by later tracks.

What the app shows:

- Settings, "Video codec": the note under the picker says what is being sent
  and why it is not the wanted codec, for example "Sending VP9. Not everyone
  here can play AV1." Entries the device cannot use are disabled and marked
  "not supported on this device".
- Connection details: the "Video codec" row is the codec the browser reports
  for its outgoing video.
- Admin page: the policy summary names the default and the allowed list, and
  the diagnostics export carries both.

If a whole room sits on VP8 or H.264 although its devices are capable, one
browser is usually still running a page cached from before codec selection:
it reports no codecs, so the server assumes only VP8 and H.264 for it.
Reloading that page fixes it.

`/metrics` reports codec behaviour without participant labels:
`slowmeet_video_publications{codec=...}` is the video streams being published
in each codec (each simulcast layer is a stream),
`slowmeet_video_codec_switches_total` counts streams republished because their
publisher changed codec, and `slowmeet_video_subscriptions_withheld` is how
many camera or screen streams are kept from a participant right now because
the browser cannot decode their codec. The last one should be 0 in a healthy
room: the room rule keeps publishers on codecs everyone plays, so a value that
stays above 0 points at a browser sending a codec it was not asked to.

`/metrics` also says what the server's video path did not pass on, so a dark
or stuttering picture can be told apart from a bad link:
`slowmeet_video_frames_dropped_total{reason=...}` counts whole frames dropped
before sending (`queue_full`: the pacing queue was full, the stream sends more
than `MAX_VIDEO_BITRATE` lets through; `fps_limit`: faster than
`MAX_VIDEO_FPS`; `too_large`: one frame larger than the server buffers),
`slowmeet_video_mailbox_drops_total` counts packets a receiver's send queue
had no room for, and `slowmeet_video_mailbox_peak_packets` is the fullest such
a queue has been (it holds 512).

Video that arrives late without anything being dropped shows in two more
lines: `slowmeet_video_frame_wait_max_ms` is the longest a frame has waited
for the server's pacer since the server started, and
`slowmeet_video_frame_queue_peak_frames` the most frames that have waited at
once (the queue holds 64). A wait of a second or two right after a shared
screen starts on a small bitrate is a large keyframe; a queue peak near 64
means a sender stayed above `MAX_VIDEO_BITRATE`.
`slowmeet_video_keyframes_total` counts the keyframes publishers have sent;
each costs many ordinary frames, so a count that climbs by several a minute
explains a picture that crawls.

The startup `runtime_info` log line names the commit the running app was built
from as `revision`. In an image it comes from the `VCS_REF` build argument; the
installer and the published images set it. A binary built with `go build` in a
checkout reports the commit Go recorded. Otherwise it reads `unknown`. It is
not on `/metrics`, which anyone who reaches the site can read.

`MAX_VIDEO_BITRATE` holds for a sender's average. A frame that has waited
250 ms for the pacer is sent at up to one and a half times that rate, and
one that has waited a second at up to twice, until the backlog is gone:
otherwise a sender encoding at exactly the limit, or the backlog behind a
large keyframe, leaves every viewer seconds behind.

Codec selection and mid-call switches are tested in Chromium and Firefox,
alone and paired with each other in both directions, for every codec, and
with a full-size shared screen in AV1, VP9, and VP8.
Safari and phone browsers have not been tested.

`DEFAULT_VIDEO_QUALITY` sets where a browser with no saved profile starts.
Such a browser joins on the Automatic profile. `low` and `medium` start the
ladder at `normal` (640x360, 400 kbit/s), and `high` starts it at `high`. The
ladder then moves with the link, up to `high`. `very-good` and `ultra` are above
Automatic's ceiling, so they set that fixed profile instead. A profile the user
picks in the browser is saved and wins over this default.

`MAX_VIDEO_QUALITY`, `MAX_VIDEO_BITRATE`, and `MAX_VIDEO_FPS` set hard video
ceilings. The quality limit caps browser profile resolution. The SFU paces
video RTP to the bitrate ceiling and forwards complete frames only; it drops
whole frames when the FPS ceiling or a full pacing queue requires it.
Screen-share senders adapt to the configured bitrate and FPS limits, reducing
frame rate before resolution to preserve text sharpness. `MAX_AUDIO_BITRATE`
sets the separate audio ceiling. Participants choose their own audio upload
quality up to it: Best (96 kbps) is the most speech needs, Studio (128 kbps)
and Max (256 kbps) are for music, sent in stereo when the participant turns on
Music mode, which also captures the microphone without echo cancellation, noise
suppression or automatic gain control and keeps Opus DTX off. The server's audio
limiter allows the RTP headers on top of this ceiling, so a stream sent at
exactly the ceiling is not clipped. Hosts that keep an older `.env` or saved
configuration with `MAX_AUDIO_BITRATE=96000` must raise it to 256000 to offer
Studio and Max.
The built-in `very-good` profile is 720p at 60 FPS and `ultra` is 1080p at
30 FPS. The starter settings allow both with a 3 Mbps video ceiling, a 60 FPS
ceiling, and a 256 kbps audio ceiling.

#### Camera and screen-share defaults and ceilings

These settings tell browsers what to start with and how far a participant may
go. The server checks them, sends them to browsers in `/config`, and sends
them again in the `config_update` message when an administrator changes them.
It does not enforce them on forwarded media: the SFU's own ceilings stay
`MAX_VIDEO_BITRATE` and `MAX_VIDEO_FPS`, which apply to the camera and to a
shared screen alike, so a screen-share ceiling above them has no effect.

| Variable | Default | Allowed values |
|---|---|---|
| `MAX_CAMERA_QUALITY` | `1080p` | `240p`, `360p`, `480p`, `720p`, `1080p` |
| `DEFAULT_CAMERA_QUALITY` | `360p` | the same list, at most `MAX_CAMERA_QUALITY` |
| `DEFAULT_VIDEO_BITRATE` | `0` | `0` (automatic), or 1 to `MAX_VIDEO_BITRATE` bits per second |
| `MAX_SCREEN_FPS` | `30` | 1 to 60 |
| `DEFAULT_SCREEN_FPS` | `0` | `0` (automatic), or 1 to `MAX_SCREEN_FPS` |
| `MAX_SCREEN_BITRATE` | `3000000` | 100000 to 8000000 bits per second |
| `DEFAULT_SCREEN_BITRATE` | `0` | `0` (automatic), or 100000 to `MAX_SCREEN_BITRATE` bits per second |

A default of `0` means automatic: the browser picks the value itself and adapts
it to the link. The JSON keys are the lower-case variable names
(`max_camera_quality`, `default_screen_fps`, and so on). The three defaults
that may be `0` are always present in `/config` and `config_update`, so `0` is
never confused with a missing value.

A default above its ceiling is rejected, at startup and on the admin page.
Lowering a ceiling below the current default is rejected the same way; lower
the default in the same save. Setting `MAX_CAMERA_QUALITY=240p` in `.env`
therefore also needs `DEFAULT_CAMERA_QUALITY=240p`.

#### Settings on the admin page

Every limit and default in this section can be changed on the admin page
without a restart: participants, `DEFAULT_VIDEO_QUALITY`, `MAX_VIDEO_QUALITY`,
`DEFAULT_VIDEO_FPS`, `MAX_VIDEO_FPS`, `MAX_VIDEO_BITRATE`,
`DEFAULT_AUDIO_BITRATE`, `MAX_AUDIO_BITRATE`, the seven settings in the table
above, the codec list and default codec, and screen sharing. The page shows
bitrates in kbps and uses `0` for automatic. A saved value is written to
`CONFIG_FILE` and wins over the environment on every later start; the server
logs which settings the file overrides (`persisted_settings_override_env`),
never their values.

#### Participant video controls

Each participant can lower (never raise past the server) their own video
in Settings → Bandwidth. The choices are stored in the browser.

- **Video profile → Custom (my limits)** adapts to the network like
  Automatic, but climbs up to the participant's own ceiling instead of
  stopping at `high` (480p, 24 FPS, 650 kbps). Camera quality sets the
  ceiling's resolution; **Advanced video** sets its frame rate and maximum
  bitrate. Changing either of those switches the profile to Custom.
- **Screen share frame rate / max bitrate** cap the screen-share budget in
  every profile.
- **Incoming video quality** caps the simulcast layer this participant
  receives (high, medium, low). It is shown only with `SIMULCAST_ENABLED=true`;
  without simulcast there is one layer and nothing to choose.

`MAX_VIDEO_QUALITY`, `MAX_VIDEO_BITRATE` and `MAX_VIDEO_FPS` still bound
every choice: options above them are disabled, and the SFU enforces them.
Settings also shows what the camera actually sends (size, frame rate, and
what limits it), so a participant can see whether a limit took effect.

`/health` and `/ready` expose service health. `/metrics` exposes
Prometheus-compatible counters and the latest network samples, including active
participants, peer connections, reconnects, ICE and DTLS connection failures,
RTT, packet loss, jitter, and reported audio/video bitrate. These are
current-state diagnostics, not a durable event or audit log.

### Media encryption cost

Browsers always encrypt WebRTC media, so the SFU picks the cheapest SRTP
profile for the CPU it runs on. There is no setting. The `runtime_info` startup
log line reports `aes_hw`:

- `aes_hw=true`: AES-128-GCM is preferred. It is the fastest profile with
  hardware AES.
- `aes_hw=false`: the host hides or lacks hardware AES (some VPS plans do), an
  `aes_hardware_missing` warning is logged, and AES-CTR with HMAC-SHA1 is
  preferred because it is the cheapest profile in software. Encryption still
  costs several times more CPU per packet than on a host with hardware AES, so
  a plan that exposes the `aes` CPU flag is the better fix.

Each participant's selected profile is logged once as `webrtc_ciphers`. The
SFU always takes the DTLS server role so that its preference applies. AES-GCM
adds 6 more bytes per packet than HMAC-SHA1. `go test ./internal/webrtc -run
'^$' -bench SRTPEncrypt` measures the profiles on a given machine.

### Media system calls

On Linux (amd64 and arm64) the SFU and the built-in TURN relay read and write
their media sockets with system calls that skip the Go scheduler's
bookkeeping: each participant's media socket, the relay's UDP listener and
relay sockets, and its TCP and TLS connections. On a host with one CPU that
bookkeeping woke a second thread for almost every packet: in a five-person
call it was about two thirds of the process's context switches and a tenth to
a fifth of its CPU time, for direct and for relayed participants alike
(`third_party/README.md`, change 8, `internal/rawsock`, and
`docs/vps-cpu-investigation-measurements.md`). What is sent, when, and every
setting are unchanged.

`MEDIA_RAW_SYSCALLS=0` in the environment switches all of them back to Go's
standard calls, for comparing the two on a given host. It is read once at
startup.
