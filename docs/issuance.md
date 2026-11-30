# Certificate issuance and recovery

Initialize the persistent data directory through Manager using the same effective
configuration that later commands will use:

```sh
lego-manager --config /config/config.yaml issue --no-deploy
lego-manager --config /config/config.yaml issue --no-deploy --name example
```

The first command handles every configured Managed Certificate; the second selects
one name. Each selected certificate receives an independent timeout, lock, Provider
environment and result. A failure does not prevent the other selected certificates
from completing. The command exits nonzero if any selected task fails.
`--no-deploy` skips Docker initialization entirely, including when Docker is
enabled in configuration. `docker.enabled: false` also skips Docker. Without
`--no-deploy`, issuance/recovery is followed by deployment of available selected
certificates, including when another certificate's issuance fails. See
`docs/deployment.md` for copy, command and failure semantics.

Lego v5.8.2 is the verified CLI contract. Manager executes `lego run` directly with
separate arguments, a managed `--cert.name`, the exact configured SAN set and an
uppercase Lego Key Type. It omits `--renew-days` for `renew_days: 0` and never adds
`--renew-force`. Both inherited and configured `LEGO_*`/`MANAGER_*` environment
variables are filtered before Manager injects its task identity. Configured
Provider credentials override inherited values. The Manager executable path must
contain no whitespace because the verified Lego Hook parser uses whitespace
splitting rather than shell quoting.

Native data is stored in
`<data>/lego/<name>/<sha256(exact effective server URL)>/<key_type>/`.
The server digest isolates accounts as well as certificates. A Key Type change
uses another native identity because ordinary Lego renewal does not guarantee
immediate replacement for that change. Keep this whole native directory, including
accounts and resources, on persistent storage. Do not initialize a separate
default-domain-named certificate and expect Manager to discover it automatically.

Manager validates actual PEM material, independent of Lego resource JSON or Hook
success. Matching valid material is reused before invoking Lego. Missing or
damaged standard output is rebuilt from native material or a single recovery
copy. A nonzero Lego exit after a valid certificate was saved can therefore still
complete successfully. Incomplete or structurally invalid native material without
a usable snapshot is reported for recovery rather than silently reissued. A
valid certificate that differs in SAN, validity or Key Type can proceed through
ordinary Lego `run`; existing malformed resource JSON is refused. Unknown
certificate-state schema versions are refused without overwriting them.

The fixed published directory is `<data>/certificates/<name>/`:

| File | Contents | Default mode |
| --- | --- | --- |
| `cert.pem` | Leaf certificate | 0644 |
| `chain.pem` | Ordered, deduplicated issuer chain | 0644 |
| `fullchain.pem` | Leaf followed by issuer chain | 0644 |
| `privkey.pem` | Matching unencrypted private key | 0600 |
| `combined.pem` | Full chain followed by private key | 0600 |

`<data>/state/<name>/certificate.json` contains schema version 1, the managed
identity, exact domains, validity, Key Type, per-file SHA-256 digests and an
aggregate content fingerprint. It contains no private key or Provider credentials.
The internal Hook validates the official identity and material paths, then writes
`hook.json` with the same secret-free metadata. Its fingerprint is a change hint,
not an instruction to issue or deploy. Hook processing does not acquire the
parent's certificate lock.

Publication computes and validates all output bytes before replacing files
individually with the shared atomic-write primitive. `certificate.json` is
written last. `<data>/state/<name>/recovery.pem`, mode 0600, stores exactly one
validated recovery bundle. Before publication it retains the previous valid
snapshot, or the first candidate when no previous snapshot exists. Failure
attempts rollback and retains the recovery bundle; success replaces that bundle
with the current snapshot. This is recovery storage, not a history of versions.
Back it up and protect it as private-key material.

Manager readers and writers use `<data>/locks/<name>.lock`; lock files remain in
place. External readers do not participate in that lock. Mount the parent
certificate directory into a consuming container, rather than individual files:
atomic replacement changes an inode, so an individual file bind mount may
continue to expose its old contents. Fixed paths and per-file replacement do not
provide a transaction across all five files. External readers can observe mixed
generations during publication or failure. Consumers requiring stronger guarantees
need a coordinated reload/read protocol.

The supported sharing contract is a reliable local filesystem on one Linux host,
with flock, rename and directory-fsync semantics. Windows fixture checks and Linux
cross-compilation do not verify Linux runtime behavior. Follow-up Linux acceptance
should run `go test ./...` and `go test -race ./...` on that filesystem, exercise
concurrent Manager processes and interrupted publication, and inspect file modes
and parent-directory bind mounts. No production ACME or Docker operation is
needed for the process-fixture suite.

## Interfaces for subsequent tickets

- `manager.New(*config.Config, *zap.Logger) *Manager` accepts an already effective,
  validated configuration and an injected logger. A nil logger disables logging.
- `(*Manager).Issue(context.Context, name string) error` performs one selected
  issuance/recovery round. Empty name selects all. It owns per-certificate locks;
  aggregated errors preserve their underlying causes.
- `(*Manager).Snapshot(context.Context, name string) (*certificate.Snapshot, error)`
  acquires the certificate lock and recovers a validated matching snapshot. Its
  owned byte buffers can be retained after the lock is released. Deployment owns
  its own certificate lock through recovery, remote operations and state commit;
  it must not call Snapshot while holding that same lock.
- `lego.NativePath(dataDirectory string, policy config.Certificate) string` is the
  shared native identity; `lego.Run(ctx, binary, dataDirectory, policy, logger)`
  owns process execution, environment, bounded streams and descendant cleanup.
  It does not acquire the certificate lock or publish standard material.
- `certificate.NewStore(root, policy)` returns a Store whose `Recover(nativeDir,
  now)` and `Publish(snapshot, now)` methods require the caller's certificate lock.
  Publish accepts a Snapshot produced by material validation, not arbitrary bytes.
  `ReadNative(directory, policy, now)` and `Parse(policy, cert, issuer, key, now)`
  supply that validation. `ErrPolicy` identifies structurally valid material that
  differs from current policy; `ErrSchema` identifies unsupported state.
- `certificate.Snapshot` exposes `Metadata` and five normalized `Files` buffers.
  Treat these as immutable after validation. `Metadata.Fingerprint` identifies
  exported content; `Metadata.Server` separately identifies the issuing server.

Renewal/status, deployment, daemon scheduling and final CLI exit-code policy belong
to their own tickets. This implementation does not initialize a Docker client.
