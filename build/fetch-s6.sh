#!/bin/sh
set -eu
case "$TARGETARCH/$TARGETVARIANT" in
    amd64/) archive=x86_64 ;;
    arm64/|arm64/v8) archive=aarch64 ;;
    arm/v7) archive=arm ;;
    *) printf 'Unsupported platform: %s/%s\n' "$TARGETARCH" "$TARGETVARIANT" >&2; exit 1 ;;
esac
mkdir -p /out
for name in noarch "$archive"; do
    file="s6-overlay-$name.tar.xz"
    wget -O "$file" "https://github.com/just-containers/s6-overlay/releases/download/v3.2.3.2/$file"
    expected=$(awk -v file="$file" '$2 == file {print $1}' /build/s6-overlay.sha256)
    test "${#expected}" = 64
    printf '%s  %s\n' "$expected" "$file" | sha256sum -c -
    tar -C /out -Jxpf "$file"
done
