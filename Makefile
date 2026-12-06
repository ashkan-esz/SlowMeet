SHELL := /bin/sh

APP_NAME ?= slowmeet
CONTAINER_IMAGE ?= slowmeet
IMAGE_TAG ?= dev
VERSION ?= dev
VCS_REF ?= local
BUILD_DATE ?= unknown
RELEASE_IMAGE ?= ghcr.io/ashkan-esz/slowmeet
RELEASE_TAG ?=
RELEASE_VERSION = $(patsubst v%,%,$(RELEASE_TAG))
RELEASE_VCS_REF ?= $(shell git rev-parse HEAD)
RELEASE_BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
RELEASE_PLATFORMS ?= linux/amd64,linux/arm64
IMAGE_PLATFORM ?= linux/amd64
GO ?= go
NODE ?= node
COMPOSE ?= docker compose
DOCKER_COMPOSE ?= docker compose -f docker-compose.yml
PODMAN_COMPOSE ?= podman compose -f podman-compose.yml

.PHONY: help run build test cover vet fmt fmt-check tidy \
	test-js test-js-syntax test-camera-subscriptions test-admin test-protocol test-connection-methods test-opus-dtx test-music-mode test-video-quality test-video-codec test-relay-rotation test-plain-relay-probe test-adaptation test-room-network-scenarios test-screen-share-adaptation test-remote-camera-video test-camera-quality test-layout test-chat-notifications test-muted-speech-warning test-chat-history test-chat-rate-budget test-meeting-status test-renegotiation-queue test-reconnect-policy test-remote-track-memory test-netem-tiers test-audio-continuity test-signaling-relay test-remote-screen-video test-video-fit test-keyboard-inset test-camera-flip test-participant-identity test-media-profile test-participant-delay test-connection-history test-media-fixes test-error-routing test-hand-state-version test-connection-ui-fixes test-media-e2e test-connection-methods-e2e test-media-e2e-netns test-media-e2e-screen-share test-media-e2e-picker test-media-e2e-real test-media-e2e-real-single smoke \
	check docker-build docker-up docker-turn-up docker-down docker-logs \
	podman-check podman-build podman-up podman-turn-up podman-down podman-logs \
	container-config container-parity image-build image-build-podman image-commit image-check release-preflight \
	image-publish image-publish-docker image-publish-podman \
	test-login-url test-load-watchdog test-dead-connection test-i18n test-path-memory test-settings-groups test-select-picker test-quality-slider test-weaknet test-weaknet-extended test-known-failing-go \
	test-media-e2e-four-netns test-media-e2e-four-netns-strict test-media-e2e-four-resilience test-media-e2e-four-resilience-slow \
	test-media-e2e-four-reconnect test-media-e2e-four-reconnect-expiry test-soak-netns-strict

help: ## Show available commands
	@awk 'BEGIN {FS = ":.*##"; printf "Usage: make <target>\n\nTargets:\n"} /^[a-zA-Z0-9_.-]+:.*##/ {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

run: ## Run the service locally
	$(GO) run .

build: ## Build the application binary
	$(GO) build -trimpath -o $(APP_NAME) .

test: ## Run all Go tests with the race detector
	$(GO) test -race ./...
	cd third_party/pion-ice && $(GO) test -race -run 'Legacy|RemoteCandidate|DuplicateLocalAddress|FollowNomination|ControllingFailover|BackupKeepalive|ControllingNomination|RawUDP' .

cover: ## Run Go tests with a coverage report
	$(GO) test -race -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | tail -1

vet: ## Run Go vet
	$(GO) vet ./...

fmt: ## Format Go source files
	$(GO) fmt ./...

fmt-check: ## Fail if Go source files need formatting
	@test -z "$$(gofmt -l .)" || { \
		echo "Go files need formatting:"; \
		gofmt -l .; \
		exit 1; \
	}

tidy: ## Synchronize Go module dependencies
	$(GO) mod tidy

