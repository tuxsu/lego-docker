# CA Profiles 独立最终评审

基线：`1d20a61ae8fcc0abf8ec33383e28bb7171a779d7`。
冻结评审点：`ec7fe5552ee4a32ae690e6e39fb72d41cf2fcd10`。
两名全新上下文代理并行检查同一三点 diff 和完整 49 条提交记录；以下保留各自结论，不合并两个评审轴。

## Standards

评审代理：Euclid，`01a22da8-1877-7aa1-830c-2d2b1a1a53db`。

**STANDARDS review: no actionable findings**

Reviewed the fixed three-dot diff and complete captured 49-commit list. This report covers the Standards axis only.

**Documented standard breaches:** None identified against `CODING_STANDARDS.md` or the applicable repository instructions.

**Design judgement calls:** No material maintainability issue identified in the reviewed change. All twelve mandatory Fowler smells were assessed as possible heuristics, not hard requirements; none supports an actionable finding.

- **Depth and leverage:** `internal/lego/lego.go:45` owns account coordination around the process boundary. `internal/lego/accounts.go:175` contains recovery staging, original-key validation and promotion, keeping those ordering and preservation rules out of Manager callers.
- **Locality:** `internal/config/types.go:131` exposes the resolved account identity; `internal/certificate/certificate.go:52` and `internal/certificate/certificate.go:57` centralize durable provenance and matching. `internal/certificate/certificate.go:68` owns native resource naming. A change to these rules has an identifiable owner.
- **Ownership and lifetime:** `internal/manager/policy_ownership.go:25` centralizes admission and release. Shared ownership lasts through manual work or daemon cleanup, while nested work reuses ownership. Removing this boundary would scatter lock ordering and lifetime knowledge.
- **Seams and deletion test:** `internal/manager/policy_ownership_test.go:139` and `internal/manager/ca_acceptance_test.go:70` exercise public CLI/Manager behavior through process and target adapters. The change introduces no speculative registry or interface solely to expose internals.
- **Evidence:** The validation record and acceptance matrix distinguish recorded Windows results from Linux, image, s6 and real-authority acceptance that remains unexecuted.

Coverage: Tier 2, project `E-lego-docker`, graph generation `2026-11-30T18:09:29Z`. Checked all 78 relied-on paths. The excluded deployment source was read directly; other paths had no recorded coverage issue. Graph coverage remains best effort, and direct source resolved Go name-collision ambiguity. Repository HEAD matched the reviewed commit and the worktree remained clean.

Not checked: tests were not rerun; prior green suites are recorded evidence, not independent executions by this reviewer.
Residual risk: Linux/Docker/s6, real CA/DNS and physical-outage behavior remain unverified here.

## Spec

评审代理：Helmholtz，`01a22da8-6f5f-7de1-98e9-976202e43375`。

**SPEC axis review: two P2 findings**

Reviewed the full 58-story spec, approved tickets, commit list and connected implementation; implementation acceptance claims were treated as pointers.

- **(a) Partial requirement: a failure before Lego starts poisons first use — P2.** Origin: `.scratch/ca-profiles/spec.md:50`, “a genuinely new identity to register automatically”; line 94 requires distinguishing never-initialized identities from damaged accounts. `internal/lego/accounts.go:89` persists the prior-use guard before `internal/lego/lego.go:62` rejects a Manager executable path containing whitespace, and before process startup at `internal/lego/lego.go:100`. Concrete trigger: first run Manager from a path containing spaces, then move it to a supported path and retry with the same data/config. The first attempt never launches Lego, but the retry follows `internal/lego/accounts.go:53` and refuses the nonexistent account key. A corrected local startup problem therefore permanently blocks unattended registration without backup/new-identity intervention. Preserve the conservative guard when Lego may have run, but distinguish failures proven to precede child startup.
- **(b) Unrequested scope:** no substantive product scope creep identified. The planned ticket 07/review gate is not a product omission.
- **(c) Implemented incorrectly: empty account JSON bypasses recovery — P2.** Origin: `.scratch/ca-profiles/spec.md:51`, “a damaged existing account to recover using its original identity where possible”; line 117 explicitly includes damaged JSON. With valid identity state and the original private key intact, truncate `account.json` to zero bytes or whitespace. `internal/storage/storage.go:144` returns wrapped `io.EOF`; the recovery condition at `internal/lego/accounts.go:60` recognizes `io.ErrUnexpectedEOF` but omits `io.EOF`. It immediately returns backup/new-identity guidance instead of attempting the available original-key recovery, blocking dependent issuance/renewal. Include empty-input EOF in this recovery branch and its regression cases.

Static, best-effort graph/source review; no tests rerun and no repository changes. Docker, WSL, Linux, s6 and real CA operations were not executed; their runtime guarantees remain unverified.

## 修复跟踪

全部发现交由同一名全新上下文实现代理 Euler（`01a22db2-ea65-7781-80aa-f6e92bb83d23`），工作树 `E:/lego-ca-worktrees/review-fixes`，分支 `ca/review-fixes`。

| 原评审项 | 状态 | 必须保留的边界 |
| --- | --- | --- |
| Spec (a)，P2 | 修复中 | 只对可证明发生在 Lego 启动前的失败恢复首次使用能力；已经运行或结果不明的情况保留原使用证据，不重建账户。 |
| Spec (c)，P2 | 修复中 | 空文件和纯空白 JSON 使用现有原密钥恢复入口；不更换账户密钥，不触发替代注册。 |

07 与整体规格暂不关闭。修复的 RED→GREEN、最终提交和合并验证将在交付后补充；本文件的评审结论只针对冻结评审点。
