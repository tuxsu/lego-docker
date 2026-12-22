# Certificate issuance and recovery

## Run one convergence round

```sh
lego-manager --config /config/config.yaml
lego-manager --config /config/config.yaml once
lego-manager --config /config/config.yaml once --name example --no-deploy
```

No subcommand and `once` have the same behavior. For each selected certificate,
Manager recovers usable data, issues when missing or when policy requires new
material, and otherwise performs one ordinary Lego renewal check. A certificate
issued in this round does not receive another renewal check in the same round.
Matching account data and certificate resources are reused. CA name, complete
Directory URL and account email select the shared account. Key Type changes use
separate certificate resources without changing that account or forcing renewal.

The certificate round finishes for all selected names before available snapshots
are deployed. An independent certificate or deployment failure does not cancel
the other selected work. Any failure produces a nonzero exit after this one
round; Manager does not schedule or wait for long-term retries. Lego's own ARI
and process behavior remain unchanged. Deployment failures never request a new
certificate or imply `renew --force`.

`--no-deploy` bypasses all Docker initialization for `once`, `issue` and `renew`.
Disabling Docker in configuration has the same effect. Ordinary deployment skips
unchanged successful target/container records, including reload commands. Use
`deploy --force` to repeat deployment from existing material; see
`docs/deployment.md` for the comparison and failure guarantees.

## Initialize or recover without a renewal check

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

The Dockerfile's `LEGO_IMAGE` pins the CLI. Manager executes `lego run` directly with
separate arguments, a managed `--cert.name`, the exact configured SAN set and an
uppercase Lego Key Type (EC384 by default). It omits `--renew-days` for `renew_days: 0`
and passes `--renew-force` only for a forced renewal. Both inherited and configured `LEGO_*`/`MANAGER_*` environment
variables are filtered before Manager injects its task identity. Configured
Provider credentials override inherited values. The Manager executable path must
contain no whitespace because the verified Lego Hook parser uses whitespace
splitting rather than shell quoting.

Native data is stored in `<data>/lego/<account-id>/`, where `account-id` is the
SHA-256 digest of the JSON CA identity (`name`, exact `server`, `email`).
All certificates selecting that identity share this `--path` and the explicit
`--account-id`. Official Lego stores `account.json` and `<account-id>.key` together
under `accounts/<sanitized-server-host>/<account-id>/`; Manager verifies the saved
identity, registration and private key before reusing an account. Leaf resources
use `certificates/<managed-name>.<key_type>.*`, so names and Key Types retain
independent certificate keys while sharing one account key.

Manager writes `<data>/state/accounts/<account-id>.json` before the first child
process. This usage record survives loss of the native directory. An existing
record, account directory or saved native certificate resources prevent missing,
invalid or unregistered account files from being treated as a fresh account.
Keep this whole native directory,
including accounts and resources, and the state directory on persistent storage. Do not initialize
a separate default-domain-named certificate and expect discovery automatically.

On first use Manager sets `LEGO_LOG_FORMAT=json`. An exit code of 1 with a final
Lego error beginning `registration: set up client: ` identifies failure before
registration. Under the account lock, Manager removes empty account parent
directories and releases the first-use record for the next scheduled or manual
attempt. Remaining account files, cancellation, ambiguous errors or output
exceeding 16 KiB retain the record. Existing accounts always require their original key.

Before an issuance or renewal check, the shared account lock protects these
account transitions:

| Existing evidence | Action |
| --- | --- |
| No usage record, account files or certificate resources | Write the first-use record, then allow ordinary registration |
| Matching usage record, account identity, valid registration and valid key | Reuse the account |
| Matching usage record and valid original key, with missing or syntactically damaged JSON or missing registration | Recover the same account using the official CLI |
| Missing/damaged key, conflicting account identity, invalid registration URL/status, damaged/missing usage evidence or unknown schema | Refuse; restore the original backup or explicitly select a new CA identity |

Recovery calls `lego accounts recover --path <recovery-root> --server <server>
--email <email> --account-id <id> --private-key <original-key>`. The fixed version
requires interactive confirmation and does not accept `--accept-tos` here;
Manager supplies exactly `Y\n` on a bounded stdin stream. It never constructs an
ACME registration request or supplies a replacement key. Recovery uses
`<native-root>/.account-recovery/<account-id>/`, rather than writing through the
original account directory. Manager validates the official account fields
(`id`, `email`, `server`, `registration.accountURL`, `registration.status`) and
the recovered key's public identity before atomically replacing only
`account.json`. The original key bytes remain unchanged. Before replacing a
damaged record, Manager retains one `account.json.recovery` evidence file.
The recovery workspace contains private-key material and needs the same backup
and access protection as the rest of the native root; it is one bounded workspace,
not an account history.