test-js: ## Run all JavaScript checks
	$(MAKE) test-js-syntax test-camera-subscriptions test-admin test-protocol test-connection-methods test-login-url test-load-watchdog test-dead-connection test-i18n test-opus-dtx test-music-mode test-video-quality test-video-codec test-relay-rotation test-plain-relay-probe test-path-memory test-settings-groups test-select-picker test-quality-slider test-adaptation test-room-network-scenarios test-screen-share-adaptation test-remote-camera-video test-camera-quality test-layout test-chat-notifications test-muted-speech-warning test-chat-history test-chat-rate-budget test-meeting-status test-renegotiation-queue test-reconnect-policy test-remote-track-memory test-netem-tiers test-audio-continuity test-signaling-relay test-remote-screen-video test-video-fit test-keyboard-inset test-camera-flip test-participant-identity test-media-profile test-participant-delay test-connection-history test-media-fixes test-error-routing test-connection-ui-fixes test-publish-stats-retry test-hand-state-version

test-js-syntax: ## Syntax-check every browser JavaScript file
	@status=0; \
	for file in web/js/*.js web/js/i18n/*.js; do \
		$(NODE) --check "$$file" || status=1; \
	done; \
	exit $$status

test-admin: ## Test the admin dashboard
	$(NODE) scripts/test-admin.js

test-protocol: ## Test the signaling protocol
	$(NODE) scripts/test-protocol.js

test-connection-methods: ## Test strict ICE server selection by connection method
	$(NODE) scripts/test-connection-methods.js

test-load-watchdog: ## Test the recovery of a page load on a dead connection
	$(NODE) scripts/test-load-watchdog.js

test-dead-connection: ## Test giving up on connections that have silently died
	$(NODE) scripts/test-dead-connection.js

test-login-url: ## Test login link query parsing and updates
	$(NODE) scripts/test-login-url.js

test-i18n: ## Test page language selection and translation catalogs
	$(NODE) scripts/test-i18n.js

test-opus-dtx: ## Test the per-participant Opus DTX (silence suppression) switch
	$(NODE) scripts/test-opus-dtx.js

test-music-mode: ## Test the per-participant Music mode (stereo, no voice processing) switch
	$(NODE) scripts/test-music-mode.js

test-video-quality: ## Test the participant video limits (Custom profile, screen share, incoming quality)
	$(NODE) scripts/test-video-quality.js

test-video-codec: ## Test the video codec choice and its SDP rewrite
	$(NODE) scripts/test-video-codec.js

test-relay-rotation: ## Test TURN/TCP and TURN/TLS relay rotation scheduling
	$(NODE) scripts/test-relay-rotation.js

test-plain-relay-probe: ## Test the plain-relay probe verdict, memory, and suspension guard
	$(NODE) scripts/test-plain-relay-probe.js

.PHONY: test-pion-ice-patch
test-pion-ice-patch: ## Run upstream pion/ice's tests and the patch's guard tests against third_party/pion-ice
	scripts/test-pion-ice-patch.sh

.PHONY: test-controlling-failover-e2e
test-controlling-failover-e2e: ## Cut a direct UDP path in Chromium (private netns) and check the SFU moves to the relay by itself
	./scripts/test-controlling-failover-e2e-netns.sh

.PHONY: test-controlled-failover-e2e test-return-to-direct-e2e
test-controlled-failover-e2e: ## The same cut without ICE restarts, so Chromium usually controls and the SFU fails over as the controlled agent
	FAILOVER_E2E_RESTART=0 FAILOVER_E2E_WAIT_SECONDS=8 ./scripts/test-controlling-failover-e2e-netns.sh

test-return-to-direct-e2e: ## Restart ICE during a short direct outage in Chromium (private netns) and check the call leaves the relay again
	FAILOVER_E2E_MODE=return ./scripts/test-controlling-failover-e2e-netns.sh

.PHONY: test-relay-rotation-e2e
test-relay-rotation-e2e: ## Verify rotating TURN methods, in-place method switching, and the Automatic relay handoff in Chromium
	$(NODE) scripts/test-relay-rotation-e2e.js

.PHONY: test-builtin-turn-e2e
test-builtin-turn-e2e: ## Verify TURN over UDP and TCP through the built-in relay in Chromium
	$(NODE) scripts/test-builtin-turn-e2e.js

test-path-memory: ## Test remembered direct-UDP failure freshness rules
	$(NODE) scripts/test-path-memory.js

test-settings-groups: ## Test the collapsible settings sidebar groups
	$(NODE) scripts/test-settings-groups.js

test-quality-slider: ## Test the phone Upload quality switch and slider
	$(NODE) scripts/test-quality-slider.js

test-select-picker: ## Test the chips and expanding lists that stand in for sidebar selects
	$(NODE) scripts/test-select-picker.js

test-adaptation: ## Test media adaptation behavior
	$(NODE) scripts/test-adaptation.js

test-room-network-scenarios: ## Test the Auto quality ladder on fast links and in mixed-quality four-person rooms
	$(NODE) scripts/test-room-network-scenarios.js

test-screen-share-adaptation: ## Test screen-share sender rate adaptation
	$(NODE) scripts/test-screen-share-adaptation.js

test-remote-camera-video: ## Test remote camera playback binding and recovery
	$(NODE) scripts/test-remote-camera-video.js

test-camera-quality: ## Test camera quality acceptance rules
	$(NODE) scripts/test-camera-quality.js

test-camera-subscriptions: ## Test the shared remote camera subscription list
	$(NODE) scripts/test-camera-subscriptions.js

test-layout: ## Test responsive meeting layout behavior
	$(NODE) scripts/test-meeting-layout.js

test-chat-notifications: ## Test notifications for incoming chat messages
	$(NODE) scripts/test-chat-notifications.js

test-muted-speech-warning: ## Test muted speech warning state transitions
	$(NODE) scripts/test-muted-speech-warning.js

test-chat-history: ## Test reconnect-safe chat history application
	$(NODE) scripts/test-chat-history.js

test-chat-rate-budget: ## Test the client mirror of the server chat rate limit
	$(NODE) scripts/test-chat-rate-budget.js

test-meeting-status: ## Test the pre-join and in-meeting status router
	$(NODE) scripts/test-meeting-status.js

test-renegotiation-queue: ## Test the browser renegotiation queue and its app wiring
	$(NODE) scripts/test-renegotiation-queue.js

test-hand-state-version: ## Check per-participant hand_state versions drop stale echoes
	$(NODE) scripts/test-hand-state-version.js

test-error-routing: ## Test which client requests a server error fails
	$(NODE) scripts/test-error-routing.js

test-connection-ui-fixes: ## Check connection UI, offer rollback, and diagnostics guards in app.js
	$(NODE) scripts/test-connection-ui-fixes.js

test-publish-stats-retry: ## Check People panel publish_stats subscription re-send after a refusal
	$(NODE) scripts/test-publish-stats-retry.js

test-reconnect-policy: ## Test the signaling reconnect backoff and Offline budget
	$(NODE) scripts/test-reconnect-policy.js

test-remote-track-memory: ## Test the record used to rebind a resumed participant's tracks
	$(NODE) scripts/test-remote-track-memory.js

test-netem-tiers: ## Test the netns shaping commands without a namespace (default tiers pinned)
	$(NODE) scripts/test-netem-tiers.js

test-audio-continuity: ## Test the per-remote audio gap analysis used by the e2e suites
	$(NODE) scripts/test-audio-continuity.js

test-signaling-relay: ## Test the per-participant signaling relay (blackhole, refuse, reset, delay)
	$(NODE) scripts/test-signaling-relay.js

test-remote-screen-video: ## Test remote screen video binding and cleanup
	$(NODE) scripts/test-remote-screen-video.js

test-video-fit: ## Test the cover/contain choice for camera video in tiles
	$(NODE) scripts/test-video-fit.js

test-keyboard-inset: ## Test on-screen keyboard detection for the chat panel
	$(NODE) scripts/test-keyboard-inset.js

test-camera-flip: ## Test the front/back camera switch choices and mirroring
	$(NODE) scripts/test-camera-flip.js

test-participant-identity: ## Test participant initials and avatar hashing
	$(NODE) scripts/test-participant-identity.js

test-media-profile: ## Test the People panel's upload profiles and rates
	$(NODE) scripts/test-media-profile.js

test-participant-delay: ## Test the People panel's delay estimate
	$(NODE) scripts/test-participant-delay.js

test-connection-history: ## Test the connection history model
	$(NODE) scripts/test-connection-history.js

test-media-fixes: ## Test media lifecycle and performance fix wiring
	$(NODE) scripts/test-media-fixes.js

test-media-e2e: ## Run the complete deterministic two-participant Chromium suite
	$(NODE) scripts/test-media-e2e.js

.PHONY: test-media-e2e-four
test-media-e2e-four: ## Run the opt-in four-person generated-media mixed-browser suite
	$(NODE) scripts/test-four-person-e2e.js

.PHONY: test-media-e2e-four-scenario
test-media-e2e-four-scenario: ## Run a subset of the four-person suite: MEDIA_E2E_FOUR_SCENARIO="screen-share,reconnect"
	MEDIA_E2E_FOUR_SCENARIO="$(MEDIA_E2E_FOUR_SCENARIO)" $(NODE) scripts/test-four-person-e2e.js

.PHONY: test-media-e2e-four-list
test-media-e2e-four-list: ## List the four-person suite scenarios
	MEDIA_E2E_FOUR_LIST=1 $(NODE) scripts/test-four-person-e2e.js

test-media-e2e-four-netns: ## Run the four-person mixed-quality room scenarios in an isolated network namespace (MEDIA_E2E_FOUR_JOBS=N runs N shards at once)
	./scripts/test-four-person-e2e-netns.sh

# Keep in sync with the four-person list in .github/workflows/ci.yml.
FOUR_NETNS_CI_SCENARIOS = mixed-quality-room,screen-share-mixed-quality,fluctuating-link,slow-bandwidth-room,reconnect-under-impairment,ice-restart-under-impairment,reconnect-after-expiry-under-impairment,cold-join-under-impairment,blackout-and-recovery,all-distinct-qualities,impaired-sharer-screen-share,delay-and-jitter-links,all-fast-link-top-quality,one-fast-three-bad-uplinks,all-four-impaired,slow-uplink-room,bad-downlink-among-bad-senders,light-senders-after-disturbance

test-media-e2e-four-netns-strict: ## Run the CI four-person netns scenarios with their strict checks (per-pair audio gaps, full-mesh media after recovery)
	MEDIA_E2E_FOUR_STRICT=1 MEDIA_E2E_FOUR_SCENARIO="$(FOUR_NETNS_CI_SCENARIOS)" ./scripts/test-four-person-e2e-netns.sh

test-media-e2e-four-resilience: ## Run the opt-in four-person resilience scenarios (link outages, simultaneous reconnects, relay failover, flapping, bursty and thin links; ~35 min)
	MEDIA_E2E_FOUR_GROUP=resilience ./scripts/test-four-person-e2e-netns.sh

test-media-e2e-four-resilience-slow: ## Run the slow opt-in resilience scenarios (75 s link outage, retry budget to Offline; ~15 min)
	MEDIA_E2E_FOUR_GROUP=resilience-slow ./scripts/test-four-person-e2e-netns.sh

test-media-e2e-four-reconnect: ## Run the clean-link four-person reconnect, identity and replay scenarios on the host (default 5 s grace)
	MEDIA_E2E_FOUR_SCENARIO="signaling-reconnect,chat-unread-and-history,abrupt-close-no-resume,grace-window-churn,token-takeover,late-joiner-replay" $(NODE) scripts/test-four-person-e2e.js

test-media-e2e-four-reconnect-expiry: ## Run the grace-expiry branch of the reconnect scenarios on the host (1 s grace)
	MEDIA_E2E_FOUR_RECONNECT_GRACE=1 MEDIA_E2E_FOUR_SCENARIO="grace-window-churn,signaling-reconnect" $(NODE) scripts/test-four-person-e2e.js

test-connection-methods-e2e: ## Verify live connection method switching and admin policy refresh
	MEDIA_E2E_SCENARIO="connection method switch and admin policy refresh" $(NODE) scripts/test-media-e2e.js

test-media-e2e-netns: ## Test media quality degradation and recovery in an isolated network namespace
	./scripts/test-media-e2e-netns.sh

test-weaknet: ## Run the Go weak-network integration suite in an isolated network namespace (SLOWMEET_WEAKNET_JOBS=N runs N tests at once)
	./scripts/test-go-weaknet.sh

test-weaknet-extended: ## Run the Go weak-network suite including the extended tests (thin uplinks, all-impaired mesh, burst loss)
	SLOWMEET_EXTENDED=1 ./scripts/test-go-weaknet.sh

test-known-failing-go: ## Run the Go tests that pinned B5-B8 (fixed; see docs/network-testing.md) with every known-failing gate open
	SLOWMEET_KNOWN_FAILING=1 SLOWMEET_EXTENDED=1 $(GO) test -race -count=1 -run 'TestHubSimultaneousReconnect|TestHubRestartRejoin|TestResumeSupersededPeerCloseDelay|TestRouterResumedCameraPublisher' ./internal/signaling/ ./internal/media/
	SLOWMEET_KNOWN_FAILING=1 SLOWMEET_EXTENDED=1 SLOWMEET_WEAKNET_RUN='^TestWeakNetImpairedPublisherUplink' ./scripts/test-go-weaknet.sh

.PHONY: test-soak
test-soak: ## Run a sustained synthetic-meeting soak with server CPU/heap profiles: SOAK_PARTICIPANTS=4 SOAK_SECONDS=30
	$(NODE) scripts/test-soak.js

.PHONY: test-soak-netns
test-soak-netns: ## Run the weak-network soak (4 participants, cycling impairment tiers) in an isolated namespace: SOAK_SECONDS=300
	./scripts/test-soak-netns.sh

test-soak-netns-strict: ## Run the weak-network soak with full impaired windows, per-participant audio continuity and reconnects counted from arm time (~7 min)
	SOAK_STRICT=1 ./scripts/test-soak-netns.sh

test-media-e2e-screen-share: ## Run headed generated-content screen-share scenarios
	MEDIA_E2E_PROFILE=screen-share MEDIA_E2E_HEADED=1 MEDIA_E2E_SCREEN_SHARE=1 $(NODE) scripts/test-media-e2e.js

test-media-e2e-picker: ## Run headed native Chromium screen-picker scenarios (manual interaction required)
	MEDIA_E2E_PROFILE=screen-share MEDIA_E2E_HEADED=1 MEDIA_E2E_SCREEN_SHARE_NATIVE=1 $(NODE) scripts/test-media-e2e.js

test-media-e2e-real: ## Run headed real camera and microphone acceptance scenarios
	MEDIA_E2E_PROFILE=real-media MEDIA_E2E_REAL_MEDIA=1 MEDIA_E2E_HEADED=1 $(NODE) scripts/test-media-e2e.js

test-media-e2e-real-single: ## Run headed physical A camera toggles with generated B control
	MEDIA_E2E_PROFILE=real-media MEDIA_E2E_REAL_MEDIA=1 MEDIA_E2E_HEADED=1 MEDIA_E2E_SCENARIO="single physical camera A-first stop/resume with generated B control" $(NODE) scripts/test-media-e2e.js

smoke: ## Run the local HTTP smoke test
	./scripts/smoke.sh

.PHONY: test-vps-diagnostics
test-vps-diagnostics: ## Check the VPS diagnostics, snapshot/doctor and compare-deployments scripts with fakes (needs mawk, openssl, python3, jq)
	bash scripts/test-diagnose-vps-regression.sh

check: fmt-check test vet build test-js ## Run formatting, Go, JavaScript, and smoke-independent checks

docker-build: ## Build the container image
	$(DOCKER_COMPOSE) build

docker-up: ## Build and start the Compose stack
	$(DOCKER_COMPOSE) up -d --build

docker-turn-up: ## Build and start Docker Compose with the built-in TURN relay
	$(DOCKER_COMPOSE) -f deploy/compose.turn.yml up -d --build

docker-down: ## Stop the Compose stack
	$(DOCKER_COMPOSE) down

docker-logs: ## Follow Compose service logs
	$(DOCKER_COMPOSE) logs -f

podman-check: ## Verify Podman Compose is available
	@command -v podman >/dev/null 2>&1 || { \
		echo "Podman is required but was not found in PATH."; \
		exit 1; \
	}
	@$(PODMAN_COMPOSE) version || { \
		status=$$?; \
		echo "Podman Compose preflight failed. Check the Podman runtime and Compose provider."; \
		echo "Retry with: $(PODMAN_COMPOSE) version"; \
		exit $$status; \
	}
	@$(PODMAN_COMPOSE) ps --all >/dev/null || { \
		status=$$?; \
		echo "Podman Compose cannot reach the Podman API socket."; \
		if [ "$$(id -u)" -eq 0 ]; then \
			echo "For rootful Podman, start it with: systemctl enable --now podman.socket"; \
		else \
			echo "For rootless Podman, start it with: systemctl --user enable --now podman.socket"; \
		fi; \
		exit $$status; \
	}

podman-build podman-up podman-turn-up podman-down podman-logs: podman-check

podman-build: ## Build the Podman image
	$(PODMAN_COMPOSE) build

podman-up: ## Build and start the Podman Compose stack
	$(PODMAN_COMPOSE) up -d --build

podman-turn-up: ## Build and start Podman Compose with the built-in TURN relay
	$(PODMAN_COMPOSE) -f deploy/podman-compose.turn.yml up -d --build

podman-down: ## Stop the Podman Compose stack
	$(PODMAN_COMPOSE) down

podman-logs: ## Follow Podman Compose service logs
	$(PODMAN_COMPOSE) logs -f

container-config: podman-check ## Validate Docker and Podman Compose manifests
	$(DOCKER_COMPOSE) config --quiet
	$(DOCKER_COMPOSE) -f deploy/compose.turn.yml config --quiet
	$(DOCKER_COMPOSE) -f deploy/compose.turn.yml -f deploy/compose.host-network.yml config --quiet
	$(PODMAN_COMPOSE) config --quiet
	$(PODMAN_COMPOSE) -f deploy/podman-compose.turn.yml config --quiet

container-parity: ## Verify Docker and Podman build definitions stay synchronized
	@cmp -s Dockerfile Containerfile || { \
		echo "Dockerfile and Containerfile differ."; \
		exit 1; \
	}

image-build: ## Build a versioned Docker image directly
	docker build --file Dockerfile --tag $(CONTAINER_IMAGE):$(IMAGE_TAG) \
		--build-arg VERSION=$(VERSION) \
		--build-arg VCS_REF=$(VCS_REF) \
		--build-arg BUILD_DATE=$(BUILD_DATE) .

image-build-podman: ## Build a versioned Podman image directly
	podman build --format docker --file Containerfile --tag $(CONTAINER_IMAGE):$(IMAGE_TAG)-podman \
		--build-arg VERSION=$(VERSION) \
		--build-arg VCS_REF=$(VCS_REF) \
		--build-arg BUILD_DATE=$(BUILD_DATE) .

image-commit: ## Build the image deploy/install.sh looks for on a server (IMAGE_PLATFORM=linux/arm64 for an ARM one)
	@test -z "$$(git status --porcelain)" || { \
		echo "The working tree must be clean: the image is tied to the current commit."; \
		exit 2; \
	}
	docker build --platform $(IMAGE_PLATFORM) --file Dockerfile \
		--tag $(RELEASE_IMAGE):sha-$(RELEASE_VCS_REF) \
		--build-arg VERSION=master \
		--build-arg VCS_REF=$(RELEASE_VCS_REF) \
		--build-arg BUILD_DATE=$(RELEASE_BUILD_DATE) .

image-check: container-parity image-build image-build-podman ## Build both local container variants

release-preflight: container-parity ## Validate a clean checkout at the requested release tag
	@test -n "$(RELEASE_TAG)" || { echo "Set RELEASE_TAG to a release tag, for example v1.2.3."; exit 2; }
	@scripts/release-tags.sh "$(RELEASE_TAG)" docker "$(RELEASE_IMAGE)" "$(RELEASE_VCS_REF)" >/dev/null
	@set -eu; \
	tag_commit="$$(git rev-parse --verify "refs/tags/$(RELEASE_TAG)^{commit}" 2>/dev/null)" || { \
		echo "RELEASE_TAG=$(RELEASE_TAG) must exist in the local Git checkout."; \
		exit 2; \
	}; \
	if [ "$$tag_commit" != "$$(git rev-parse HEAD)" ]; then \
		echo "HEAD must be checked out at RELEASE_TAG=$(RELEASE_TAG)."; \
		exit 2; \
	fi
	@test -z "$$(git status --porcelain)" || { \
		echo "The working tree must be clean before publishing release images."; \
		exit 2; \
	}

image-publish-docker: release-preflight ## Build and publish Docker release tags to GHCR
	@set -eu; \
	tags="$$(scripts/release-tags.sh "$(RELEASE_TAG)" docker "$(RELEASE_IMAGE)" "$(RELEASE_VCS_REF)")"; \
	set --; \
	for tag in $$tags; do set -- "$$@" --tag "$$tag"; done; \
	docker buildx build --platform "$(RELEASE_PLATFORMS)" --file Dockerfile \
		--build-arg VERSION="$(RELEASE_VERSION)" \
		--build-arg VCS_REF="$(RELEASE_VCS_REF)" \
		--build-arg BUILD_DATE="$(RELEASE_BUILD_DATE)" \
		"$$@" --push .

image-publish-podman: release-preflight ## Build and publish Podman release tags to GHCR
	@command -v podman >/dev/null 2>&1 || { echo "Podman is required but was not found in PATH."; exit 1; }
	@set -eu; \
	manifest="localhost/slowmeet:release-$(RELEASE_VERSION)"; \
	trap 'podman manifest rm "$$manifest" >/dev/null 2>&1 || true' EXIT HUP INT TERM; \
	tags="$$(scripts/release-tags.sh "$(RELEASE_TAG)" podman "$(RELEASE_IMAGE)" "$(RELEASE_VCS_REF)")"; \
	podman manifest rm "$$manifest" >/dev/null 2>&1 || true; \
	podman build --format docker --platform "$(RELEASE_PLATFORMS)" \
		--manifest "$$manifest" --file Containerfile \
		--build-arg VERSION="$(RELEASE_VERSION)" \
		--build-arg VCS_REF="$(RELEASE_VCS_REF)" \
		--build-arg BUILD_DATE="$(RELEASE_BUILD_DATE)" .; \
	for tag in $$tags; do podman manifest push --all "$$manifest" "docker://$$tag"; done

image-publish: image-publish-docker image-publish-podman ## Build and publish Docker and Podman release tags to GHCR
