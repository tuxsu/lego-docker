# Logging and level control

Manager injects one `*zap.Logger` into its modules. The root includes `service`
(`lego-manager`) and build `version`. Modules use `Named`; certificate operations
add `task_id`, `certificate` and `operation`. Task start/completion records include
`success` and elapsed `duration`; process/Exec completion records include
`exit_code`. Deployment records add `target` and `container`, and command output
adds `stream` (`stdout` or `stderr`). Command position is `command`, never argv.
Scheduler and retry records describe their next planned time and attempt.
Persisted retry attempts include `phase`, `attempts`, `result`, `classification`,
`next_retry` and `state_saved`; gated hints do not create attempt records.
One daemon attempt shares its task ID across certificate/deployment phases and
panic recovery; separate attempts receive new IDs.

Business logs go to stdout and Zap's own write diagnostics go to stderr. `status`
reserves stdout for its text/JSON result, so its diagnostics use stderr.
Manager creates no persistent log file, installs no sampling, and exposes no
logging HTTP listener. s6's own supervision messages do not pass through Zap.

```yaml
logging:
  level: info
  format: console
  color: auto
  time_format: RFC3339
  level_case: lower
  caller: false
  name: true
  stacktrace: error
  command_output: true
  max_line_bytes: 4096
```

`format` accepts `console`, `json`, or `text` (console without color).
`color` accepts `auto`, `always`, or `never`; auto checks the actual output
terminal on Linux and Windows. Other platforms conservatively disable auto
color. Files/pipes have no auto color, and JSON never uses a color encoder.
`time_format` accepts `RFC3339`, `RFC3339Nano`, or a Go time layout.
`level_case` accepts `lower` or `upper`. Caller and logger-name output are
independent switches. `stacktrace` is a Zap level or `none`.

## Level-only reload

`logging.New(options, stdout, stderr, secrets)` returns the logger and its shared
`zap.AtomicLevel`. Existing descendants observe changes immediately. During
`daemon`, SIGHUP rereads only the effective logging level, validates it, then
updates that atomic value. Invalid YAML, invalid levels or read failures retain
the previous level and produce a static safe diagnostic.

The startup precedence still applies: `--log-level` > `LOG_LEVEL` >
`logging.level` > `info`. A file edit cannot override an existing CLI/environment
selection. `CONFIG_FILE` and `--config` select the source as at startup.
Reload does not replace certificates, credentials, schedules, Docker settings,
encoders, output streams or any other configuration. Those changes need a
restart. Unrelated values are not expanded or applied during a level reload.

For a directly launched Go daemon on Linux, send HUP to that process:

```sh
kill -HUP "$manager_pid"
```

The image's PID 1 is s6. Sending HUP to PID 1 does not establish delivery to
Manager: the pinned s6 CMD forwarding behavior does not include HUP.
Use `/usr/local/bin/manager-log-reload` through `docker compose exec -T
lego-manager` as described in `docs/images.md`. The Linux image script checks
actual delivery; that script has not run in this Windows environment.
Mount the configuration's **parent directory** when replacing files atomically.
A single-file bind mount can keep the old inode after a rename.

`logging.WatchLevel` owns signal registration and its worker. Its returned stop
function is idempotent and waits for the worker before the CLI flushes logs.
Windows has no SIGHUP registration; tests can inject control requests through the
same public interface.

## Redaction and bounded external output

The logging core scrubs messages, logger names, caller paths, stacks, error
strings, field names and nested field values. This applies to `With`, `Check`,
direct core `Write` and `Sync` errors, including existing subloggers. Sensitive
field names, common credential assignments, Bearer tokens, URL credentials
and URL queries are masked. Loaded DNS environment values, credential-file paths
and bounded credential-file contents are supplied as known values. Never pass a
whole configuration with `zap.Any`, private material or raw command arguments.

Lego stdout/stderr are consumed concurrently; Docker Exec frames are demultiplexed
and fully drained. Each stream uses incremental known-value matching **before**
line truncation. Complete known values can span writes, lines, the configured
line boundary, or the stream budget. A PEM BEGIN block is withheld until its
matching END header, including fragmented headers and unclosed blocks. A
mismatched END does not expose the remaining body.
The same conservative parser protects Core messages/fields and stream adapters,
including mismatched END markers; it also suppresses public PEM blocks.
Malformed/overlong PEM headers (more than 128 header bytes) suppress the rest
of that stream.

Each stream has a 64 KiB sanitized payload budget, charging at least 256 bytes
per record to bound short-line overhead, plus `max_line_bytes` per line
(valid range 1..1 MiB, default 4096). Encoder metadata is additional to that
budget. Truncated records carry `truncated: true`. Input is still drained after
the logging budget is exhausted, and a final unterminated ordinary line is
flushed on close. Memory depends on configured known-value patterns and the
longest pending match, bounded PEM-header state, and the bounded line buffer;
it does not grow with the amount of process/Exec output.

`command_output: false` drains both streams without raw output records.
Stderr alone never means command failure: the process/Exec exit result controls
success. Docker daemon stream-error bodies are drained and replaced with a
static error, rather than returning a truncated raw body.

This is not recognition of every unknown secret. Unlabelled credentials that
were not loaded, transformed/encoded values, and incomplete known-value
fragments at actual EOF may remain visible. Unknown credentials split across
lines cannot always be identified by line-level heuristics. Disable raw command
output when upstream output cannot be trusted to respect these limits.

Configuration errors expose safe messages while preserving original causes
through `Unwrap`, so callers can use `errors.Is`/`errors.As` without printing a
credential-bearing path or parser error. CLI `Execute` prints only approved
safe diagnostics and never falls back to a raw error string.

## Shutdown and verification

SIGINT/SIGTERM cancels intake and tasks. The daemon waits for its workers and
background work; the CLI then stops the level-control worker and calls `Sync`.
Only EINVAL/ENOTTY from the exact standard stdout/stderr Sync are ignored.
Other output, internal-diagnostic write/short-write, and Sync failures remain
observable through the returned safe error chain.

The entry lifecycle gives cancellation a 30-second cleanup budget. Normal
completion flushes after work stops. If work/output remains blocked, it attempts a
static stderr timeout diagnostic for at most another 100 ms and returns exit 1;
even blocked stderr cannot hold the entry indefinitely. Main then exits without
claiming the unfinished work was flushed. Configure the supervisor/container
grace period to exceed that budget. The image/runtime contract allows 35 seconds
before killing Manager, another 5 seconds for supervision finish, and a container
stop grace period of at least 45 seconds. Image configuration and its Linux
acceptance remain separate work. A deadline exit does not prove that a remote
Docker Exec process stopped.

Run the public-behavior tests without Docker or ACME:

```sh
go test -count=1 -timeout 600s ./...
go test -race -count=1 -timeout 600s ./...
go vet ./...
go mod verify
```

On Linux, `TestProductionSIGHUPReloadsOnlyLevelWithPrecedence` builds the real
main, exercises HUP, atomic replacement, priority, invalid reload retention and
graceful TERM with a Lego fixture. `TestProductionShutdownDeadlineWithBlockedOutput`
fills a real stdout pipe and verifies the real main exits 1 around 30 seconds.
The CLI blocked-writer tests exercise the deadline on Windows with stdout or both
streams blocked and verify that `Sync` does not race unfinished work. Observer
tests cover Cron/control/task context; real encoders and fixture process/SDK HTTP
tests cover privacy and stream behavior. Linux test-binary cross-compilation is
not execution evidence.
