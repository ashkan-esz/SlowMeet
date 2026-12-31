# SlowMeet

[![CI](https://github.com/ashkan-esz/SlowMeet/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/ashkan-esz/SlowMeet/actions/workflows/ci.yml)

SlowMeet is a small, self-hosted video meeting app for people on slow or
unstable connections. When a link gets bad, it lowers the video quality, and
pauses the video if it has to, to leave room for the voice.

![A SlowMeet call with five participants](promo/screenshots/call.jpg)

[Install on a server](#install-on-a-server) ·
[Try it locally](#try-it-locally) ·
[Configuration](#configuration) ·
[Development](#development) ·
[Documentation](#documentation)

## Features

- **One room, no accounts.** Each server hosts one meeting, with up to five
  participants by default. People join from a phone or desktop browser with
  nothing to install.
- **Audio first.** Video quality follows the network automatically, and each
  participant can also pause other people's video to save data.
- **The usual meeting tools.** Screen sharing (one person at a time), chat,
  reactions, and raise hand.
- **Works around blocked UDP.** An optional built-in TURN relay carries calls
  over UDP, TCP, or TLS, without a separate TURN server.
- **Admin page.** See live network health and change quality limits without a
  restart.
- **Seven languages.** English, Finnish, German, Italian, Korean, Norwegian,
  and Persian.
- **Light on the server.** A single Go service forwards media without
  transcoding it.

## Install on a server

You need:

- an Ubuntu or Debian VPS with root access
- a domain whose DNS records point to that VPS
- **1 vCPU and 1 GiB RAM** for a five-person room, or **2 vCPU and 2 GiB RAM**
  if the server also relays TURN

These sizes are practical starting points, not benchmarked requirements.

Run the installer. It downloads the current `master` version and runs it as
root, so [read the script](deploy/install.sh) first:

```sh
sudo bash -c 'export DEBIAN_FRONTEND=noninteractive; apt-get update && apt-get install -y ca-certificates curl && curl -fsSL https://raw.githubusercontent.com/ashkan-esz/SlowMeet/master/deploy/install.sh | bash'
```

It asks for your domain, passwords, and whether to enable TURN, then sets up
the containers and HTTPS, and prints the meeting address at the end.

If the server or your hosting provider has a firewall, allow these ports:

| Port | Protocol | Used for |
| --- | --- | --- |
| 80, 443 | TCP | Web page, signaling, and certificates |
| 50000–50100 | UDP | Direct audio and video |
| 3478 | UDP and TCP | TURN, if enabled |
| 5349 | TCP | TURN over TLS, if enabled |

To update later, run the installer again:

```sh
curl -fsSL https://raw.githubusercontent.com/ashkan-esz/SlowMeet/master/deploy/install.sh | sudo bash
```

The [VPS installer guide](docs/install-script.md) explains every change the
script makes, how it handles a busy port 443, and how to uninstall.

### Other ways to deploy

- **Published image, your own proxy.** A
  [smaller installer](docs/install-container-script.md) runs a released
  container image and leaves the firewall, proxy, and TLS to you.
- **Docker or Podman Compose.** See the
  [container deployment guide](docs/container-deployment.md).

## Try it locally

With the Go version named in [`go.mod`](go.mod) installed:

```sh
git clone https://github.com/ashkan-esz/SlowMeet.git
cd SlowMeet
go run .
```

Open [http://localhost:8080](http://localhost:8080) in two browser tabs to join
as two people.

Browsers allow the camera and microphone on `localhost`, but other devices need
HTTPS. To test with a phone on your network, follow the
[local HTTPS guide](docs/local-https.md).

## How it handles weak connections

![A participant on a weak link, with video paused to protect the audio](promo/screenshots/weak-link.png)

- **Less to upload.** SlowMeet is an SFU (selective forwarding unit): you send
  your audio and video once, and the server forwards them to everyone else. In
  a mesh call you would send a separate copy to each person.
- **Video gives way to audio.** SlowMeet measures the connection and lowers
  video quality when it struggles. In critical conditions it can pause the
  video so the audio stays usable.
- **Another path when UDP is blocked.** With TURN enabled, calls can run over
  TCP or TLS instead. Relaying can add some latency.

SlowMeet cannot create bandwidth that is not there. Results depend on each
participant's network and on where the server is, so test on the networks your
participants really use.

```mermaid
flowchart LR
    Browsers[Participant browsers]
    Proxy[TLS reverse proxy]
    App[SlowMeet server<br/>with optional TURN relay]

    Browsers <-->|HTTPS and WebSocket signaling| Proxy
    Proxy <-->|HTTP and WebSocket| App
    Browsers <-->|Audio and video, direct or relayed| App
```

## Configuration

SlowMeet reads its settings from environment variables.
[`.env.example`](.env.example) lists them with comments. Compose reads a `.env`
file; `go run .` does not, so set variables in your shell instead.

These are the ones to know first:

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADMIN_PASSWORD` | `admin` | Password for `/admin` |
| `MEETING_PASSWORD` | none | Password for joining the meeting |
| `MAX_PARTICIPANTS` | `5` | Room size |
| `ICE_PUBLIC_IP` | none | Public address to advertise when the server is behind 1:1 NAT |
| `TURN_SERVER_ENABLED` | `false` | Turns on the built-in TURN relay, which also needs `TURN_SHARED_SECRET` and `TURN_URLS` |

> [!WARNING]
> Set your own `ADMIN_PASSWORD` on any server other people can reach. If it is
> empty, the password is `admin`, and anyone can change your settings.

The [configuration guide](docs/configuration.md) covers TURN, connection
methods, media limits, video codecs, and metrics.

### Admin page and monitoring

![The admin overview with participants, latency, and packet loss](promo/screenshots/admin.png)

The admin page is at `/admin`. Settings saved there are kept across restarts
and take priority over the environment variables.

For monitoring, the server also provides `/health`, `/ready`, and
Prometheus-style `/metrics`. SlowMeet does not ask for a password on these.

### Login links

Add query parameters to the meeting address to fill in the login form:

```text
https://meet.example/?user=Arman&connectionType=turn-tcp&autologin=true
```

| Parameter | Effect |
| --- | --- |
| `user` | Fills in the participant's name |
| `connectionType` | Selects a connection method the server offers: `auto`, `direct`, `turn-udp`, `turn-tcp`, `turn-tls`, `turn-tcp-rotate`, or `turn-tls-rotate` |
| `lang` | Sets the page language: `en`, `de`, `fa`, `fi`, `it`, `ko`, or `no` |
| `autologin=true` | Joins without pressing the button; no other value works |

The browser still asks for camera and microphone permission. Passwords are not
accepted in the link: participants type the meeting password in the form.

## Development

SlowMeet is written in Go with [Pion WebRTC](https://github.com/pion/webrtc),
and the browser side is plain JavaScript with no build step. The checks also
need Node.js.

```sh
make run    # Start the server on port 8080
make check  # Formatting, Go tests, vet, build, and JavaScript checks
make smoke  # Test the HTTP service
make help   # List the available commands
```

Run `make check` before opening a pull request. The
[repository guidelines](AGENTS.md) cover the project layout, code style, and
commit messages.

Bug reports from really bad networks are very welcome in the
[issue tracker](https://github.com/ashkan-esz/SlowMeet/issues). Please include
your browser, your connection method, and what happened to the audio and video.

## Documentation

| Guide | What it covers |
| --- | --- |
| [Configuration](docs/configuration.md) | Settings, TURN, codecs, limits, and metrics |
| [VPS installer](docs/install-script.md) | What the main installer does, updates, and uninstalling |
| [Published-image installer](docs/install-container-script.md) | Installing a released image behind your own proxy |
| [Container deployment](docs/container-deployment.md) | Docker and Podman Compose |
| [Local HTTPS](docs/local-https.md) | Testing with other devices on your network |
| [Architecture essentials](ARCHITECTURE_ESSENTIALS.md) | A short introduction for contributors |
| [Architecture](ARCHITECTURE.md) | The full design, including signaling and media flow |
| [Network testing](docs/network-testing.md) | Simulating slow and lossy links |
| [Browser media tests](docs/media-e2e.md) | End-to-end tests in Chromium |
