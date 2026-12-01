# Coding Standards

Use the task routing in [AGENTS.md](AGENTS.md#coding-standards-and-collaboration) to select sections for the current work. Formatting, static checks and executable acceptance conditions belong in the existing checks and tests.

## Module design

Prefer deep modules with a small interface that hides implementation details. Follow the surrounding code, inject dependencies at real external boundaries, and introduce interfaces only where behavior actually varies. Review whether an abstraction reduces the caller's knowledge and future maintenance work.

Apply the codebase-design principles during review:

- Depth and leverage: assess what callers can accomplish through the interface, including its error modes, ownership, ordering and lifetime rules. A small method count alone does not establish depth.
- Locality: keep one identity, policy or matching rule with one owner and reuse it across callers. Identify changes that require the same decision to be edited in several places.
- Seam discipline: prefer existing public interfaces and adapters for behavioral tests. Add dependency injection where behavior actually varies, rather than exposing implementation details for tests.
- Deletion test: an abstraction earns its place when deleting it would scatter necessary knowledge across callers. Remove speculative registries, factories and forwarding layers that do not reduce that knowledge.

Report maintainability findings against the affected module and interface, explain the caller or change cost, and distinguish a documented requirement breach from a design judgement. Assess depth through behavior and required knowledge, rather than implementation size or file count.

## Evidence and verification

Assess claims against the evidence that supports them. A recorded request, reported handoff, completed task and independently verified result establish different facts. Names, reports and completion statements should preserve those distinctions.

Reusing earlier validation requires evidence that its commands passed on the relevant content and that the environment, dependencies and fixtures remain compatible. Matching Git trees establishes content equality; reviewers must judge whether the earlier result applies to the current work.

## Lego version verification

Use the repository's pinned Lego version when researching or changing CLI flags, hooks, account storage or fixtures. Record the selected version, image digest or binary checksum, exact-version official source references, and observed `lego --version` output in the task's research or validation record. Build metadata describes the intended version; it does not prove which binary ran. Mark unavailable execution checks as unexecuted.

Include that record in the worker handoff. Before and after integration, compare the selected version with the image pin, build version metadata, cited source version and fixture expectations. Repeat this check at final review and after changes to those inputs or conflict resolution; another release's documentation cannot establish the pinned version's behavior.

When executable content or an external contract changes, repeat the affected version and behavior checks on the integration result. Reuse earlier execution evidence only under [Evidence and verification](#evidence-and-verification), recording its validated commit and any later differences. A version upgrade requires an explicit task decision and updated evidence.

## Agent dispatch and communication

Every dispatch specifies the parent thread ID, allowed collaborator IDs with their task scopes, and the return mechanism for progress, completion and unavailable messaging tools. List no collaborators when peer communication is unnecessary.

Before sending, verify the parent ID against the current session metadata's `parent_thread_id`; verify each allowed peer against the [session ledger](#session-ledger) and the coordinator's current assignment. The recipient must be the verified parent or an explicitly allowed collaborator. Session ancestry establishes identity, not current availability or permission to change another worker's scope.

If identity evidence is missing or conflicts with the dispatch, report the discrepancy through the specified return mechanism before sending peer messages. Use the specified fallback when a messaging tool is unavailable. A familiar ID from an earlier conversation is not a substitute for verified metadata. A send request or acknowledgement is not a completed handoff.

## Session ledger

Use the repository's Go tool to collect session evidence and check integration candidates:

```text
go run ./tools/agentops ledger -logs <session-log-directory> -session <root-session-id>
go run ./tools/agentops check-merge -repo <integration-worktree> -worktree <worker-worktree> -integration <integration-ref> -source <worker-ref>
```

Both commands emit JSON and leave session logs, Git refs and worktrees unchanged. `check-merge` exits nonzero when a prerequisite fails; inspect its report before continuing. Existing `go test ./...` and `go vet ./...` include this tool.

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
- Tree equality proves identical tracked content; validation reuse also requires [Evidence and verification](#evidence-and-verification).

These are snapshots of mutable refs and files. Recheck after any intervening change. The command neither merges nor deletes anything, and disables Git's optional index-refresh locks.

## Independent final reviews

Assess repository standards and specification requirements independently. Keep their findings attributable to their own sources so that conformity to one cannot conceal a gap in the other.

Use fresh reviewers in parallel against the same fixed baseline and reviewed commit:

- Standards: assess the documented rules in this file, label design heuristics separately and cite the source of each requirement.
- Spec: assess the originating specification; cite the requirement and the implementation or missing behavior.

The Standards review explicitly assesses codebase-design maintainability using [Module design](#module-design). Record concrete module/interface findings and their caller impact, or state that no material maintainability issue was found. Keep this assessment attributable to Standards; Spec completeness remains a separate result.

Preserve both reports with their baseline and reviewed commit, then record fixes and validation. A clean Standards review cannot substitute for a Spec review. Use the invoked implementation skill's worker and merger workflow when it applies.

## Recorded agentops verification

Synthetic JSONL tests cover descendant selection, handoff association, message exclusion, object-valued search arguments, close-request evidence, malformed records and duplicate identities. Temporary real Git repositories exercise fast-forward eligibility, ref/HEAD disagreement, dirty/staged/untracked work, divergent history, merged sources, unrelated stale worktree registrations and content comparisons; the tests verify that checking leaves integration HEAD unchanged.

The initial local snapshot produced 34 ledger records: the main thread and 33 descendants, with 32 distinct recorded close requests and no parse warnings. Those counts describe that snapshot, not current agent liveness or agents added afterward.

On Windows, `go test ./...`, `go vet ./...` and the tool's race tests passed. Independent reviews found one Standards naming concern and one Spec defect involving unrelated stale worktrees. Both were fixed; the stale-worktree regression failed before the fix, then the tool's tests, race tests and vet passed afterward. Linux runtime and Docker operations were not run.
