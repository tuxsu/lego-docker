#!/bin/sh
set -eu
test "$(uname -s)" = Linux
prefix=${1:-lego-manager:ticket11}
commit=$(git rev-parse HEAD)
date=$(git show -s --format=%cI HEAD)
for target in amd64 arm64 arm/v7; do
    suffix=$(printf '%s' "$target" | tr / -)
    image="$prefix-$suffix"
    docker buildx build --platform "linux/$target" --load -t "$image" \
        --build-arg VERSION=ticket11 --build-arg COMMIT="$commit" --build-arg BUILD_DATE="$date" .
    ACCEPTANCE_PLATFORM="linux/$target" sh tests/image/linux-acceptance.sh "$image"
done