An interrupted or nonzero recovery is assessed from actual validated files.
A complete recovery workspace matching the original key can be promoted on
retry without another recovery request. Failure retains original and staged
evidence and leaves existing certificate snapshots available. Account repair
runs only at the existing Lego execution boundary; snapshot reads and deployment
do not register or repair accounts. An account failure does not prevent another
CA's task or deployment of a certificate matching the selected CA.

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

`<data>/state/<name>/certificate.json` contains schema version 2, the managed
identity, selected CA name, exact Directory URL, email, domains, validity, Key Type,
per-file SHA-256 digests and an aggregate content fingerprint. It contains no
private key, EAB or Provider credentials. Schema 1 published and recovery material
remains readable with unknown CA provenance; current configuration never supplies
missing provenance, and such material does not match the selected CA.
The internal Hook validates the official identity and material paths, then writes
`hook.json` with the same secret-free metadata. Its fingerprint is a change hint,
not an instruction to issue or deploy. Hook processing does not acquire the
parent's certificate or account lock.

Publication computes and validates all output bytes before replacing files
individually with the shared atomic-write primitive. `certificate.json` is
written last. `<data>/state/<name>/recovery.pem`, mode 0600, stores exactly one
validated recovery bundle. Before publication it retains the previous valid
snapshot, or the first candidate when no previous snapshot exists. Failure
attempts rollback and retains the recovery bundle; success replaces that bundle
with the current snapshot. This is recovery storage, not a history of versions.
Back it up and protect it as private-key material.

Manager readers and writers use `<data>/locks/<name>.lock`; lock files remain in
place. Lego execution then acquires `<data>/locks/accounts/<account-id>.lock` and
holds it through account validation, child execution and final account validation.
Mutating Manager operations first hold shared CA policy ownership for the whole
selected batch; a daemon holds it for its entire lifetime, including cleanup.
The order is CA policy ownership, global concurrency slot, certificate lock,
account lock. Account
waiting uses the task context and supports cancellation. The account lock is
released before deployment acquires any container lock. Hook processing does not
reacquire either parent lock. External readers do not participate in those locks. Mount the parent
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

- `(*config.Config).Snapshot() *config.Config` copies mutable configuration data
  while preserving the private resolved account identity, EAB values and secrets.
- `manager.New(*config.Config, *zap.Logger) *Manager` deep copies an already
  effective, validated configuration. It accepts an injected logger; nil disables
  logging.
- `(*Manager).Issue(context.Context, name string) error` performs one selected
  issuance/recovery round. Empty name selects all. It owns per-certificate locks;
  aggregated errors preserve their underlying causes.
- `(*Manager).Once(context.Context, name string) error` selects issuance/recovery
  or ordinary renewal under the same lock, with at most one Lego invocation per
  selected certificate. Like Issue and Renew, it performs the certificate round;
  CLI then calls Deploy unless `--no-deploy` is set. These rounds acquire the
  shared Manager concurrency slot before the certificate lock.
- `(*Manager).Snapshot(context.Context, name string) (*certificate.Snapshot, error)`
  owns CA policy and acquires the certificate lock to recover a validated matching snapshot. Its
  owned byte buffers can be retained after the lock is released. Deployment owns
  its own certificate lock through recovery, remote operations and state commit;
  it must not call Snapshot while holding that same lock.
- `lego.NativePath(dataDirectory string, policy config.Certificate) string` is the
  shared account directory; `lego.Run(ctx, binary, dataDirectory, policy, logger)`
  owns the account lock, account guard, process execution, environment, bounded
  streams and descendant cleanup.
  It does not acquire the certificate lock or publish standard material.
- `certificate.NewStore(root, policy)` returns a Store whose `Recover(nativeDir,
  now)` and `Publish(snapshot, now)` methods require the caller's certificate lock.
  Publish accepts a Snapshot produced by material validation, not arbitrary bytes.
  `ReadNative(directory, policy, now)` and `Parse(policy, cert, issuer, key, now)`
  supply that validation. `ErrPolicy` identifies structurally valid material that
  differs from current policy; `ErrSchema` identifies unsupported state.
- `certificate.Snapshot` exposes `Metadata` and five normalized `Files` buffers.
  Treat these as immutable after validation. `Metadata.Fingerprint` identifies
  exported content; `Metadata.CA` records the non-sensitive selected CA identity.
  `Metadata.MatchesCA(policy)` compares provenance against the immutable loaded
  identity. `certificate.NativeName(name, keyType)` is the one native resource
  naming rule shared by the Store, Lego argv, renewal and Hook.

## Renewal and configuration changes

`renew [--name NAME]` checks existing certificates once, then deploys available
snapshots even when another selected certificate's renewal fails. Unchanged
successful deployments are skipped. `--no-deploy` suppresses Docker access.
Renew refuses
missing or structurally invalid native materials instead of initializing a
certificate. `renew --force --name NAME --no-deploy` is the only CLI operation
that requests `--renew-force`. Force without a name is rejected before any
business operation. Ordinary checks omit `--renew-days` when `renew_days` is zero;
positive values are passed explicitly. Manager leaves ARI and random sleep under
Lego's control.

