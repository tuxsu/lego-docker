package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string, output io.Writer) error {
	if len(arguments) == 0 {
		return errors.New("usage: agentops ledger|check-merge [flags]")
	}
	flags := flag.NewFlagSet(arguments[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var report any
	var checkFailed bool
	switch arguments[0] {
	case "ledger":
		logs := flags.String("logs", "", "directory containing session JSONL files")
		session := flags.String("session", "", "root session ID")
		receipts := flags.String("receipts", "", "optional JSON array of explicit handoff receipts")
		if err := flags.Parse(arguments[1:]); err != nil {
			return err
		}
		if *logs == "" || *session == "" || flags.NArg() != 0 {
			return errors.New("ledger requires -logs and -session, with no positional arguments")
		}
		ledger, err := buildLedger(*logs, *session, *receipts)
		if err != nil {
			return err
		}
		report = ledger
	case "check-merge":
		repository := flags.String("repo", ".", "integration worktree")
		worktree := flags.String("worktree", "", "registered source worktree")
		integration := flags.String("integration", "", "integration ref")
		source := flags.String("source", "", "source ref")
		validated := flags.String("validated", "", "commit with independently recorded successful checks")
		if err := flags.Parse(arguments[1:]); err != nil {
			return err
		}
		if *worktree == "" || *integration == "" || *source == "" || flags.NArg() != 0 {
			return errors.New("check-merge requires -worktree, -integration and -source")
		}
		merge, err := checkMerge(*repository, *worktree, *integration, *source, *validated)
		if err != nil {
			return err
		}
		report, checkFailed = merge, !merge.Ready
	default:
		return errors.New("unknown command: use ledger or check-merge")
	}
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		return err
	}
	if checkFailed {
		return errors.New("merge checks failed; inspect the JSON report")
	}
	return nil
}
