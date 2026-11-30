# Event-storm readiness repair

Status: test-only repair implemented; final gates in progress.

## Scope and diagnosis

Merged docs-only integration `c328386e420128c495e962db20cee058d7eec659` before this repair. The previously accepted P2 product remains `f08774c27177befc15f3ed51178cb0d54d4088ce`, integrated and independently checked at `965e7fcab7cf2c4df948aa2b165a13646c1b550c`. Product build evidence in [review-fixes.md](review-fixes.md) remains applicable.

The existing full-race RED is preserved in that evidence: Manager 533.238s, exit 1, only `TestDaemonCoalescesEventStormAndCancelsQueuedReconcile` failing at the old line 71, `deployment did not converge`. The unchanged test also failed alone on `965e7fc` and the review-fix starting revision `ec7fe555`; neither comparison by itself establishes pre-feature behavior.

Bounded diagnosis compared `965e7fc` with actual pre-feature `1d20a61ae8fcc0abf8ec33383e28bb7171a779d7`. Logging-only copies showed two valid orders:

| Revision / order | Observed state and outcome |
| --- | --- |
| `965e7fc`, natural Watch-first | Two lists; `inflight=0`, `maximum=1`; certificate and deployment successful; old prerequisite times out |
| Pre-feature `1d20a61`, natural startup-first | Four lists before storm; unchanged storm and cancellation assertions pass |
| Pre-feature `1d20a61`, controlled Watch-first | Two successful lists; same old prerequisite times out |
| `965e7fc`, controlled startup-first | Four lists before storm; unchanged storm and cancellation assertions pass |

In the natural Watch-first failure, Watch's Deploy finished at `2026-11-30T18:50:53.0946667Z`. Startup reached its Deploy at `18:50:53.1297943Z` using fake trigger `2026-11-30T12:00:00Z`; the existing stale-trigger guard in `internal/manager/retry.go:207` correctly suppressed the duplicate. At +10.183s there were still exactly two lists and successful state. The fake clock, guard, event-storm test, Watch and reconcile worker already permit this ordering before the CA feature. This is a duplicate-startup-count assumption, not evidence of lost deployment; scheduling-frequency effects were not measured.

The controlled-order barriers and diagnostic logging exist only in ignored source copies under `build-output/review-fixes/diagnosis/`. They hold the losing operation before its certificate lock until the chosen first Deploy completes. They are not production hooks or committed test machinery. Original diagnosis details also remain outside the branch at `E:/lego-ca-reconcile-diagnosis-965e7fc.md`.

## Smallest repair

Only `internal/manager/reconcile_test.go` changes executable test code: 16 insertions, 2 deletions. The HTTP fixture signals that it opened the event stream, and the test uses existing `clock.next`, `eventually`, and public `Manager.Status` deployment success to establish readiness. It no longer requires two startup Deploy rounds.

The 3,000-event storm, gated active reconcile, maximum-one-inflight and unchanged-list assertions, bounded active/queued cancellation and post-shutdown count check remain unchanged. No product file, dependency, timeout, or readiness sleep was added. The original 100ms storm observation interval is unchanged.

## Checks

All checks use Go 1.27.1 Windows/amd64, through `rtk proxy pwsh.exe -NoProfile -Command`. Ordinary tests/crossbuilds use CGO=0. Race checks use CGO=1, unset `GORACE`, `CC=E:/lego-native-tools/extracted/llvm-mingw-20261117-ucrt-x86_64/bin/x86_64-w64-mingw32-clang.exe`, and that compiler's bin directory prepended to PATH.

Committed-test focused GREEN:

```powershell
$env:CGO_ENABLED="0"
go test -count=5 -timeout=120s ./internal/manager -run "^TestDaemonCoalescesEventStormAndCancelsQueuedReconcile$"
# With the race environment above:
go test -race -count=5 -timeout=180s ./internal/manager -run "^TestDaemonCoalescesEventStormAndCancelsQueuedReconcile$"
```

Both exit 0: normal Manager 2.345s; race Manager 11.299s.

External controlled proofs copy the repaired test into the already instrumented ignored `965e7fc` source copy. Each combination of normal/race and `DIAG_ORDER=watch-first/startup-first` runs three separate fresh test processes so the diagnostic barrier resets. The exact per-process test command is:

```powershell
go test -v -count=1 -timeout=120s ./internal/manager -run "^TestDaemonCoalescesEventStormAndCancelsQueuedReconcile$"
# Add -race and use the race environment for race cases.
```

All 12 processes passed, exit 0:

| Environment / controlled order | Package durations | Ready / shutdown list counts |
| --- | --- | --- |
| CGO=0 / Watch-first | 0.687s, 0.663s, 0.662s | 2 / 3 in all runs |
| CGO=0 / startup-first | 0.699s, 0.568s, 0.608s | 2 / 3 in all runs |
| Race / Watch-first | 4.619s, 4.552s, 4.596s | 2 / 3 in all runs |
| Race / startup-first | 4.593s, 4.637s, 4.632s | 4 / 5 in all runs |

Every shutdown had `inflight=0`, `maximum=1`. Startup-first ordinary tests can become ready after startup's successful Deploy while Watch's own initial round is still pending; requiring that round to finish would reintroduce the unnecessary count assumption. Its first gated list and the subsequent storm/cancellation assertions still run. Each log is `build-output/review-fixes/diagnosis/repaired-<normal|race>-<watch-first|startup-first>-<1|2|3>.txt`. These ordering controls are separate evidence; the committed test has no diagnostic globals, environment switch, or schedule barrier.

Required final checks, after the focused proofs:

```powershell
$env:CGO_ENABLED="0"
go test -count=1 -timeout=600s ./...
go vet ./...
# With the race environment above and default unset GORACE:
go test -race -count=1 -timeout=900s ./...
# Compile only, with CGO=0 and each GOOS/GOARCH below:
go test -c -o <ignored-output> ./internal/manager
```

Full ordinary/vet, final full race, and changed Manager-test crosscompiles for Linux amd64, arm64 and arm with GOARM=7 are pending. Native/three-architecture product builds reuse the unchanged-product evidence. No Linux output, Docker/WSL, real CA/DNS/ACME or remote operation is executed. Parent owns final integration and cleanup.
