# Deploy existing certificates

```sh
lego-manager --config /config/config.yaml once
lego-manager --config /config/config.yaml deploy
lego-manager --config /config/config.yaml deploy --force
lego-manager --config /config/config.yaml deploy --force --name example
lego-manager --config /config/config.yaml issue
lego-manager --config /config/config.yaml issue --no-deploy
```

`deploy` recovers and validates existing certificate material. It never runs Lego
or requests an ACME certificate. An empty name selects all managed certificates;
an unknown name fails before Docker initialization. Only selected certificates
with deployment targets need Docker. `docker.enabled: false` skips Docker
initialization and access entirely.

`once` (also the default command), `issue` and `renew` complete their certificate
round, then deploy available certificates, even when another selected certificate
failed. Either round's failure causes a nonzero exit. `--no-deploy` skips the
deployment round and all Docker initialization. Deployment failure does not
invalidate the local certificate or trigger ACME.

Each command performs one round without Manager retry scheduling. Ordinary
deployment skips copy and commands only when the previous record is `success`
and all of these still match: target, container ID, inspected `StartedAt`, actual
snapshot content fingerprint and effective deployment-rule fingerprint.
The same configured remote paths must also contain exactly the expected bytes.
Inspection or remote-read failures cannot reuse a successful record. A skip preserves the
successful record, its attempt count and timestamps. Changed material, rules,
container identity or start time, and failed, uncertain, pending or missing
records all require another attempt when a container is available.

`deploy --force` bypasses the success comparison for all selected certificates;
it never forces issuance or renewal. Discovery and inspection still run each
round. Daemon events and periodic reconciliation reuse this same operation;
see `docs/daemon.md` for independent persistent certificate/deployment retry
backoff and restart recovery.

For a candidate skip, each configured file is read through the SDK under the
same container lock used for copy/commands. Reads validate paths and archive
entries and are bounded to 16 MiB per file, at most five files per target and
one API timeout per read. A missing file, changed content or failed verification
requires another full target copy and reload; copy preflight still rejects
unsafe paths. Unchanged remote contents skip both copy and reload. The check
compares content, not remote metadata; every actual copy preserves configured
UID, GID and mode. Nothing hashes or logs remote private-key contents.

Each target matches every running container satisfying all configured labels,
including labels whose configured value is empty. The adapter negotiates the
Docker API version and inspects identity and `StartedAt` separately. Disappeared
or stopped containers are skipped. An inspection failure is recorded for that
container while healthy matches continue; list and individual inspect requests
have independent API deadlines. No matches produces a successful command with
`pending` deployment records, rather than an issuance failure.

Files map the kinds `cert`, `chain`, `fullchain`, `key`, and `pem` to the validated
snapshot's `cert.pem`, `chain.pem`, `fullchain.pem`, `privkey.pem`, and
`combined.pem`. Every file retains its own configured mode, UID and GID in the TAR
header; no copy option replaces those owners. Preflight checks the root, each
ancestor and each destination, rejecting symbolic links, non-directory ancestors,
non-regular destinations, unsafe paths, duplicate paths and file/ancestor
collisions. Missing ancestors are created through restricted directory entries
with mode 0755 and the first associated file's owner. Existing directory
permissions and ownership are not changed. Copy failures retain safe categories
such as read-only, permission denied or unavailable paths, without persisting raw
daemon response bodies.

All files must copy before commands start. Commands are trusted configuration
passed as argument arrays, without an implicit shell. The target's `exec_user`
applies to each command. A nonzero final exit status or transport failure stops
the remaining commands for that target/container; other containers and targets
continue. Non-TTY stdout and stderr are demultiplexed, continuously drained and
passed to the shared logging adapter, with at most 64 KiB per stream per command
forwarded for logging. Shared `command_output`, line limits and logging settings
still apply. Command streams use the shared redactor described in
`docs/logging.md`, including protection before truncation and cross-write PEM
handling.

An Exec timeout or cancellation ends local waiting and closes the local
connection. It cannot guarantee termination of the process inside the container.
The record is `uncertain`, and its error explicitly preserves that limitation.

## Locks and state

