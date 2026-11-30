ARG MANAGER_IMAGE=lego-manager:local
FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine3.24@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS fixture-build
ARG TARGETARCH
ARG TARGETVARIANT
COPY tests/image/fixture/main.go /src/main.go
RUN case "$TARGETARCH/$TARGETVARIANT" in amd64/|arm64/|arm64/v8) ;; arm/v7) export GOARM=7 ;; *) exit 1 ;; esac \
    && CGO_ENABLED=0 GOOS=linux GOARCH="$TARGETARCH" GOTOOLCHAIN=local go build -trimpath -buildvcs=false -o /fixture /src/main.go

FROM ${MANAGER_IMAGE} AS manager-acceptance
COPY --from=fixture-build /fixture /usr/local/bin/fixture-lego

FROM manager-acceptance AS lifecycle-acceptance
COPY --from=fixture-build /fixture /usr/bin/lego-manager
