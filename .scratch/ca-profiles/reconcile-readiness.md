# Event-storm readiness repair

Status: test-only repair complete; all required gates passed.

## Scope and diagnosis

Merged docs-only integration `c328386e420128c495e962db20cee058d7eec659` before this repair. The previously accepted P2 product remains `f08774c27177befc15f3ed51178cb0d54d4088ce`, integrated and independently checked at `965e7fcab7cf2c4df948aa2b165a13646c1b550c`. Product build evidence in [review-fixes.md](review-fixes.md) remains applicable.

The existing full-race RED is preserved in that evidence: Manager 533.238s, exit 1, only `TestDaemonCoalescesEventStormAndCancelsQueuedReconcile` failing at the old line 71, `deployment did not converge`. The unchanged test also failed alone on `965e7fc` and the review-fix starting revision `ec7fe555`; neither comparison by itself establishes pre-feature behavior.

Bounded diagnosis compared `965e7fc` with actual pre-feature `1d20a61ae8fcc0abf8ec33383e28bb7171a779d7`. Logging-only copies showed two valid orders:

| Revision / order | Observed state and outcome |
| --- | --- |
| `965e7fc`, natural Watch-first | Two lists; `inflight=0`, `maximum=1`; certificate and deployment successful; old prerequisite times out, exit 1 / Manager 13.407s |
| Pre-feature `1d20a61`, natural startup-first | Four lists before storm; unchanged storm and cancellation assertions pass, exit 0 / Manager 4.442s |
| Pre-feature `1d20a61`, controlled Watch-first | Two successful lists; same old prerequisite times out, exit 1 / Manager 13.377s |
| `965e7fc`, controlled startup-first | Four lists before storm; unchanged storm and cancellation assertions pass, exit 0 / Manager 4.759s |

In the natural Watch-first failure, Watch's Deploy finished at `2026-11-30T18:50:53.0946667Z`. Startup reached its Deploy at `18:50:53.1297943Z` using fake trigger `2026-11-30T12:00:00Z`; the existing stale-trigger guard in `internal/manager/retry.go:207` correctly suppressed the duplicate. At +10.183s there were still exactly two lists and successful state. The fake clock, guard, event-storm test, Watch and reconcile worker already permit this ordering before the CA feature. This is a duplicate-startup-count assumption, not evidence of lost deployment; scheduling-frequency effects were not measured.

The controlled-order barriers and diagnostic logging exist only in ignored source copies under `build-output/review-fixes/diagnosis/`. They hold the losing operation before its certificate lock until the chosen first Deploy completes. They are not production hooks or committed test machinery. The controlled pre-feature failure is not an unmodified pre-feature full-suite failure. Original diagnosis details also remain outside the branch at `E:/lego-ca-reconcile-diagnosis-965e7fc.md`.

## Smallest repair

Only `internal/manager/reconcile_test.go` changes executable test code: 16 insertions, 2 deletions. The HTTP fixture signals that it opened the event stream, and the test uses existing `clock.next`, `eventually`, and public `Manager.Status` deployment success to establish readiness. It no longer requires two startup Deploy rounds.

The 3,000-event storm, gated active reconcile, maximum-one-inflight and unchanged-list assertions, bounded active/queued cancellation and post-shutdown count check remain unchanged. No product file or dependency changed; no timeout was increased and no readiness sleep was added. The new listener wait uses the existing tests' 10-second bound. The original 100ms storm observation interval is unchanged.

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

The parent preserved all 16 completed diagnosis/order-proof `.txt` logs in the integration checkout's ignored `E:/lego-docker/build-output/ca-profiles-diagnosis` and verified each SHA256 against the worker source. This durable local copy survives final worker-worktree cleanup.

The test-only commit is `8d749a647784398ea0ad137dbedf19cd6c77ae2b`; merging the latest local integration ref immediately afterward reported already up to date. Required final checks use this executable source:

```powershell
$env:CGO_ENABLED="0"
go test -count=1 -timeout=600s ./...
go vet ./...
# With the race environment above and default unset GORACE:
go test -race -count=1 -timeout=900s ./...
# Compile only, with CGO=0 and each GOOS/GOARCH below:
go test -c -o <ignored-output> ./internal/manager
```

Full ordinary tests passed, exit 0: Manager 99.346s, CLI 61.452s; vet and diff check passed. Changed Manager tests crosscompiled successfully for Linux amd64, arm64 and arm with GOARM=7, all CGO=0. Outputs are ignored `build-output/review-fixes/manager-tests-readiness-linux-<amd64|arm64|arm>` and were not executed.

Final default full race passed, exit 0: Manager 527.449s, CLI 64.762s, every package successful and no race diagnostic. The command used `-race -count=1 -timeout=900s ./...`, with `GORACE` unset. Raw output is `build-output/review-fixes/full-race-readiness-8d749a6.txt`. No full suite was repeated after its successful run.

Native/three-architecture product builds reuse the unchanged-product evidence. The entire executable-source diff from `c328386` is `internal/manager/reconcile_test.go`; other differences are the two evidence documents. After the gates, only this Markdown evidence was updated; the executable source remains exactly `8d749a647784398ea0ad137dbedf19cd6c77ae2b`. No Linux output, Docker/WSL, real CA/DNS/ACME or remote operation is executed. Parent owns final integration and cleanup.

## Parent integration and cleanup

Fresh merger Popper independently fast-forwarded `296b228b43fe35a529a4cc88c67a0fd0da215734` into `integration/ca-profiles`; its tree is `f0d2393cf583448110a90f48eca057ecf8036f57`. Pre/post merge checks passed; the entire delta after validated `8d749a6` was one evidence Markdown file. The fresh root focused event test passed in 0.634s, CGO=0; formatting and diff checks passed.

Parent preserved the 16 completed diagnostic/order-control logs at ignored `build-output/ca-profiles-diagnosis/` and the final full-race log at ignored `build-output/ca-profiles-validation/`, checking each copied file's SHA256. These local copies remain after removal of the eight clean, integrated implementation worktrees; branches and commits are retained. The earlier worktree-local raw-log paths describe the execution location, not a remaining worktree. Final tracker/validation edits change only Markdown; runtime limitations above remain unchanged.
