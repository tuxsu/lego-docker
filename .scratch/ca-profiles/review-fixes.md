# Final review account-lifecycle fixes

Status: P2s independently accepted and integrated at `965e7fc`; historical full-race failure and subsequent test-only readiness repair are tracked in [reconcile-readiness.md](reconcile-readiness.md).

## Scope and revisions

- Worktree: `E:/lego-ca-worktrees/review-fixes`; branch: `ca/review-fixes`.
- Exact starting integration commit: `ec7fe5552ee4a32ae690e6e39fb72d41cf2fcd10`.
- Frozen independent reports: `E:/lego-ca-spec-review.md` and `E:/lego-ca-standards-review.md`; preserved by the parent in [final-review.md](final-review.md). Standards reported zero findings; Spec reported the two P2 findings addressed here. These reports have not been rerun by this implementer.
- Product and regression commit: `f08774c27177befc15f3ed51178cb0d54d4088ce`.
- Merged the parent's report-only integration commit `bfd73316c80d9e6d51d4769e4f92c758236f4a1e`, producing `a830c7beae41122809b491d06df74c9d8aafe759`. Full verification below targets this combined commit; it has the same product and test content as `f08774c27177befc15f3ed51178cb0d54d4088ce`.
- Spec and ticket 07 remain claimed. The parent and a fresh merger own integration and tracker closure.

## Changes and public behavior

1. `internal/lego/lego.go` validates the Manager executable path before preparing account state. The private process runner reports whether a child process was created, including a conservative positive result when Windows process attachment fails after creation. `internal/lego/accounts.go` reports whether preparation created the first-use guard. Only a newly created guard is removed after a proven pre-child failure, while holding the existing account lock. Guard removal errors remain in the returned error chain. Existing or uncertain prior-use evidence is retained; there is no reset for a child that started, even if it left no native files.
2. Empty-input `io.EOF` joins syntax and unexpected-EOF errors at the existing original-key recovery seam. Matching state and a valid original key remain prerequisites. Recovery still runs through the official CLI command in its isolated workspace and preserves the original native key.

Changed product files: `internal/lego/accounts.go`, `internal/lego/lego.go`.
Changed tests and fixture: `internal/manager/accounts_test.go`, `internal/manager/account_recovery_test.go`, `internal/manager/manager_test.go`.
No public interface, dependency, identity rule, storage schema, recovery framework, or tracker state was added or changed.

The user explicitly approved the existing public CLI/Manager seams and real fixture subprocesses. The TDD and codebase-design skills were read from their actual `SKILL.md` files, together with their TDD test/mocking guidance, repository instructions, domain documents, ADRs, standards, specification and research.

Graph evidence used Tier 2, project `E-lego-docker` rooted at `E:/lego-docker`; latest coverage generation observed was `2026-11-30T18:25:03Z`. Symbol searches, both-direction traces and the exact `prepareAccount` snippet identified the account/process seam. All nine evidence files and the `internal/lego` scope had no recorded coverage issue. This graph indexes the root worktree, so the implementer also read the corresponding source and callers directly in the owned worktree and verified its exact starting revision; graph cleanliness is not a completeness claim.

## TDD evidence

All commands below were executed locally on 2026-12-01, using Go `go1.27.1 windows/amd64`. PowerShell was invoked only through `rtk proxy pwsh.exe -NoProfile -Command`.

### P2: first-use retries after proven startup failures

```powershell
rtk proxy pwsh.exe -NoProfile -Command '$env:CGO_ENABLED="0"; go test -count=1 -timeout=120s ./internal/manager -run "^TestAccountFirstUseRetriesAfter"'
```

- RED on unchanged product code: exit 1, Manager 0.639s. The real CLI process copied to a whitespace-containing Manager path failed validation without launching Lego, then the same config/data/identity failed its corrected-path retry with `shared account private key is unavailable`. An invalid Lego executable failed at actual child startup and produced the same poisoned retry. Missing executable preflight already permitted a retry and remained a passing control case.
- GREEN after the first product slice: exit 0, Manager 0.900s. Both corrected-startup retries completed and registered exactly once with the same identity/data.
- An earlier exploratory invocation expanded the environment assignment in the outer shell and printed `=0` as an unrecognized command; its test assertions failed too, but it is not counted as CGO=0 evidence. The correctly quoted command above was repeated for RED and GREEN. The missing-binary assertion was also corrected to expect the existing Manager preflight error rather than incorrectly requiring it to reach `exec.Start`.
- Added preservation regressions: an actually started child that exits before saving account files cannot be retried as fresh; an existing account's invalid-executable failure cannot erase whole-native-root-loss protection. Existing account-lock, missing-key, unknown-state and recovery-interruption cases are included in the focused suite.