`manager.New(*config.Config, *zap.Logger) *Manager` remains the constructor.
`(*Manager).Deploy(ctx context.Context, name string, force bool) error` performs
one deployment round and joins independent errors without exposing raw daemon
errors in the top-level message. Underlying causes remain available through
`errors.Is`/`errors.As`. A nil logger disables logging. Configuration must already
be effective and validated.

Each deployment acquires a Manager concurrency slot, then
`<data>/locks/<certificate>.lock`, then one
`<data>/locks/container-<sha256(container ID)>.lock` at a time. Different Manager
processes and certificates using the same data namespace serialize verification, copy and
commands against the same container. The certificate lock covers snapshot
recovery, the entire remote round and the final atomic state write. Lock files
remain in place. Manager's standalone `Snapshot` method releases its lock before
returning owned buffers; deployment therefore recovers directly under its own
lock instead of calling `Snapshot` recursively or relying on a previously
released lock.

The deep deployment Module's `deploy.Apply(ctx, adapter, root, policy, snapshot,
logger) error` requires the caller to hold that certificate lock and to supply a
validated snapshot. It owns discovery, container locks, copy, commands, partial
failure isolation, remote content verification and state commit using the real Docker adapter.
`deploy.ApplyForced` has the same arguments and bypasses only the successful
record comparison.
`docker.Client.List` may return partial results together with an error; callers
must continue healthy entries and skip entries with `Container.InspectError`.

`<data>/state/<certificate>/deployments.json`, mode 0600, has `version: 1` and a
`records` array. Every target/container record contains target name, container ID,
`StartedAt`, the snapshot's aggregate SHA-256 content fingerprint, a SHA-256 rule
fingerprint, status, attempt count, attempt time, deployment time and a safe error
category. Rule fingerprints include labels, file paths/modes/owners, command
arguments and execution user; arguments themselves are not written to state.
The snapshot fingerprint covers all five actual outputs, including private-key
bytes. `success` is saved only after all files and commands complete. Missing
matches use a target-only pending record. Each subsequent round replaces obsolete
container records with the current discovery result and increments attempts for
the same target/container pair when attempted, preserving skipped successes.
An authoritative scan prunes obsolete containers. If discovery fails without
usable results, current records for the same target/rule are retained alongside
one failed discovery record per target, so an outage cannot erase still-related
successes or retry candidates. Repeated outages do not append history.
Corrupt JSON, trailing data and unsupported versions fail before
remote writes; they are not silently reset.

State writes reuse the certificate-locked atomic-write primitive. If state commit
fails after remote work, the command reports failure; a future round may repeat
the remote work.

## Guarantees and verification limits

The implementation follows ADR-0001: archive copy is nontransactional, and a
failed copy can leave mixed remote files. Preflight cannot remove the race with
a container changing paths between inspection and extraction. Only trusted
managed containers are supported. Neither a successful HTTP fixture nor
cross-compilation proves actual Linux filesystem ownership or container behavior.

The project tests exercise the real SDK through HTTP/TLS servers and Manager/CLI
process fixtures: multiple targets and containers, pending results, independent
inspection/copy/command failures, command exit and stop behavior, bounded shared
streams, cancellation, certificate-lock lifetime and container serialization
across separate processes. Windows checks do not run Docker, a Docker daemon,
WSL or production ACME. Linux acceptance must still verify UID/GID, permissions,
read-only mounts and reliable local flock/rename/fsync semantics in real
containers. Exec termination uncertainty and nontransactional copy remain part
of the interface on Linux as well.

The once/idempotency regressions additionally check bare and explicit `once`,
fresh issuance followed by an unchanged check, renewal with deployment,
`--no-deploy` and disabled Docker, policy changes, private-key encoding changes,
all deployment-rule inputs, restart/rebuild, prior failed/uncertain/pending
records, forced repeat, inspection failure, partial CLI failures and deployment
recovery without another Lego call. Assertions use process invocations, SDK HTTP
requests, copied bytes and the resulting secret-free records.

Event/drift tests additionally cover new/restarted/rebuilt containers, missed
events recovered by reconnect scanning, disabled event watching with periodic
repair, missing/corrupt remote files and reloads, unchanged content, duplicate
events, bounded storms, cancellation with queued work, repeated independent
failures and obsolete-record cleanup. Lego process invocation counts remain
unchanged during deployment-only reconciliation.
