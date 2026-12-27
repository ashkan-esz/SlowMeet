FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build

WORKDIR /src
ARG TARGETARCH
COPY go.mod go.sum ./
# go.mod replaces pion/ice with the patched copy in third_party/ (see
# third_party/README.md), so its go.mod must exist before modules are resolved.
COPY third_party/pion-ice/go.mod third_party/pion-ice/go.sum ./third_party/pion-ice/
RUN go mod download
# Only what the binary is built from, so that a change to anything else reuses
# the build below. A new top-level package has to be added here.
COPY third_party/pion-ice ./third_party/pion-ice
COPY main.go ./
COPY internal ./internal
COPY web ./web
# The cache mount keeps compiled packages between builds on the same host: the
# next build compiles only the packages that changed.
RUN --mount=type=cache,id=slowmeet-go-build,target=/root/.cache/go-build \
  build_arch="${TARGETARCH:-$(go env GOARCH)}" \
  && CGO_ENABLED=0 GOOS=linux GOARCH="$build_arch" go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/slowmeet .

FROM alpine:3.20

RUN addgroup -S -g 10001 slowmeet \
  && adduser -S -D -H -u 10001 -G slowmeet slowmeet \
  && mkdir -p /app/data && chown 10001:10001 /app/data
WORKDIR /app
COPY --from=build --chown=10001:10001 /out/slowmeet /app/slowmeet
# These differ for every commit. Declared after the RUN above, they leave its
# layer the same from one image to the next, so a pull skips it.
ARG VERSION=dev
ARG VCS_REF=unknown
ARG BUILD_DATE=unknown
# The app names it in its startup log. Set here, not compiled in, so that a
# commit that changes no code reuses the build above.
ENV SLOWMEET_REVISION=$VCS_REF
LABEL org.opencontainers.image.title="SlowMeet" \
      org.opencontainers.image.description="Low-bandwidth WebRTC meeting SFU" \
      org.opencontainers.image.source="https://github.com/ashkan-esz/SlowMeet" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$VCS_REF" \
      org.opencontainers.image.created="$BUILD_DATE"
USER 10001:10001
EXPOSE 8080
EXPOSE 50000-50100/udp
# Built-in TURN relay (only when TURN_SERVER_ENABLED=true): TURN over UDP and
# TCP, and TURN over TLS.
EXPOSE 3478/udp 3478/tcp 5349/tcp
# Each check starts a process in the container, which costs a small VPS more
# CPU than an idle server does; see docker-compose.yml.
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/health || exit 1
STOPSIGNAL SIGTERM
ENTRYPOINT ["/app/slowmeet"]
