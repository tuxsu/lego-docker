# Scheduled certificate management

```sh
lego-manager daemon --config /config/config.yaml
lego-manager daemon --config /config/config.yaml --name example --no-deploy
```

`daemon` stays running until its context is canceled. Bare invocation still runs
one `once` round. `--name` selects one configured certificate; an unknown name
fails before starting work. `--no-deploy` and `docker.enabled: false` bypass all
Docker initialization and access.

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
content before skipping unchanged successful records. A temporary certificate or target failure is
logged and the daemon continues at the next configured check.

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

## Events and periodic deployment reconciliation

With Docker enabled and selected deployment targets, one deployment worker
independently reconciles at `docker.reconcile_interval` (default 5 minutes).
This timer uses real elapsed time, independently of certificate Cron and its
injected `Clock`. Every round calls the existing `Manager.Deploy(ctx, name, false)`
and never calls Issue, Once, Renew or Lego. A deployment failure does not stop
later rounds or prevent independent healthy targets from converging.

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

The acquisition order is concurrency slot, one certificate lock, then one
container lock. Snapshot and status also acquire a slot before their certificate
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
validation failures exit 78; other startup failures exit nonzero. A recovered
task panic releases its locks and does not poison later checks.

Logging formats, redaction limits, stream budgets and level-only SIGHUP control
are documented in [logging.md](logging.md). HUP must reach the Go process;
s6/PID 1 does not automatically forward it. Reload retains CLI/environment
priority and requires a parent-directory mount for atomic file replacement.

## Read-only status and saved results

`status --output text|json` reports the effective Cron, timezone and next future
check. These describe the configured plan, not a process heartbeat or proof a
daemon is running. JSON also includes `schedule.last`, when present, from
`<data>/state/<name>/scheduler.json`: schema version 1, Cron, timezone, next check,
last check and separate `certificate`/`deployment` success or failure results.
This file contains no raw errors, private material or credentials.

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
refused before startup tasks run. Saved missed ticks do not trigger catchup.
Persistent certificate retry/backoff remains ticket 08. Event and periodic
deployment rounds update deployment records; they do not rewrite the saved
certificate task result as if another ACME check had happened.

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
