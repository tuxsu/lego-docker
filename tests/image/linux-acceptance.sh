#!/bin/sh
set -eu

test "$(uname -s)" = Linux
for script in rootfs/usr/local/bin/entrypoint rootfs/usr/local/bin/manager-log-reload \
    rootfs/etc/s6-overlay/s6-rc.d/lego-manager/run \
    rootfs/etc/s6-overlay/s6-rc.d/lego-manager/finish build/*.sh tests/image/*.sh; do
    sh -n "$script"
done
image=${1:-lego-manager:local}
platform=${ACCEPTANCE_PLATFORM:-linux/amd64}
fixture="$image-lifecycle"
manager_fixture="$image-offline"
work=$(mktemp -d)
prefix="lego11-$$"
containers=
cleanup() {
    for container in $containers; do docker rm -f "$container" >/dev/null 2>&1 || :; done
    docker run --rm --platform "$platform" --entrypoint /bin/sh \
        -v "$work:/work" "$image" -c 'rm -rf /work/*'
    rmdir "$work"
}
trap cleanup EXIT
trap 'exit 1' INT TERM
docker build --platform "$platform" --build-arg MANAGER_IMAGE="$image" \
    --target lifecycle-acceptance -f tests/image/Dockerfile -t "$fixture" .
docker build --platform "$platform" --build-arg MANAGER_IMAGE="$image" \
    --target manager-acceptance -f tests/image/Dockerfile -t "$manager_fixture" .

run_real() {
    label=$1
    selected_image=$2
    shift 2
    name="$prefix-$label"
    directory="$work/$label"
    mkdir -p "$directory"
    containers="$containers $name"
    docker run -d --platform "$platform" --name "$name" --read-only \
        --tmpfs /run:rw,exec,nosuid,nodev,mode=0755 \
        --tmpfs /tmp:rw,nosuid,nodev,mode=1777 \
        -v "$directory:/data" "$selected_image" "$@" >/dev/null
}
wait_file() {
    file=$1
    attempts=0
    until test -s "$file"; do
        attempts=$((attempts + 1))
        if test "$attempts" -ge 100; then
            docker logs "$name" >&2
            printf 'Timed out waiting for %s\n' "$file" >&2
            exit 1
        fi
        sleep 0.1
    done
}
expect_exit() {
    expected=$1
    printf 'Checking container exit: %s (%s), expected %s\n' "$name" "$platform" "$expected"
    actual=$(timeout 50 docker wait "$name")
    if test "$actual" != "$expected"; then
        docker logs "$name" >&2
        printf 'Exit %s; expected %s (%s, %s)\n' "$actual" "$expected" "$name" "$platform" >&2
        exit 1
    fi
}
run_fixture() {
    label=$1
    action=$2
    code=$3
    shift 3
    name="$prefix-$label"
    directory="$work/$label"
    mkdir -p "$directory"
    containers="$containers $name"
    docker run -d --platform "$platform" --name "$name" --read-only \
        --tmpfs /run:rw,exec,nosuid,nodev,mode=0755 \
        --tmpfs /tmp:rw,nosuid,nodev,mode=1777 \
        -v "$directory:/data" -e "FIXTURE_ACTION=$action" -e "FIXTURE_EXIT=$code" \
        "$fixture" "$@" >/dev/null
}

for code in 0 7 78; do
    run_fixture "once-$code" exit "$code"
    expect_exit "$code"
done
for code in 0 78; do
    run_fixture "daemon-$code" exit "$code" --config /config/config.yaml daemon
    expect_exit "$code"
    test "$(wc -l < "$directory/manager-pids")" -eq 1
done

for mode in once daemon; do
    label="argv-$mode"
    mkdir -p "$work/$label"
    if test "$mode" = daemon; then first=daemon; else first=once; fi
    printf '["%s","","a b","a\\u0027b","line1\\nline2\\n","$(touch /data/injected); `touch /data/injected2` * ?"]\n' \
        "$first" > "$work/$label/expected.json"
    multiline='line1
line2
'
    run_fixture "$label" verify-argv 0 "$first" "" "a b" "a'b" "$multiline" \
        '$(touch /data/injected); `touch /data/injected2` * ?'
    expect_exit 0
    test ! -e "$directory/injected"
    test ! -e "$directory/injected2"
done

run_fixture config-named-daemon wait 0 --config daemon issue
wait_file "$directory/ready"
test "$(docker exec "$name" /command/s6-svstat -o up /run/service/lego-manager)" = false
docker kill --signal TERM "$name" >/dev/null
expect_exit 0

run_fixture restart wait 0 --config /config/config.yaml daemon
wait_file "$directory/ready"
first_pid=$(head -n 1 "$directory/manager-pids")
test "$(docker exec "$name" stat -c %a /run/lego-manager/argv)" = 600
docker exec "$name" /command/s6-svc -k /run/service/lego-manager
attempts=0
while test "$(wc -l < "$directory/manager-pids")" -lt 2; do
    attempts=$((attempts + 1))
    test "$attempts" -lt 100
    sleep 0.1
done
test "$first_pid" != "$(tail -n 1 "$directory/manager-pids")"
docker kill --signal TERM "$name" >/dev/null
expect_exit 0

run_fixture stop-deadline stall-on-stop 0 daemon
wait_file "$directory/ready"
began=$(date +%s)
docker kill --signal TERM "$name" >/dev/null
timeout 45 docker wait "$name" >/dev/null
elapsed=$(($(date +%s) - began))
test "$elapsed" -ge 34
test "$elapsed" -lt 45

for mode in once daemon; do
    for delivered in TERM INT; do
        run_fixture "$mode-$delivered" wait 0 "$mode"
        wait_file "$directory/ready"
        wait_file "$directory/child-ready"
        sleep 1
        docker exec "$name" /usr/bin/lego-manager --fixture-inspect
        for pid in $(cat "$directory/orphan-pids"); do
            docker exec "$name" /bin/sh -c 'test ! -d "/proc/$1"' sh "$pid"
        done
        docker kill --signal "$delivered" "$name" >/dev/null
        expect_exit 0
        test -s "$directory/child-stopped"
        test -s "$directory/stopped"
    done
done

run_fixture hup wait 0 daemon
wait_file "$directory/ready"
before=$(tail -n 1 "$directory/manager-pids")
docker exec "$name" /usr/local/bin/manager-log-reload
wait_file "$directory/hup"
test "$(cat "$directory/hup")" = "$before"
test "$(wc -l < "$directory/manager-pids")" -eq 1
docker kill --signal TERM "$name" >/dev/null
expect_exit 0

for arguments in help version; do
    run_real "real-$arguments" "$image" "$arguments"
    expect_exit 0
done
lego_version=$(sed -n 's|^ARG LEGO_IMAGE=goacme/lego:v\([^@]*\)@.*|\1|p' Dockerfile)
test -n "$lego_version"
case "$(docker logs "$name" 2>&1)" in
    *"lego: $lego_version
go: go1.27.4"*) ;;
    *) printf 'Missing fixed Lego/Go version metadata\n' >&2; exit 1 ;;
esac
run_real real-daemon-help "$image" --config /missing/config.yaml daemon --help
expect_exit 0
for arguments in '' daemon; do
    label="real-missing-${arguments:-once}"
    name="$prefix-$label"
    containers="$containers $name"
    docker run -d --platform "$platform" --name "$name" --read-only \
        --tmpfs /run:rw,exec,nosuid,nodev,mode=0755 \
        --tmpfs /tmp:rw,nosuid,nodev,mode=1777 "$image" $arguments >/dev/null
    expect_exit 78
done

mkdir -p "$work/config" "$work/persistent"
cat > "$work/config/config.yaml" <<'EOF'
version: 1
timezone: UTC
logging:
  level: info
storage:
  path: /data
lego:
  binary: /usr/local/bin/fixture-lego
docker:
  enabled: false
scheduler:
  cron: "0 0 1 1 *"
  run_on_start: false
defaults:
  cas:
    - name: offline
      server: https://offline.invalid/directory
      email: image@example.invalid
  dns: cloudflare
  key_type: EC256
  renew_days: 30
certificates:
  - name: example
    domains: [example.invalid]
EOF
name="$prefix-real-daemon"
containers="$containers $name"
mkdir -p "$work/real-daemon"
docker run -d --platform "$platform" --name "$name" --read-only \
    --tmpfs /run:rw,exec,nosuid,nodev,mode=0755 --tmpfs /tmp:rw,mode=1777 \
    -v "$work/real-daemon:/data" -v "$work/config:/config:ro" \
    "$manager_fixture" --config /config/config.yaml daemon --no-deploy >/dev/null
attempts=0
until docker logs "$name" 2>&1 | grep -q 'daemon started'; do
    attempts=$((attempts + 1))
    test "$attempts" -lt 100
    sleep 0.1
done
before=$(docker exec "$name" /command/s6-svstat -o pid /run/service/lego-manager)
sed 's/level: info/level: debug/' "$work/config/config.yaml" > "$work/config/replacement.yaml"
mv "$work/config/replacement.yaml" "$work/config/config.yaml"
docker exec "$name" /usr/local/bin/manager-log-reload
attempts=0
until docker logs "$name" 2>&1 | grep -q 'log level updated'; do
    attempts=$((attempts + 1))
    test "$attempts" -lt 100
    sleep 0.1
done
test "$before" = "$(docker exec "$name" /command/s6-svstat -o pid /run/service/lego-manager)"
docker kill --signal TERM "$name" >/dev/null
expect_exit 0

for mode in once daemon; do
    for delivered in TERM INT; do
        label="real-$mode-$delivered"
        name="$prefix-$label"
        containers="$containers $name"
        mkdir -p "$work/$label" "$work/$label-config"
        sed 's/run_on_start: false/run_on_start: true/' "$work/config/config.yaml" \
            > "$work/$label-config/config.yaml"
        docker run -d --platform "$platform" --name "$name" --read-only \
            --tmpfs /run:rw,exec,nosuid,nodev,mode=0755 --tmpfs /tmp:rw,mode=1777 \
            -v "$work/$label:/data" -v "$work/$label-config:/config:ro" \
            -e FIXTURE_LEGO_WAIT=1 "$manager_fixture" --config /config/config.yaml "$mode" --no-deploy >/dev/null
        attempts=0
        until docker exec "$name" /bin/sh -c 'test -s /data/child-ready'; do
            attempts=$((attempts + 1))
            test "$attempts" -lt 100
            sleep 0.1
        done
        began=$(date +%s)
        docker kill --signal "$delivered" "$name" >/dev/null
        if test "$mode" = once; then expect_exit 1; else expect_exit 0; fi
        test "$(($(date +%s) - began))" -lt 35
    done
done

for pass in first recreate; do
    name="$prefix-persist-$pass"
    containers="$containers $name"
    docker run -d --platform "$platform" --name "$name" --read-only \
        --tmpfs /run:rw,exec,nosuid,nodev,mode=0755 --tmpfs /tmp:rw,mode=1777 \
        -v "$work/persistent:/data" -v "$work/config:/config:ro" \
        "$manager_fixture" --no-deploy >/dev/null
    expect_exit 0
    docker run --rm --platform "$platform" --entrypoint /bin/sh \
        -v "$work/persistent:/data:ro" "$image" -c \
        'for file in /data/certificates/example/* /data/lego/*/accounts/*/*/* /data/state/accounts/* /data/state/example/certificate.json; do sha256sum "$file"; done' \
        > "$work/$pass.sha256"
done
cmp "$work/first.sha256" "$work/recreate.sha256"
test "$(docker run --rm --platform "$platform" --entrypoint /bin/sh \
    -v "$work/persistent:/data:ro" "$image" -c 'wc -l < /data/lego-calls')" -eq 2

docker run --rm --platform "$platform" --entrypoint /bin/sh "$image" -c '
    test ! -e /bin/busybox
    for tool in crond crontab docker go gcc cc python python3 node npm; do
        if command -v "$tool"; then exit 1; fi
    done
    test -L /var/run
    for path in /usr/local/go /go /src /build /tmp/runtime-apks /tmp/runtime-rootfs.sh; do
        test ! -e "$path"
    done
    test -r /etc/ssl/certs/ca-certificates.crt
    test -r /usr/share/zoneinfo/Asia/Shanghai
    version=$(/usr/bin/lego --version)
    printf "%s\n" "$version"
    case "$version" in "lego version $1 "*) ;; *) exit 1 ;; esac
    run_help=$(/usr/bin/lego run --help)
    for flag in --path --account-id --server --email --dns --key-type --cert.name --domains --accept-tos \
        --force-cert-domains --deploy-hook --renew-days --renew-force --eab --eab.kid --eab.hmac; do
        case "$run_help" in *"$flag "*|*"$flag,"*) ;; *) exit 1 ;; esac
    done
    recover_help=$(/usr/bin/lego accounts recover --help)
    for flag in --path --account-id --server --email --private-key; do
        case "$recover_help" in *"$flag "*|*"$flag,"*) ;; *) exit 1 ;; esac
    done
' sh "$lego_version"

# Run the shipped CLI twice against an invalid local Directory, with networking off.
cat > "$work/retry.yaml" <<'EOF'
version: 1
docker: {enabled: false}
defaults:
  cas: [{name: offline, server: "http://127.0.0.1:1/directory", email: image@example.invalid}]
  dns: manual
certificates:
  - name: example
    domains: [example.invalid]
EOF
docker run --rm --network none --platform "$platform" --entrypoint /bin/sh \
    -v "$work/retry.yaml:/retry.yaml:ro" "$image" -ec '
    for attempt in 1 2; do
        if lego-manager issue --config /retry.yaml --no-deploy > /tmp/issue.log 2>&1; then exit 1; fi
        case "$(cat /tmp/issue.log)" in *"registration: set up client:"*) ;; *) exit 1 ;; esac
        test ! -e /data/state/accounts/*.json
    done
'
printf 'Linux image acceptance passed: %s (%s)\n' "$image" "$platform"
