package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeLog(t *testing.T, directory, filename, id, parent, name string, events ...any) {
	t.Helper()
	header := map[string]any{
		"type": "session_meta",
		"payload": map[string]any{
			"id": id, "parent_thread_id": parent, "agent_nickname": name,
			"agent_role": "worker", "cwd": "/workspace", "git": map[string]string{"commit_hash": "initial"},
		},
	}
	var buffer bytes.Buffer
	for _, event := range append([]any{header}, events...) {
		if err := json.NewEncoder(&buffer).Encode(event); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(directory, filename), buffer.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLedgerSelectsDescendantsAndRecordsEvidence(t *testing.T) {
	directory := t.TempDir()
	writeLog(t, directory, "root.jsonl", "root", "", "",
		map[string]any{"type": "response_item", "payload": map[string]any{
			"type": "tool_search_call", "arguments": map[string]any{"query": "PRIVATE"}}},
		map[string]any{"type": "response_item", "timestamp": "2026-11-30T12:00:00Z",
			"payload": map[string]any{"type": "function_call", "name": "close_agent", "arguments": `{"target":"child"}`}},
		map[string]any{"type": "response_item", "payload": map[string]any{
			"type": "message", "role": "assistant", "content": []any{map[string]string{"text": strings.Repeat("PRIVATE", 20000)}}}},
	)
	writeLog(t, directory, "child.jsonl", "child", "root", "Builder",
		map[string]any{"type": "event_msg", "timestamp": "2026-11-30T11:59:00Z",
			"payload": map[string]string{"type": "task_complete"}},
	)
	writeLog(t, directory, "grandchild.jsonl", "grandchild", "child", "Reviewer")
	writeLog(t, directory, "other.jsonl", "other", "", "Unrelated")
	receipts := filepath.Join(directory, "receipts.json")
	if err := os.WriteFile(receipts, []byte(`[{"agent_id":"child","task":"01 config","worktree":"/worktrees/01","commit":"abc123","validation_refs":["issues/01.md#answer"]}]`), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := buildLedger(directory, "root", receipts)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Agents) != 3 {
		t.Fatalf("want main and two descendants, got %#v", report.Agents)
	}
	for _, agent := range report.Agents {
		if agent.ID == "other" {
			t.Fatal("unrelated session included")
		}
		if agent.ID == "child" && (agent.Name != "Builder" || agent.LastTaskEvent != "task_complete" ||
			agent.CloseRequestedAt != "2026-11-30T12:00:00Z" || agent.Handoff == nil || agent.Handoff.Commit != "abc123") {
			t.Fatalf("lost evidence: %#v", agent)
		}
	}
	encoded, err := json.Marshal(report)
	if err != nil || bytes.Contains(encoded, []byte("PRIVATE")) {
		t.Fatal("ledger must not export message bodies")
	}
}

func TestLedgerRejectsAmbiguousOrMissingEvidence(t *testing.T) {
	for _, scenario := range []string{"missing-root", "duplicate-id", "unknown-receipt", "broken-middle"} {
		t.Run(scenario, func(t *testing.T) {
			directory := t.TempDir()
			writeLog(t, directory, "root.jsonl", "root", "", "")
			receipts := ""
			switch scenario {
			case "missing-root":
				if _, err := buildLedger(directory, "absent", ""); err == nil {
					t.Fatal("missing root accepted")
				}
				return
			case "duplicate-id":
				writeLog(t, directory, "copy.jsonl", "root", "", "")
			case "unknown-receipt":
				receipts = filepath.Join(directory, "receipts.json")
				if err := os.WriteFile(receipts, []byte(`[{"agent_id":"absent"}]`), 0600); err != nil {
					t.Fatal(err)
				}
			case "broken-middle":
				file, err := os.OpenFile(filepath.Join(directory, "root.jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				_, writeErr := file.WriteString("broken\n{\"type\":\"event_msg\"}\n")
				closeErr := file.Close()
				if writeErr != nil || closeErr != nil {
					t.Fatal(writeErr, closeErr)
				}
			}
			if _, err := buildLedger(directory, "root", receipts); err == nil {
				t.Fatal("ambiguous evidence accepted")
			}
		})
	}
}

func TestLedgerWarnsAboutIncompleteTail(t *testing.T) {
	directory := t.TempDir()
	writeLog(t, directory, "root.jsonl", "root", "", "")
	file, err := os.OpenFile(filepath.Join(directory, "root.jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := file.WriteString(`{"type":`)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatal(writeErr, closeErr)
	}
	report, err := buildLedger(directory, "root", "")
	if err != nil || len(report.Warnings) != 1 {
		t.Fatalf("want explicit partial-log warning, got %#v, %v", report.Warnings, err)
	}
}

func gitTest(t *testing.T, directory string, arguments ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", directory}, arguments...)...)
	command.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Agent Ops Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Agent Ops Test", "GIT_COMMITTER_EMAIL=test@example.invalid", "GIT_CONFIG_NOSYSTEM=1")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", arguments, err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestMergeChecksUseRealGitWithoutChangingIt(t *testing.T) {
	repository := t.TempDir()
	gitTest(t, repository, "init", "-b", "integration")
	gitTest(t, repository, "config", "core.autocrlf", "false")
	gitTest(t, repository, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repository, "file.txt"), []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repository, "add", ".")
	gitTest(t, repository, "commit", "-m", "base")
	base := gitTest(t, repository, "rev-parse", "HEAD")
	worktree := filepath.Join(t.TempDir(), "worker with spaces")
	gitTest(t, repository, "worktree", "add", "-b", "ticket", worktree)
	if err := os.WriteFile(filepath.Join(worktree, "file.txt"), []byte("feature\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, worktree, "commit", "-am", "feature")
	source := gitTest(t, worktree, "rev-parse", "HEAD")
	staleWorktree := filepath.Join(t.TempDir(), "missing worker")
	gitTest(t, repository, "worktree", "add", "--detach", "--no-checkout", staleWorktree)
	if err := os.Remove(filepath.Join(staleWorktree, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(staleWorktree); err != nil {
		t.Fatal(err)
	}

	report, err := checkMerge(repository, worktree, "integration", "ticket", source)
	if err != nil || !report.Ready || !report.CanFastForward || !report.SourceTreeMatchesValidation {
		t.Fatalf("clean fast-forward rejected: %#v, %v", report, err)
	}
	if gitTest(t, repository, "rev-parse", "HEAD") != base {
		t.Fatal("checker changed integration HEAD")
	}
	if report.IntegrationTreeMatchesValidation {
		t.Fatal("source validation attributed to different integration content")
	}
	report, err = checkMerge(repository, worktree, "ticket", "integration", "")
	if err != nil || report.Ready || report.IntegrationAtHEAD || report.SourceAtHEAD {
		t.Fatalf("refs inconsistent with worktree HEAD accepted: %#v, %v", report, err)
	}
	if err := os.WriteFile(filepath.Join(repository, "local.txt"), []byte("keep integration data"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err = checkMerge(repository, worktree, "integration", "ticket", "")
	if err != nil || report.Ready || report.IntegrationClean {
		t.Fatalf("dirty integration accepted: %#v, %v", report, err)
	}
	if err := os.Remove(filepath.Join(repository, "local.txt")); err != nil {
		t.Fatal(err)
	}
	report, err = checkMerge(repository, worktree, "integration", "ticket", base)
	if err != nil || report.SourceTreeMatchesValidation {
		t.Fatalf("different content qualified for validation reuse: %#v, %v", report, err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "untracked.txt"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err = checkMerge(repository, worktree, "integration", "ticket", "")
	if err != nil || report.Ready || report.SourceClean {
		t.Fatalf("untracked work accepted: %#v, %v", report, err)
	}
	gitTest(t, worktree, "add", ".")
	report, err = checkMerge(repository, worktree, "integration", "ticket", "")
	if err != nil || report.Ready {
		t.Fatalf("staged work accepted: %#v, %v", report, err)
	}
	gitTest(t, worktree, "commit", "-m", "keep worker data")
	gitTest(t, repository, "commit", "--allow-empty", "-m", "integration moved")
	report, err = checkMerge(repository, worktree, "integration", "ticket", "")
	if err != nil || report.Ready {
		t.Fatalf("divergent history accepted: %#v, %v", report, err)
	}
	gitTest(t, worktree, "merge", "--no-edit", "integration")
	gitTest(t, repository, "merge", "--ff-only", "ticket")
	merged := gitTest(t, repository, "rev-parse", "HEAD")
	report, err = checkMerge(repository, worktree, "integration", "ticket", merged)
	if err != nil || !report.Ready || !report.AlreadyMerged || !report.IntegrationTreeMatchesValidation {
		t.Fatalf("merged worker rejected: %#v, %v", report, err)
	}
	if _, err := checkMerge(repository, worktree, "integration", "missing-ref", ""); err == nil {
		t.Fatal("missing ref accepted")
	}
	if _, err := checkMerge(repository, t.TempDir(), "integration", "ticket", ""); err == nil {
		t.Fatal("unregistered worktree accepted")
	}
}

func TestCommandReportsFailures(t *testing.T) {
	for _, arguments := range [][]string{{}, {"unknown"}, {"ledger"}, {"check-merge"}} {
		if err := run(arguments, &bytes.Buffer{}); err == nil {
			t.Fatalf("invalid invocation accepted: %v", arguments)
		}
	}
}
