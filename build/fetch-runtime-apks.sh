#!/bin/sh
set -eu
case "$TARGETARCH/$TARGETVARIANT" in
    amd64/) architecture=x86_64 ;;
    arm64/|arm64/v8) architecture=aarch64 ;;
    arm/v7) architecture=armv7 ;;
    *) printf 'Unsupported platform: %s/%s\n' "$TARGETARCH" "$TARGETVARIANT" >&2; exit 1 ;;
esac
mkdir -p /out/official /provider/bin
count=0
while read -r candidate checksum bytes filename; do
    if [ "$candidate" != "$architecture" ]; then continue; fi
    file="/out/official/$filename"
    wget -O "$file" "https://dl-cdn.alpinelinux.org/alpine/v3.24/main/$architecture/$filename"
    test "$(wc -c < "$file")" -eq "$bytes"
    printf '%s  %s\n' "$checksum" "$file" | sha256sum -c -
    count=$((count + 1))
done < /build/runtime-apks.lock
test "$count" -eq 13
ln -s /bin/bash /provider/bin/sh
apk mkpkg --files /provider --output /out/lego-manager-binsh-1-r0.apk \
    --info name:lego-manager-binsh --info version:1-r0 --info arch:noarch \
    --info depends:bash=5.3.9-r1 --info 'provides:/bin/sh cmd:sh=1-r0' \
    --info replaces:busybox-binsh
