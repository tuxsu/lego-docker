# Scheduled certificate management

```sh
lego-manager daemon --config /config/config.yaml
lego-manager daemon --config /config/config.yaml --name example --no-deploy
```

`daemon` stays running until its context is canceled. Bare invocation still runs
one `once` round. `--name` selects one configured certificate; an unknown name
fails before starting work. `--no-deploy` and `docker.enabled: false` bypass all
Docker initialization and access.

## Active CA policy

Each Manager keeps a deep copy of its effective startup configuration, including
resolved EAB values. Editing the configuration or credential files takes effect
on the next command or daemon restart; CA policy is not hot reloaded.

Processes using the same data directory must agree on the effective mapping of
every configured certificate name to its selected CA name, full Directory URL
and account email. This comparison includes unselected certificates when using
`--name`. Adding or removing a certificate, or reordering profiles when that
changes an implicit CA selection, requires stopping active tasks and restarting
the daemon with the intended configuration. Unused CA profiles, EAB values or
file paths, DNS credentials, domains, key types, renewal thresholds and deployment
settings do not participate in this identity comparison.

Conflicting `issue`, `once`, `renew`, `deploy` (including force), and daemon
startup fail with exit code 78 before scheduler, account, certificate or target
mutations. Diagnostics explain that active tasks must stop and the daemon must
restart. `status` and `validate` remain available for read-only diagnosis.
Matching commands and daemons retain the existing per-certificate and account
coordination.

Ownership uses shared OS locks, not a PID, timeout or record-file existence.
`<data>/state/ca-policy.json` contains only the versioned effective identity map.
`<data>/locks/ca-policy-admission.lock` serializes admission and protects the
transition from an exclusive idle probe to shared ownership of
`<data>/locks/ca-policy.lock`. The admission lock is released before business
work. A daemon holds shared ownership through all worker and reconcile cleanup;
a manual Manager operation holds it through its whole selected batch. Descendant
tasks inherit the daemon's ownership without acquiring it again.

Normal completion, cancellation and process death release ownership. Persistent
records and lock files remain; once the last OS owner exits, a new process can
replace a known valid record without manual deletion. Unknown versions, malformed
records and unsafe lock paths are refused and preserved for recovery; their
presence never proves an owner is alive. Do not delete lock files while any
process using the directory is running.

## Startup and checks

Each selected certificate gets one startup task. Missing materials are issued.
Usable materials are recovered and reused. With `scheduler.run_on_start: true`
(the default), existing certificates receive one ordinary renewal check; with
`false`, existing certificates are recovered without that check. Issuing with
`issue --no-deploy` before starting the daemon therefore reuses native account,
resource and certificate data.

The startup task and each later check independently run the certificate phase
and then deploy available material. A deployment failure retains the certificate
result and never requests forced renewal. Normal deployment verifies remote
content before skipping unchanged successful records. A temporary certificate or
target failure is logged and retried independently according to the policy below.

The effective schedule is the certificate's `cron`, falling back to
`scheduler.cron` (default `0 0 * * *`). `timezone` selects the IANA location for
every schedule. Only exactly five fields are accepted; seconds, descriptors such
as `@daily` and inline `CRON_TZ` prefixes are rejected.

For example, these fields in an otherwise complete configuration check daily at
midnight in Shanghai, with a certificate override for Monday at 09:30:

```yaml
timezone: Asia/Shanghai
scheduler:
  cron: "0 0 * * *"
  run_on_start: false
  concurrency: 2
  timeout: 10m
certificates:
  - name: example
    cron: "30 9 * * 1"
```

The scheduler uses the pinned robfig/cron/v3 five-field parser and its `Next`
calculation. One worker per selected certificate waits until the next occurrence.
After a task finishes, it computes a new occurrence strictly after the current
time. Missed ticks are not queued or replayed after downtime or a long task.
Scheduled checks pass neither `--renew-force` nor an implicit `--renew-days`.
Lego retains its ordinary renewal/ARI decisions.

## Persistent retries

