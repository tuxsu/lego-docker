#!/bin/sh
set -eu
apk add --no-network /tmp/runtime-apks/official/*.apk
apk add --no-network --allow-untrusted /tmp/runtime-apks/lego-manager-binsh-1-r0.apk
apk del --no-network busybox busybox-binsh
hash -r
test ! -e /bin/busybox
test "$(readlink /bin/sh)" = /bin/bash
for tool in cat mkdir rm tty chmod sed; do
    test -x "$(command -v "$tool")"
done
for tool in busybox crond crontab; do
    if command -v "$tool"; then exit 1; fi
done
test "$(printf working | sed 's/working/ready/')" = ready
rm -rf /tmp/runtime-apks /var/cache/apk/*
