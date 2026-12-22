ARG LEGO_IMAGE=goacme/lego:v5.10.3@sha256:0fa29493509862be957ae838f71b1694dc62f57bd39deedad339b9d62d43bbf3

FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine3.24@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS go-build
WORKDIR /src
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
ARG TARGETARCH
ARG TARGETVARIANT
ARG LEGO_IMAGE
ARG VERSION=v1.0.0
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
RUN case "$TARGETARCH/$TARGETVARIANT" in amd64/|arm64/|arm64/v8) ;; arm/v7) export GOARM=7 ;; *) exit 1 ;; esac \
    && lego_version=${LEGO_IMAGE#goacme/lego:v} \
    && GOOS=linux GOARCH="$TARGETARCH" go build -trimpath -buildvcs=false \
    -ldflags="-s -w -X github.com/tuxsu/lego-docker/internal/version.Version=$VERSION -X github.com/tuxsu/lego-docker/internal/version.Commit=$COMMIT -X github.com/tuxsu/lego-docker/internal/version.BuildDate=$BUILD_DATE -X github.com/tuxsu/lego-docker/internal/version.LegoVersion=${lego_version%@*}" \
    -o /out/lego-manager ./cmd/manager

FROM --platform=$BUILDPLATFORM alpine:3.24.4@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS s6-build
ARG TARGETARCH
ARG TARGETVARIANT
COPY build/s6-overlay.sha256 build/fetch-s6.sh /build/
WORKDIR /build
RUN sh /build/fetch-s6.sh

FROM ${LEGO_IMAGE} AS lego

FROM --platform=$BUILDPLATFORM alpine:3.24.4@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS runtime-packages
ARG TARGETARCH
ARG TARGETVARIANT
COPY build/ /build/
RUN sh /build/fetch-runtime-apks.sh

FROM alpine:3.24.4@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS runtime
ARG VERSION=v1.0.0
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
LABEL org.opencontainers.image.title="lego-docker" \
    org.opencontainers.image.source="https://github.com/tuxsu/lego-docker" \
    org.opencontainers.image.version="$VERSION" \
    org.opencontainers.image.revision="$COMMIT" \
    org.opencontainers.image.created="$BUILD_DATE"
COPY --from=runtime-packages /out/ /tmp/runtime-apks/
COPY build/runtime-rootfs.sh /tmp/runtime-rootfs.sh
RUN /bin/sh /tmp/runtime-rootfs.sh && rm -f /tmp/runtime-rootfs.sh
COPY --from=s6-build /out/ /
COPY --from=go-build /out/lego-manager /usr/bin/lego-manager
COPY --from=lego /lego /usr/bin/lego
COPY --from=lego /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=lego /usr/share/zoneinfo/ /usr/share/zoneinfo/
COPY rootfs/ /
RUN chmod 0755 /usr/local/bin/entrypoint /usr/local/bin/manager-log-reload \
    /etc/s6-overlay/s6-rc.d/lego-manager/run /etc/s6-overlay/s6-rc.d/lego-manager/finish \
    && mkdir -p /config /data /run /tmp \
    && chmod 1777 /tmp \
    && rm -rf /var/run \
    && ln -s /run /var/run
ENV S6_READ_ONLY_ROOT=1 S6_BEHAVIOUR_IF_STAGE2_FAILS=2 S6_KILL_GRACETIME=3000
STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/local/bin/entrypoint"]
CMD []
