# Configuration interface

`config.Load(path, config.Overrides{DataDir, LogLevel, LogFormat})` returns the
effective, validated configuration. An empty path selects `CONFIG_FILE`, then
`/config/config.yaml`. CLI overrides take precedence over corresponding
environment variables, YAML, and defaults. `TZ` overrides `timezone`;
`docker.host` takes precedence over `DOCKER_HOST` and the Unix socket default.

Build the command with `go build ./cmd/manager`, then run
`manager validate --config config.example.yaml`, `manager version`, or
`manager help`. Set `CF_TOKEN_COM` and `CF_TOKEN_NET` for the example. Validation
reads configuration and credential files, reports effective startup settings,
and never creates storage, contacts Docker, or invokes Lego.

`cli.NewCommand()` returns the Cobra root with the business commands registered.
`cli.LoadConfig(command)` reads its inherited global flags and applies the same
loader; explicit empty flag values are rejected. `cli.Execute(ctx, args,
stdout, stderr)` runs a fresh command tree and returns an exit code.

The version 1 YAML schema is illustrated by the root `config.example.yaml`.
`scheduler.cron` is inherited by certificates without their own `cron`.
`scheduler.concurrency` and `scheduler.retry` control scheduling; retry `enabled`
and `jitter` are booleans. Defaults and certificates use a string `dns` provider
and a separate `env` map. Credentials inherit only when the provider stays the
same. `defaults.cas` is a required, nonempty ordered list of CA profiles with
unique safe `name`, HTTPS Directory `server` (or loopback HTTP), and required
`email`. Certificate `ca` selects one whole profile; omission selects the current
first profile on every load. Reordering affects only implicit selections. Legacy
default or certificate `email`/`server` fields and certificate EAB overrides are
rejected. Certificate overrides resolve `dns`, `key_type`, `renew_days`, and
`cron`. The default `key_type` is `ec384`. Explicit `renew_days: 0` remains zero. Key types and
domains are normalized to lowercase. Each returned certificate has an
independent environment map and contains its effective policy.

`Certificate.AccountIdentity()` returns an immutable comparable value with
`Name()`, `Server()`, and `Email()` accessors. The complete Directory URL is
preserved, including its path. Identity resolution belongs to `config.Load`;
callers retain the returned configuration for the task lifetime and treat it as
a snapshot. The derived certificate `Email` and `Server` remain available to
existing callers but are not YAML inputs. DNS credentials, certificate key type,
renewal settings, EAB values and credential paths are not identity factors.

CA profiles accept `eab.enabled`, `kid`, `hmac`, `kid_file`, and `hmac_file`.
Enabled EAB requires exactly one value or file source for each credential.
Values support the existing `${NAME}` environment expansion. KID must be nonempty
and contain no whitespace/control characters; HMAC must decode as base64url,
with or without padding. Mounted secrets use the same bounded regular-file reader
as DNS credentials. All profiles, including unused profiles, are validated without
contacting a CA. Disabled EAB rejects residual credential
fields. Every profile is validated, including profiles no certificate selects.
EAB fields are excluded from JSON.

Each certificate receives a private resolved EAB snapshot, separate from its
account identity. Rotation is read on the next configuration load; an already
registered account is reused and credentials are only relevant to later registration.
Manager passes EAB values to the pinned Lego CLI through
`--eab --eab.kid <value> --eab.hmac <value>` in the existing controlled process
invocation. These values and source paths join the common
redaction set for structured fields, errors and bounded subprocess streams.
This use of argv exposes values to privileged process inspection; restrict host
process access. Credentials are never stored in Manager state.

`${NAME}` environment references are expanded in YAML string values after parsing, so
credential values cannot introduce YAML fields. Missing references are errors.
Official provider `*_FILE` variables retain their file paths for Lego; the
loader also inventories the contents for log redaction. Files must be regular,
not symlinks, nonempty, and at most 64 KiB. The configuration is at most 1 MiB.
Aliases, merges, nulls, multiple YAML documents, unknown fields, and duplicate
keys are rejected. Errors never echo configuration values or credential paths.

Deployment `files` maps `cert`, `chain`, `fullchain`, `key`, and `pem` to
`{path, mode, uid, gid}`. Modes accept numeric YAML octal or quoted octal and
permit only `0000`–`0777`; certificate defaults are `0644`, key/combined defaults
are `0600`. Paths are absolute, clean Linux paths. Commands are argv lists,
never interpreted as shell strings. Targets require labels; labels within a
target are ANDed. Any two selectors that lack a mutually exclusive common label
are considered potentially overlapping, including across certificates.
Overlapping file destinations and file/ancestor destinations are rejected.

`Config.Secrets()` returns a copy of the known credential inventory. Never log
the full configuration. DNS environments and command argv are excluded from
JSON encoding. Use `logging.New(cfg.Logging, stdout, stderr, cfg.Secrets())` to
obtain an injected `*zap.Logger` and shared `zap.AtomicLevel`; derived loggers
share that level. `logging.NewLineWriter(logger, stream)` returns an
`io.WriteCloser`, drains excess output, limits lines and total output, and
flushes the final partial line when closed. Call `logger.Sync()` on exit.

Business commands, daemon lifecycle and level-only SIGHUP reload are implemented;
see the root README and `docs/logging.md` for their operational contract and
the recorded Linux verification limits. Console `auto` detects the actual
output terminal on Windows/Linux; `always` explicitly enables color, `text`
and JSON disable it. Redaction covers
known values and common credential/URL/PEM patterns, not all unknown sensitive
data; truncated or transformed fragments require source-level output control.
