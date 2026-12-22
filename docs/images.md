# Container lifecycle and build contract

The binary and image default to one `once` operation and return its status. Compose explicitly passes `daemon`. Do not run a background Manager alongside a foreground operation: commands such as `status`, `version`, `help`, `issue`, and `renew` select the empty once bundle. The daemon longrun only starts when the command is `daemon`. Global string flags consume their value before command selection: `--config /config/config.yaml daemon` selects supervision, while `--config daemon issue` treats `daemon` as a filename.

The entrypoint supplies immutable `user` and `user2` runtime bundles via `S6_RUNTIME_BUNDLEDIR` for s6-overlay 3.2.3.2. There is no legacy `/etc/s6-overlay/s6-rc.d/user` directory. Once runs Manager as foreground s6 CMD. Daemon starts the `lego-manager` longrun and passes no CMD to `/init`. Each daemon argument is single-quoted into a root-owned mode-0600 file inside mode-0700 `/run/lego-manager`; a trailing sentinel preserves trailing newlines during quoting. The service sources only this generated file. Raw user arguments are never evaluated as shell source.

The finish script writes clean status 0 or permanent configuration status 78 to s6's container exit-code file, requests shutdown, and returns 125 to prevent supervised restart. Other process failures restart under s6. The canonical Compose service is `lego-manager`. Compose uses `restart: "no"` so a configuration error cannot trigger an independent engine restart loop. This deliberately changes the original `unless-stopped` example: Docker cannot distinguish permanent exit 78 under that policy. The service therefore does not automatically resume after an Engine or host restart; an operator must start it again. Decide any host-level restart policy with this exit-78 contract in mind.

`STOPSIGNAL` is SIGTERM. Once sets `S6_CMD_RECEIVE_SIGNALS=1`: s6 forwards TERM and INT to foreground Manager and returns Manager's result. Daemon uses s6 shutdown: TERM or INT to PID 1 brings the service down with SIGTERM. The intended shared budget is Manager cleanup 30 seconds, longrun `timeout-kill` 35000 milliseconds, `timeout-finish` 5000 milliseconds, final s6 process sweep 3000 milliseconds, and Compose stop grace 45 seconds. The Manager deadline is supplied by ticket 10's CLI lifecycle work; Linux timing acceptance remains required. `S6_SERVICES_GRACETIME` only applies to legacy services, so it is not used as this longrun's deadline.

s6 CMD signal forwarding does **not** include SIGHUP. For the supervised daemon, atomically replace the configuration file in its mounted parent directory, then run:

```sh
docker compose exec lego-manager /usr/local/bin/manager-log-reload
```

This executes `s6-svc -h /run/service/lego-manager`, which sends HUP to the actual supervised Manager. Ticket 10 supplies the Go log-level reload behavior. Sending HUP to PID 1 is not a substitute. The Linux acceptance checks fixture HUP delivery and actual Manager log-level reload after atomic configuration replacement, with the supervised PID unchanged in both cases.

## Mounts and local configuration

Copy `.env.example` to `.env`, put the required provider token there, and copy `config.container.example.yaml` to `config/config.yaml`. The template uses the ACME staging directory, disables Docker integration, and disables startup checks of existing certificates with `scheduler.run_on_start: false`. A missing certificate still initializes when daemon starts, including the template's example certificate on a fresh data directory. Change the placeholder domain/email and explicitly configure production only when ready. No configuration or credentials are baked into the image. `.dockerignore` whitelists build sources and excludes real config, data, `.env`, private keys, and scratch work.

Compose mounts the parent `./config` directory read-only at `/config` and persists `./data` at `/data`. A single-file bind mount can retain an old inode after an atomic rename; mount the directory instead. `/data` holds Lego account/native material, certificate snapshots, scheduler state, and lock files and must survive container replacement. It contains private keys; restrict its host access and back it up securely.

The root filesystem is read-only. `/run` needs a writable **executable** root-owned tmpfs with mode 0755 because s6 runs generated scripts there. `/tmp` needs writable sticky mode 1777. `/var/run` is linked to `/run` at build time. No privileged mode, CAP_SYS_ADMIN, separate init process, or writable image root is required. Manager does not need the Docker CLI; enable the SDK integration and configure its socket separately only when deployment requires it.

## Reproducible inputs

`Dockerfile` fixes the official Go 1.27.4 / Alpine 3.24 build image, official Lego image, and Alpine 3.24.4 runtime image by multi-platform index digest. `build/s6-overlay.sha256` fixes all four s6 archives. The correct 32-bit archive is `arm` (ARMv7), not `armhf` (ARMv6). The official Lego image supplies `/lego` as `/usr/bin/lego`, the CA bundle, and zoneinfo; there are no floating CA/tz APK installs. Exact source verification and CA metadata are recorded in `.scratch/lego-manager/research/build.md`.

