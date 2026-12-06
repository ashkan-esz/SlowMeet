FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build

WORKDIR /src
ARG TARGETARCH
COPY go.mod go.sum ./
# go.mod replaces pion/ice with the patched copy in third_party/ (see
# third_party/README.md), so it must exist before modules are resolved.
COPY third_party ./third_party
RUN go mod download
COPY . .
# .git is not in the build context, so the commit comes in as VCS_REF and is
# stamped into the binary for runtime_info and slowmeet_build_info.
ARG VCS_REF=unknown
RUN build_arch="${TARGETARCH:-$(go env GOARCH)}" \
  && CGO_ENABLED=0 GOOS=linux GOARCH="$build_arch" go build -trimpath -buildvcs=false \
    -ldflags="-s -w -X main.revision=${VCS_REF}" -o /out/slowmeet .

FROM alpine:3.20
ARG VERSION=dev
ARG VCS_REF=unknown
ARG BUILD_DATE=unknown

RUN addgroup -S -g 10001 slowmeet \
  && adduser -S -D -H -u 10001 -G slowmeet slowmeet
WORKDIR /app
COPY --from=build --chown=10001:10001 /out/slowmeet /app/slowmeet
RUN mkdir -p /app/data && chown 10001:10001 /app/data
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
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/health || exit 1
STOPSIGNAL SIGTERM
ENTRYPOINT ["/app/slowmeet"]