### P2: empty and whitespace account records

```powershell
rtk proxy pwsh.exe -NoProfile -Command '$env:CGO_ENABLED="0"; go test -count=1 -timeout=120s ./internal/manager -run "^TestSharedAccountRecoveryPreservesOriginalIdentityAndKey/(empty_record|whitespace_record)$"'
```

- RED before adding `io.EOF` to recovery: exit 1, Manager 0.613s. Both public Manager renewal cases failed with `shared account record is damaged` and a wrapped `account.json: EOF`.
- GREEN after the one-condition extension: exit 0, Manager 1.085s.
- Each case starts with a real fixture-issued account, overwrites `account.json` with zero bytes or `" \t\r\n"`, then renews through Manager and a real recovery subprocess. Assertions require byte-for-byte preservation of the original account key, exactly one recovery, only the original registration, successful issuance, and preservation of the damaged record as recovery evidence.

## Combined validation

### Focused ordinary tests

```powershell
rtk proxy pwsh.exe -NoProfile -Command '$env:CGO_ENABLED="0"; gofmt -w internal/lego/accounts.go internal/lego/lego.go internal/manager/accounts_test.go internal/manager/account_recovery_test.go internal/manager/manager_test.go; go test -count=1 -timeout=240s ./internal/manager -run "Test(Account|UsedAccount|SharedAccount|UnknownRecovery|FailedAccountRecovery|CompletedRecovery|RecoveryCancellation|WaitingForSharedAccount|IssueReportsProcessStart|HookCompletes)"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; git diff --check; git diff --stat'
```

PASS, exit 0, Manager 17.458s, on the product/test content committed as `f08774c27177befc15f3ed51178cb0d54d4088ce`. Includes real cross-process first-use/recovery serialization, cancellation and Windows parent death, completed/partial recovery workspaces, failed recovery, diagnostic preservation, whole-native loss, original-key protection, and hook lock behavior.

### Focused race

```powershell
rtk proxy pwsh.exe -NoProfile -Command '$env:CGO_ENABLED="1"; $env:CC="E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe"; $env:PATH="E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin;" + $env:PATH; Remove-Item Env:GORACE -ErrorAction SilentlyContinue; go env GOVERSION GOOS GOARCH CGO_ENABLED CC; go test -race -count=1 -timeout=300s ./internal/manager -run "Test(Account|UsedAccount|SharedAccount|UnknownRecovery|FailedAccountRecovery|CompletedRecovery|RecoveryCancellation|WaitingForSharedAccount|IssueReportsProcessStart|HookCompletes)"'
```

PASS, exit 0, Manager 102.543s at `a830c7beae41122809b491d06df74c9d8aafe759`. Environment output confirmed Windows/amd64, Go 1.27.1, CGO=1 and the requested compiler. `GORACE` was unset.

### Full ordinary tests and vet

```powershell
rtk proxy pwsh.exe -NoProfile -Command '$env:CGO_ENABLED="0"; go env GOVERSION GOOS GOARCH CGO_ENABLED; go test -count=1 -timeout=600s ./...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; go vet ./...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; git diff --check'
```

PASS, exit 0, at `a830c7beae41122809b491d06df74c9d8aafe759`: CLI 61.754s, Manager 104.670s; all other tested packages passed. The following `go vet ./...` and `git diff --check` also exited 0. Environment output confirmed CGO=0.

### Final full race

```powershell
rtk proxy pwsh.exe -NoProfile -Command '$env:CGO_ENABLED="1"; $env:CC="E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe"; $env:PATH="E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin;" + $env:PATH; Remove-Item Env:GORACE -ErrorAction SilentlyContinue; go env GOVERSION GOOS GOARCH CGO_ENABLED CC; go test -race -count=1 -timeout=900s ./...'
```

FAIL, exit 1, at `a830c7beae41122809b491d06df74c9d8aafe759`: Manager 533.238s. The single reported failure was:

```text
--- FAIL: TestDaemonCoalescesEventStormAndCancelsQueuedReconcile (11.38s)
    reconcile_test.go:71: deployment did not converge
```

All other packages passed, including CLI 65.297s. No data-race diagnostic was reported. The failing assertion waits up to 10 seconds for `lists.Load() >= 4` before the event storm is sent; it is outside the two reviewed account behaviors. Product and test content were not changed after this run.

The same test was then run alone on the fixed branch, in the same race environment:

```powershell
rtk proxy pwsh.exe -NoProfile -Command '$env:CGO_ENABLED="1"; $env:CC="E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe"; $env:PATH="E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin;" + $env:PATH; Remove-Item Env:GORACE -ErrorAction SilentlyContinue; go test -race -count=1 -timeout=120s ./internal/manager -run "^TestDaemonCoalescesEventStormAndCancelsQueuedReconcile$"'
```

