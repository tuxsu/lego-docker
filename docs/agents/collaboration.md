# Agent collaboration

Use the repository's Go tool to collect session evidence and check integration candidates:

```text
go run ./tools/agentops ledger -logs <session-log-directory> -session <root-session-id>
go run ./tools/agentops check-merge -repo <integration-worktree> -worktree <worker-worktree> -integration <integration-ref> -source <worker-ref>
```

Both commands emit JSON. They leave session logs, Git refs and worktrees unchanged. `check-merge` exits nonzero when a prerequisite fails; inspect its report before continuing. Existing `go test ./...` and `go vet ./...` include this tool.

## Session ledger

Generate the ledger when resuming a long session and after worker handoffs. Supply a log directory covering the whole session, including children started on later dates. Store generated reports under ignored `build-output/`; local session logs stay outside the repository.

The ledger discovers the selected root and its descendants through `parent_thread_id`, then reads their recorded task events and close requests. Each record includes its log reference, initial working directory and initial commit. Message bodies, prompts, tool outputs and credentials are excluded from the report.

Interpret evidence precisely:

- `initial_cwd` and `initial_commit` describe session creation, before a worker may create its worktree.
- `last_task_event` describes the last observed task event, rather than live agent status.
- `close_requested_at` records a tool call requesting closure. A successful close response or current status must be checked separately.
- Missing child logs mean incomplete visibility. The ledger cannot discover a child whose metadata is absent.
- A malformed final JSONL record produces a warning, allowing a snapshot of an actively written log. Invalid earlier records, duplicate IDs, unavailable files and lines exceeding 8 MiB fail the command.

Keep confirmed task/worktree/commit/check references in an explicit handoff receipt instead of inferring them from arbitrary conversation text. Pass a JSON array with `-receipts <path>`:

```json
[
  {
    "agent_id": "<worker-session-id>",
    "task": ".scratch/<feature>/issues/01-task.md",
    "worktree": "<worker-worktree>",
    "commit": "<full-commit-sha>",
    "validation_refs": [".scratch/<feature>/issues/01-task.md#answer"]
  }
]
```

The resulting `reported_handoff` preserves the receipt's provenance; it does not verify its claims. Unknown or duplicate receipt IDs fail. At each handoff, confirm the actual commit and worktree, and record exact commands, outcomes and environment in the referenced ticket's Answer. Distinguish passed, failed and unexecuted checks.

## Integration checks

Run `check-merge` against the actual integration and registered worker worktrees. It checks both worktrees, including staged and untracked files; resolves refs to commits; confirms their HEADs; and checks ancestry. A clean fast-forward candidate or an already merged source can be `ready`. Divergent history requires the worker to integrate the latest changes and repeat relevant validation before another check.

The tool performs these checks only. The designated merger still owns conflict resolution, integration and its review. After integration, confirm the resulting commit and rerun the checks before cleanup. Retain worktrees with uncommitted or unmerged work.

For previously validated content, add `-validated <full-commit-sha>`:

- `source_tree_matches_validation` compares the source tree with that commit.
- `integration_tree_matches_validation` compares the current integration tree separately.
- Tree equality proves identical tracked content. For validation reuse, reviewers assess the supporting evidence and compatibility using [Coding Standards](../../CODING_STANDARDS.md).

These are snapshots of mutable refs and files. Recheck after any intervening change. The command neither merges nor deletes anything, and disables Git's optional index-refresh locks.

## Independent final reviews

Keep Standards and Spec reviews separate, using fresh reviewers in parallel against the same fixed baseline and reviewed commit:

- Standards: read [Coding Standards](../../CODING_STANDARDS.md), assess documented repository rules, label design heuristics separately and cite the source of each requirement.
- Spec: assess the originating specification; cite the requirement and the implementation or missing behavior.

The Standards review explicitly assesses codebase-design maintainability using the Module design criteria in Coding Standards. Record concrete module/interface findings and their caller impact, or state that no material maintainability issue was found. Keep this assessment attributable to Standards; Spec completeness remains a separate result.

Preserve both reports with their baseline and reviewed commit, then record fixes and validation. A clean Standards review cannot substitute for a Spec review. Use the invoked implementation skill's worker and merger workflow when it applies.

## Verification recorded for this tool

Synthetic JSONL tests cover descendant selection, handoff association, message exclusion, object-valued search arguments, close-request evidence, malformed records and duplicate identities. Temporary real Git repositories exercise fast-forward eligibility, ref/HEAD disagreement, dirty/staged/untracked work, divergent history, merged sources, unrelated stale worktree registrations and content comparisons; the tests verify that checking leaves integration HEAD unchanged.

The initial local snapshot produced 34 ledger records: the main thread and 33 descendants, with 32 distinct recorded close requests and no parse warnings. Those counts describe that snapshot, not current agent liveness or agents added afterward.

On Windows, `go test ./...`, `go vet ./...` and the new tool's race tests passed. Independent reviews found one Standards naming concern and one Spec defect involving unrelated stale worktrees. Both were fixed; the stale-worktree regression failed before the fix, then the tool's tests, race tests and vet passed afterward. Linux runtime and Docker operations were not run.