The certificate and deployment phases each save one retry record, under the
certificate lock, in `<data>/state/<name>/scheduler.json`. The records contain
attempt count, result, classification, last attempt, finish time and optional
next retry. Counts include the initial attempt. Success clears the pending due
time; a subsequent ordinary check starts a fresh count. No attempt history or
unbounded task queue is kept.

```yaml
scheduler:
  retry:
    enabled: true
    initial_interval: 30s
    max_interval: 1h
    multiplier: 2
    jitter: true
    max_attempts: 0
```

These are the defaults. After attempt `n` fails, the base interval is
`min(max_interval, initial_interval * multiplier^(n-1))`. With jitter, the actual
delay is between half that interval and the full interval, never exceeding the
cap. The chosen due time is saved and survives restart. Saturating calculations
keep continuous backoff bounded. `max_attempts: 0` permits continuous retries;
a positive limit ends that retry cycle, including across restarts. A later
ordinary Cron check or explicit manual operation can start another cycle.
`enabled: false` stops automatic retry waits; ordinary scheduled checks remain.

Each certificate worker waits for the earlier of its next Cron occurrence and
its applicable saved retry. It selects due phases on a retry wake. A successful
certificate phase also offers normal deployment immediately, so recovered new
material need not wait until the next Cron check. The deployment's matching
backoff/permanent/attempt-limit gate still applies; new material has its own
deployment identity. A deployment-only retry calls `Deploy` directly and never
calls `Once`, `Issue` or `Renew`. Cron and retry at the same instant share one
execution. A manual
operation uses the same certificate lock and saved result, so a manual success
settles the pending retry. Waiting holds no business lock or slot. The worker
count is bounded by configured certificates, each has only two saved phase
records, and the existing shared concurrency limit bounds active operations.

On restart, each phase respects its own matching pending record and saved due
time. A pending certificate retry can defer the certificate startup check even
with `run_on_start: true`. A pending deployment retry does not suppress an
otherwise eligible certificate startup check; that check does not bypass the
deployment's saved deadline. With `run_on_start: false`, a deployment-only retry
does not add a renewal check.
Certificate retry identity hashes the relevant policy, resolved environment and
Lego executable. Deployment identity hashes targets, command argv, Docker host,
certificate policy and usable material fingerprint. Obsolete records remain
visible as history but do not schedule work for a changed identity. Credentials
and raw errors are not saved.

An attempt is saved as `unknown`/`interrupted` before external work, then saved
with its actual outcome. After an interrupted certificate attempt, usable native
materials are recovered locally before considering issuance. Without those
materials, the result remains a permanent failure requiring operator repair;
restart does not infer success or blindly repeat an unknown ACME request.
Likewise, certificate export failure retries recover already saved native
materials before requesting another certificate.

Known invalid native material, unsupported certificate/deployment schemas,
corrupt deployment state, unavailable Lego executables and invalid Docker client
configuration are permanent task failures. They have no automatic retry due
time. Relevant configuration/material changes or an explicit manual operation
after repair can resume work. Other opaque Lego process and Docker request
failures use the configured backoff; CLI text is never parsed to guess permanent
ACME failures.

The Lego CLI boundary does not expose a reliable structured `Retry-After`.
The pinned Moby client v0.6.3 error conversion retains status classification and
message but does not expose the response's `Retry-After` header through these
operation errors. These two current boundaries therefore use configured
backoff; the Manager cannot promise ACME or Docker protocol retry deadlines it
cannot reliably obtain.

## Events and periodic deployment reconciliation

With Docker enabled and selected deployment targets, one deployment worker
independently reconciles at `docker.reconcile_interval` (default 5 minutes).
This timer uses real elapsed time, independently of certificate Cron and its
injected `Clock`. Every round calls the existing `Manager.Deploy(ctx, name, false)`
and never calls Issue, Once, Renew or Lego. A deployment failure does not stop
later rounds or prevent independent healthy targets from converging.
Automatic scans share the saved deployment retry gate: event/reconnect hints
and periodic rounds do not bypass a pending backoff, a permanent failure or an
exhausted cycle. They do not replenish the attempt limit. With retry disabled,
the independently configured periodic/event scanning still runs.