FAIL, exit 1, Manager 11.541s; test 11.41s; identical line-71 `deployment did not converge`.

To distinguish this from a regression, an untouched archive of the exact starting commit was expanded only inside ignored `build-output/review-fixes/` and that single test was run with the same race settings:

```powershell
rtk proxy pwsh.exe -NoProfile -Command '$baselineDirectory=Join-Path (Get-Location) "build-output/review-fixes/baseline-ec7fe555"; $baselineArchive=Join-Path (Get-Location) "build-output/review-fixes/baseline-ec7fe555.zip"; git archive --format=zip --output=$baselineArchive ec7fe5552ee4a32ae690e6e39fb72d41cf2fcd10; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; Expand-Archive -LiteralPath $baselineArchive -DestinationPath $baselineDirectory; Set-Location -LiteralPath $baselineDirectory; $env:CGO_ENABLED="1"; $env:CC="E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe"; $env:PATH="E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin;" + $env:PATH; Remove-Item Env:GORACE -ErrorAction SilentlyContinue; go test -race -count=1 -timeout=120s ./internal/manager -run "^TestDaemonCoalescesEventStormAndCancelsQueuedReconcile$"'
```

FAIL, exit 1, Manager 13.324s; test 12.00s; identical line-71 `deployment did not converge`, on the original `ec7fe5552ee4a32ae690e6e39fb72d41cf2fcd10` code. This proves the observed failure already exists before these account fixes; it does not establish the underlying scheduling cause. No failing test was skipped or relaxed, and the full-race gate is not reported as passing.

The narrow investigation used `investigate-first`, graph symbol/trace/snippet evidence and direct worktree source, with clean best-effort coverage for `internal/manager/reconcile_test.go`, `internal/manager/deploy_test.go`, `internal/manager/daemon.go` and `internal/manager/reconcile.go`. Those four files have no diff from the starting commit. No reconcile product or test changes were made; the parent/fresh merger must decide how to handle this preexisting gate failure.

### Builds

```powershell
rtk proxy pwsh.exe -NoProfile -Command '$env:CGO_ENABLED="0"; $outputDirectory=Join-Path (Get-Location) "build-output/review-fixes"; New-Item -ItemType Directory -Force -Path $outputDirectory | Out-Null; go build -o (Join-Path $outputDirectory "manager-windows-amd64.exe") ./cmd/manager; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; foreach ($architecture in @("amd64", "arm64", "arm")) { $env:GOOS="linux"; $env:GOARCH=$architecture; if ($architecture -eq "arm") { $env:GOARM="7" } else { Remove-Item Env:GOARM -ErrorAction SilentlyContinue }; go build -o (Join-Path $outputDirectory "manager-linux-$architecture") ./cmd/manager; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; go test -c -o (Join-Path $outputDirectory "manager-tests-linux-$architecture") ./internal/manager; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; Write-Output "PASS crossbuild linux/$architecture Manager and Manager tests" }; git status --short --branch; git rev-parse HEAD HEAD^{tree}; git log -3 --oneline'
```

Native Windows Manager build and all three Linux Manager/Manager-test crossbuild pairs passed. Artifacts are ignored under `build-output/review-fixes/`; none of the Linux outputs was executed. The subsequent diagnostic `git rev-parse HEAD HEAD^{tree}` was parsed incorrectly by PowerShell because its revision expression was unquoted; it printed `fatal: ambiguous argument 'dAByAGUAZQA='`. This did not affect any build. The final handoff checks use a quoted revision expression.

The corrected `git rev-parse HEAD "HEAD^{tree}"` returned `a830c7beae41122809b491d06df74c9d8aafe759`, tree `63bb04bb548286df1958dd9bce04d90488d43ed9`.

## Limits and handoff

No Docker command, Docker daemon operation, WSL, Linux executable/script/Make/APK execution, real ACME/DNS/CA request, remote Git/PR/workflow operation, or publication was performed. Existing synthetic process and HTTP fixtures are local acceptance evidence; compilation is not Linux runtime evidence.

The two frozen independent reviews describe the pre-fix revision and remain attributable to their original reviewers. This document records implementation and regression verification, not a new independent review or a claim that unexecuted Linux/real-CA acceptance passed.

Both P2 regressions are green, including the focused account race suite. The full default race command was executed to completion with the required 900-second allowance and failed on a preexisting event-storm convergence assertion, reproduced on the exact starting revision. This remains a handoff risk rather than an unrelated code change or a claimed passing gate.