The Dockerfile's `LEGO_IMAGE` is the single source for the Lego tag and index digest. Both builds derive Manager version metadata from that tag. Image acceptance compares the bundled binary's version and help with the expected CLI, then exercises first-use failure twice offline.

The **Check Lego releases** workflow runs daily at 03:23 UTC or on demand on the default branch. A newer stable GitHub release with a Docker Hub multi-platform index gets a version-specific branch, an explicit CI run and a pull request for human review. Enable **Allow GitHub Actions to create and approve pull requests** in the repository's Actions settings. The workflow uses the repository token to push the branch, dispatch CI and open the PR. It skips versions with an existing or closed update PR. Review release notes, storage and hook compatibility, and the CI results before merging.

Builds use CGO disabled, `-trimpath`, `-buildvcs=false`, and `GOARM=7` for `linux/arm/v7`. Version, commit, build date, and Lego version use the existing `internal/version` fields. `make image` builds locally; `make image-multi` exports an OCI archive for amd64, arm64, and ARMv7 without pushing. The default Manager version is `v1.0.1`, kept in sync across `internal/version/version.go`, both Dockerfile stages, and Makefile. Release builds override it with the selected version tag. Make and CI inject the checkout commit and its timestamp. Direct `go build ./cmd/manager` builds fall back to Go's embedded `vcs.revision` and `vcs.time` for fields that remain `unknown`, preserving explicit ldflags values. The date represents the commit timestamp, not program startup time. Without embedded VCS metadata or explicit values, the fields remain `unknown`.

The fixed Alpine base contains BusyBox's cron applets. Removing symlinks alone is insufficient because `/bin/busybox crond` remains runnable. `build/runtime-apks.lock` fixes the SHA256, byte count, filename, and architecture of 13 official APKs per platform: Bash 5.3.9-r1, coreutils 9.11-r0, sed 4.9-r2, and their required libraries/subpackages. The native build stage downloads these exact files and verifies bytes and SHA256; no floating `apk add` is used.

The base's apk-tools 3.0.9-r0 creates `lego-manager-binsh` version 1-r0, a local noarch APK containing only `/bin/sh -> /bin/bash`, with an exact Bash dependency, `/bin/sh` and `cmd:sh` provides, and `busybox-binsh` replacement metadata. The runtime first installs the fixed official APKs offline with the base's existing signature keys, then installs **only** the locally generated provider using `--allow-untrusted`, then removes `busybox` and `busybox-binsh` through APK. Package ownership/dependencies remain managed by APK; there is no hand-edited package database, broken-world override, custom C fork, or rebuilt official Bash. Exact dependency/base evidence and upstream package-format sources are in `.scratch/lego-manager/research/runtime.md`. The local provider is generated from repository code rather than downloaded as a third-party unsigned artifact.

The final stage checks the shell link, bare utilities needed by s6 and the entrypoint, and the absence of BusyBox/cron commands. The absence of runnable cron is a property of the merged runtime filesystem; this does not erase bytes from the inherited official base layer history. **Installation and final-filesystem checks have been authored but not executed on Linux.** APK file-conflict handling and s6 operation with this shell remain part of the Linux acceptance gate.

## Acceptance entrypoints

Maintainer CI and manually gated release instructions are in [ci.md](ci.md).
`make image-acceptance-multi` invokes the same multi-platform script below.

Run from the repository root on a Linux Docker host with a Buildx builder and native or preconfigured execution support for each target. The scripts do not install emulation or use privileged containers.

```sh
sh tests/image/linux-multiarch.sh lego-manager:ticket11
# Or, for one already-built architecture:
ACCEPTANCE_PLATFORM=linux/amd64 sh tests/image/linux-acceptance.sh lego-manager:local
```

The scripts build separate test images that replace Manager with a purpose-built lifecycle fixture, and an offline Manager image that replaces only Lego with a local certificate generator. The production image contains neither fixture. No ACME request is made. Checks cover exact once exit codes; daemon 0/78 termination; abnormal restart; configuration flag ordering; empty/spaced/apostrophe/newline/trailing-newline/metacharacter arguments; argv permissions; TERM/INT shutdown; child cleanup and PID-1 orphan reaping; the 35-second service kill deadline; HUP and actual Manager log-level reload with a stable PID; actual Manager help/version/config-78; actual Manager cancellation while Lego and its child are running; certificate/account/state reuse across recreation; read-only mounts; and excluded runtime tools.

Host Go tests check the public configuration/CLI contracts, bundle contents, immutable build inputs, Compose mounts/budgets, and offline fixture certificate validity. They do not prove Linux process semantics. **No Docker build/run, daemon, WSL, Linux executable, real s6 lifecycle, or ACME call has been executed on the Windows implementation host.** Linux results remain unexecuted until the entrypoints run on the target hosts.