With `docker.watch_events: true`, one additional listener consumes container
`start`, `restart`, `die` and `destroy` hints. Hints request a scan of every
selected certificate; discovery still requires running containers and every
configured label. An initial connection and each reconnection also request a
scan to cover missed events. With event watching disabled, periodic scanning
continues. With Docker disabled, `--no-deploy`, or no selected targets, neither
worker nor listener starts.

The listener retains at most 256 container/action/timestamp identities for
duplicate suppression. Missing identity/timestamp still produces a hint.
A capacity-one pending channel and a cancelable 50 ms coalescing window bound
queued work during event storms; only one deployment scan runs at a time.
The Docker adapter's SDK HTTP stream goroutine is joined when a connection
closes. Reconnection uses `docker.reconnect_interval` as its initial delay
(default 5 seconds), doubles up to the greater of 30 seconds and that initial
delay, and applies jitter between half and all of the current delay.
Relevant events reset the backoff. Connection setup, delay and scans are
cancelable; individual remote calls retain their API/Exec timeouts.

Scans use the existing slot → certificate → one-container lock order. Container
ID/StartedAt changes require redeployment. Otherwise, matching successful records
are skipped only after bounded remote file reads confirm identical content;
missing or changed files are recopied with configured metadata, then reloaded.
See `docs/deployment.md` for archive limits and failure/state behavior.

## Ownership and shutdown

One Manager shares a bounded concurrency pool across scheduled work and its
public operations. The task timeout covers the certificate and deployment phases
together, including waiting for a slot or lock. Individual manual operations
retain their configured timeout. The default concurrency is 2 and the default
timeout is 10 minutes.

The acquisition order for mutations is CA policy ownership, concurrency slot,
one certificate lock, then an account lock for Lego work or one container lock
for deployment. The account lock is released before acquiring a container lock.
Snapshot also owns CA policy because recovery can write; status stays read-only.
Snapshot and status acquire a slot before their certificate
lock. Daemon workers call the public Manager operations without holding an outer
certificate lock or slot. Hook callbacks stay outside this lock chain. Separate
Manager processes have separate slot pools and share certificate/container locks.

Certificate locks are `<data>/locks/<name>.lock`; container locks use the existing
shared deployment lock paths. Lock files remain after release. OS process exit
releases the lock ownership. The sharing guarantee requires reliable local
flock, rename and directory-fsync semantics on one Linux host. NFS/SMB and
coordination across hosts are outside that guarantee.

SIGTERM or SIGINT cancels intake and waits, cancels running Lego process trees,
waits for certificate and deployment workers, cancels the event stream, timers
and queued hints, and closes Docker clients, then flushes logs
before main exits successfully. The CLI allows 30 seconds after cancellation;
if work/output remains blocked, it returns 1 with a static timeout diagnostic
and does not claim unfinished work was flushed. Docker Exec cancellation still cannot prove a
remote command has stopped; see `docs/deployment.md`. Configuration loading or
validation failures and known permanent scheduler initialization/state failures
exit 78. `manager.ErrPermanent` remains discoverable with `errors.Is` through the
CLI's safe error wrapper; the printed operation error stays generic. This also
lets the image's supervisor distinguish permanent failures from ordinary exit 1.
Other startup failures exit nonzero. A recovered task panic releases its locks
and does not poison later checks.

Logging formats, redaction limits, stream budgets and level-only SIGHUP control
are documented in [logging.md](logging.md). HUP must reach the Go process;
s6/PID 1 does not automatically forward it. Reload retains CLI/environment
priority and requires a parent-directory mount for atomic file replacement.

## Read-only status and saved results