Both issue and renewal enforce the exact configured SAN set with
`--force-cert-domains`. When valid native PEM materials exist but their resource
JSON is missing, Manager restores only the validated ID, domains and key type
before invoking Lego. It does not invent ACME URLs. This keeps Lego on its
existing-certificate branch. Existing resource JSON, including `origin`,
is checked against those materials and retained byte for byte. Malformed JSON,
unknown fields and inconsistent identity are refused before invoking Lego.

Key Type changes use the existing isolated native identity to obtain matching
materials, without forcing renewal of the old key. Renew permits this only when
a validated existing certificate belongs to the selected full CA identity.
Changing the CA name, complete Directory URL, email, or first default CA requires
`issue`, `once`, or the next daemon certificate task to obtain matching material
without waiting for the old certificate's renewal window. Renew refuses such
initialization and advises `issue`. The selected CA never falls back to another CA.
Failed changes retain the previous valid standard outputs and single recovery
copy. When switching identity, a nonzero Lego or Hook exit retains the published
previous snapshot and reports failure even if the child saved new native material.
A later issue task can validate and recover that material without another ACME
request. Within the same identity, a nonzero exit remains recoverable when
different, matching, valid material was saved. An export failure does not itself
trigger another ACME operation.
While a valid published snapshot records another or unknown CA identity,
read-only inspection reports that recorded provenance ahead of uncommitted
native material. Deployment cannot promote a failed switch implicitly; `issue`
or `once` owns that recovery and publication.

Both normal and forced deployment validate full CA identity, SANs, key type and
validity before creating the Docker client. Unknown provenance and mismatches
pause deployment; existing business files remain in place. Account failures do
not block deployment of matching valid snapshots or work for healthy CAs.
Events, periodic reconciliation and deployment retries inspect existing
materials only. Retry and deployment cache keys include the selected full
non-sensitive CA identity. Certificate retry keys explicitly list non-sensitive
policy fields and omit DNS/EAB credentials and their source paths; credential
rotation preserves a saved retry's schedule. CA identity changes invalidate
saved retries from the previous policy.

`status [--name NAME] [--output text|json]` inspects actual material, including
expired certificates and valid saved material from an older configuration.
It reports actual SANs, Server, key type, leaf validity and content fingerprint,
plus whether the material matches the current configuration. Both formats include
`selected_ca`, `recorded_ca`, `ca_match` and deployment `paused_reason`.
`ca_match` is `match`, `mismatch`, `unknown` for unrecorded provenance, or `missing`
for absent materials. `recorded_ca` is null/unknown when no trusted identity was
recorded; status never infers it from issuer text or the current selection.
Unknown provenance has state `provenance_unknown`. Inspection cannot
produce a deployable Snapshot; expiry and policy checks still apply to Snapshot
and publication. Status takes the existing certificate lock and does not invoke
Lego or initialize a Docker client. Output defaults to `text`; other choices
besides `text` and `json` fail with a nonzero result. JSON is an array with
diagnostics on stderr.
Missing material has state `missing` without pretending to be valid. Invalid or
unsupported state is reported with a nonzero result.

Deployment is `not_configured` when disabled or without targets, otherwise it
reports saved deployment results or `unknown` when no records exist. An unusable
snapshot reports deployment `paused` with a reason; saved records remain visible
as historical evidence. Task boundary logs include selected and recorded CA
identities, failure stage and a recovery suggestion without adding a second
final error log. Schedule
reports the effective five-field Cron, timezone and next future check, with
state `scheduled`. JSON includes the last saved scheduler results when present.
These describe the configured plan and known deployments, not a daemon heartbeat
or live remote verification. See `docs/daemon.md` for scheduling, lock order,
shutdown and Linux acceptance commands.

Additional interfaces:

- `(*Manager).Renew(ctx, name string, force bool) error` owns per-certificate locks,
  selects all for an empty name, aggregates failures and rejects unnamed force.
- `(*Manager).Status(ctx, name string) ([]CertificateStatus, error)` owns each
  certificate lock in turn, returns partial status with aggregated failures and
  uses the same name selection rules.
- `(*Store).Inspect(nativeDir, now)` and `certificate.InspectNative(directory,
  policy, now)` return structurally validated Metadata, including expired or
  mismatched material. They never return deployable certificate bytes.
- `lego.PrepareRenewal(directory, metadata)` checks or repairs native resource
  JSON from validated Metadata. The caller owns the certificate lock.
- `lego.Renew(ctx, binary, dataDirectory, policy, logger, force)` shares Run's
  shared-account lock and process implementation and adds the explicit force
  option; it does not publish standard certificate files.

Recover, Publish, Inspect and status probe the certificate state schema envelope
independently of current-version fields. A future schema is refused even when
other fields have incompatible types; its bytes are preserved.
