package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type mergeReport struct {
	IntegrationCommit                string `json:"integration_commit"`
	SourceCommit                     string `json:"source_commit"`
	SourceTree                       string `json:"source_tree"`
	IntegrationTree                  string `json:"integration_tree"`
	IntegrationClean                 bool   `json:"integration_clean"`
	SourceClean                      bool   `json:"source_clean"`
	IntegrationAtHEAD                bool   `json:"integration_at_head"`
	SourceAtHEAD                     bool   `json:"source_at_head"`
	CanFastForward                   bool   `json:"can_fast_forward"`
	AlreadyMerged                    bool   `json:"already_merged"`
	ValidatedCommit                  string `json:"validated_commit,omitempty"`
	SourceTreeMatchesValidation      bool   `json:"source_tree_matches_validation"`
	IntegrationTreeMatchesValidation bool   `json:"integration_tree_matches_validation"`
	Ready                            bool   `json:"ready"`
}

func gitOutput(ctx context.Context, directory string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"-C", directory}, arguments...)...)
	command.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("git %s failed: %w", arguments[0], err)
	}
	return strings.TrimSpace(string(output)), nil
}

func checkMerge(repository, worktree, integrationRef, sourceRef, validatedRef string) (mergeReport, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	report := mergeReport{}
	registered, err := gitOutput(ctx, repository, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return report, err
	}
	requestedPath, err := filepath.Abs(worktree)
	if err != nil {
		return report, err
	}
	requestedPath, err = filepath.EvalSymlinks(requestedPath)
	if err != nil {
		return report, err
	}
	found := false
	for _, field := range strings.Split(registered, "\x00") {
		if !strings.HasPrefix(field, "worktree ") {
			continue
		}
		actualPath, err := filepath.EvalSymlinks(filepath.FromSlash(strings.TrimPrefix(field, "worktree ")))
		if err == nil && actualPath == requestedPath {
			found = true
			break
		}
	}
	if !found {
		return report, fmt.Errorf("source path is not a registered worktree: %s", worktree)
	}
	resolve := func(ref string) (string, error) {
		return gitOutput(ctx, repository, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	}
	report.IntegrationCommit, err = resolve(integrationRef)
	if err != nil {
		return report, err
	}
	report.SourceCommit, err = resolve(sourceRef)
	if err != nil {
		return report, err
	}
	integrationHead, err := gitOutput(ctx, repository, "rev-parse", "HEAD")
	if err != nil {
		return report, err
	}
	sourceHead, err := gitOutput(ctx, worktree, "rev-parse", "HEAD")
	if err != nil {
		return report, err
	}
	report.IntegrationAtHEAD, report.SourceAtHEAD = integrationHead == report.IntegrationCommit, sourceHead == report.SourceCommit
	integrationStatus, err := gitOutput(ctx, repository, "status", "--porcelain=v1", "--untracked-files=all")
	if err != nil {
		return report, err
	}
	sourceStatus, err := gitOutput(ctx, worktree, "status", "--porcelain=v1", "--untracked-files=all")
	if err != nil {
		return report, err
	}
	report.IntegrationClean, report.SourceClean = integrationStatus == "", sourceStatus == ""
	isAncestor := func(ancestor, descendant string) (bool, error) {
		command := exec.CommandContext(ctx, "git", "-C", repository, "merge-base", "--is-ancestor", ancestor, descendant)
		command.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
		if err := command.Run(); err != nil {
			if exitError, ok := err.(*exec.ExitError); ok && exitError.ExitCode() == 1 {
				return false, nil
			}
			return false, err
		}
		return true, nil
	}
	report.CanFastForward, err = isAncestor(report.IntegrationCommit, report.SourceCommit)
	if err != nil {
		return report, err
	}
	report.AlreadyMerged, err = isAncestor(report.SourceCommit, report.IntegrationCommit)
	if err != nil {
		return report, err
	}
	report.SourceTree, err = gitOutput(ctx, repository, "rev-parse", report.SourceCommit+"^{tree}")
	if err != nil {
		return report, err
	}
	report.IntegrationTree, err = gitOutput(ctx, repository, "rev-parse", report.IntegrationCommit+"^{tree}")
	if err != nil {
		return report, err
	}
	if validatedRef != "" {
		report.ValidatedCommit, err = resolve(validatedRef)
		if err != nil {
			return report, err
		}
		validatedTree, err := gitOutput(ctx, repository, "rev-parse", report.ValidatedCommit+"^{tree}")
		if err != nil {
			return report, err
		}
		report.SourceTreeMatchesValidation = validatedTree == report.SourceTree
		report.IntegrationTreeMatchesValidation = validatedTree == report.IntegrationTree
	}
	report.Ready = report.IntegrationClean && report.SourceClean && report.IntegrationAtHEAD &&
		report.SourceAtHEAD && (report.CanFastForward || report.AlreadyMerged)
	return report, nil
}