`status --output text|json` reports the effective Cron, timezone and next future
check. These describe the configured plan, not a process heartbeat or proof a
daemon is running. JSON also includes `schedule.last`, when present, from
`<data>/state/<name>/scheduler.json`: schema version 1, Cron, timezone, next check,
last check, separate `certificate`/`deployment` results, and additive
`certificate_retry`/`deployment_retry` records. Results can also be `unknown` for
an unattempted or interrupted phase. `schedule.next_retry` is the earliest
currently applicable pending retry; `schedule.last` retains the actual saved
records, even when disabled or obsolete. Text output shows phase attempts,
classification and saved due times. This file contains no raw errors, private
material or credentials.

Status reads known deployment records without initializing Docker. Disabled
Docker or absent targets yield `not_configured`; no saved records yield
`unknown`. Otherwise the summary reflects saved results, with uncertainty and
failures taking precedence over pending or successful records. A saved success
describes a past deployment, not current remote file verification. JSON retains
the individual records. Corrupt or unsupported state produces an error and is
preserved. Status does not publish materials or rewrite scheduler/deployment
state.

Scheduler state is atomically written at mode 0600 under the certificate lock.
A future schema is checked before current-version fields are decoded and is
refused before startup tasks run. Invalid retry records are also refused.
Missing state starts with unknown outcomes; older schema 1 records without
retry fields remain readable. Saved missed Cron ticks do not trigger catchup.
Event and periodic deployment rounds update deployment records; they do not
rewrite the saved certificate task result as if another ACME check had happened.

## Troubleshooting retries

Use `status --output json` to compare each phase's attempt count, classification,
saved due time and the active `schedule.next_retry`. A successful certificate
with failed deployment calls for repairing Docker/targets and retrying `deploy`,
not requesting another certificate. An exhausted cycle needs an ordinary check
or manual operation; restarting the daemon does not replenish its attempt limit.

For a permanent failure, repair the named configuration or local state and use
the appropriate one-shot operation once. Keep incompatible/corrupt files for
diagnosis and restore a compatible known-good state; the Manager will not
overwrite a future schema. For an interrupted ACME outcome without native
materials, investigate the original issuance and restore valid materials before
resuming. Do not delete state merely to bypass the safety check.

## Integration interfaces and Linux acceptance

`(*Manager).Daemon(ctx context.Context, name string, clock Clock) error` is the
public continuous operation. A nil clock uses the system clock. `Clock` exposes
`Now() time.Time` and `WaitUntil(context.Context, time.Time) error` for controlled
time and cancellable waits. `(*Manager).Plan(name string, after time.Time)
([]Schedule, error)` computes a plan without writing state.

The internal task entry is `(*Manager).daemonTask(ctx context.Context, name
string, checkRenewal bool) (result taskResult)`. Its result keeps `checked
time.Time`, `certificate error` and `deployment error` separate. The certificate
phase calls `Issue` or `Once`; `Deploy` remains a separate phase. Later retry and
event work must reuse these operations rather than wrap them in another lock.

Run these fixture tests on a reliable local Linux filesystem:

```sh
go test -count=1 -timeout 60s ./internal/storage
go test -count=1 -timeout 180s ./internal/manager -run 'TestProductionManagerLifecycle|TestDaemon|TestDeployContainerLockSerializesDifferentCertificatesAcrossProcesses'
go test -race -count=1 -timeout 600s ./...
```

The production lifecycle test builds the real main, checks configuration exit 78,
and on Linux sends SIGTERM and SIGINT while a Lego fixture descendant is running.
It verifies successful exit, descendant cleanup and subsequent lock reuse. The
storage tests include abnormal process exit and persistent lock-file reuse.
Windows skips Linux signal cases and the Linux atomic-reader guarantee.
Cross-compilation does not prove these runtime properties.

No Docker commands, Docker daemon, WSL or production ACME are needed for these
fixture suites. Real s6/PID 1 supervision, container stop grace periods, mounts
and filesystem durability remain separate Linux/container acceptance work.

# Container operation

The image defaults to `once`; Compose explicitly selects the supervised daemon.
See [container lifecycle and build contract](images.md) for pinned inputs, immutable
s6 runtime bundles, the 30s/35s/45s shutdown budgets, read-only mounts, direct
supervised-Manager HUP delivery, and the unexecuted Linux acceptance entrypoints.
