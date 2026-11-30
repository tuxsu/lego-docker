package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type handoff struct {
	AgentID        string   `json:"agent_id"`
	Task           string   `json:"task"`
	Worktree       string   `json:"worktree"`
	Commit         string   `json:"commit"`
	ValidationRefs []string `json:"validation_refs"`
}

type agentRecord struct {
	ID               string   `json:"id"`
	ParentID         string   `json:"parent_id,omitempty"`
	Name             string   `json:"name,omitempty"`
	Role             string   `json:"role,omitempty"`
	CWD              string   `json:"initial_cwd,omitempty"`
	InitialCommit    string   `json:"initial_commit,omitempty"`
	Log              string   `json:"log"`
	LastTaskEvent    string   `json:"last_task_event,omitempty"`
	LastTaskEventAt  string   `json:"last_task_event_at,omitempty"`
	CloseRequestedAt string   `json:"close_requested_at,omitempty"`
	Handoff          *handoff `json:"reported_handoff,omitempty"`
}

type ledgerReport struct {
	SchemaVersion int           `json:"schema_version"`
	SessionID     string        `json:"session_id"`
	GeneratedAt   string        `json:"generated_at"`
	Agents        []agentRecord `json:"agents"`
	Warnings      []string      `json:"warnings"`
}

type sessionEvent struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	Payload   json.RawMessage `json:"payload"`
}

func logScanner(file *os.File) *bufio.Scanner {
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	return scanner
}

func readHeader(path string) (agentRecord, error) {
	file, err := os.Open(path)
	if err != nil {
		return agentRecord{}, err
	}
	defer file.Close()
	scanner := logScanner(file)
	if !scanner.Scan() {
		return agentRecord{}, errors.Join(errors.New("missing session header"), scanner.Err())
	}
	var event sessionEvent
	if err := json.Unmarshal(scanner.Bytes(), &event); err != nil || event.Type != "session_meta" {
		return agentRecord{}, errors.New("invalid session header")
	}
	var metadata struct {
		ID       string `json:"id"`
		ParentID string `json:"parent_thread_id"`
		Name     string `json:"agent_nickname"`
		Role     string `json:"agent_role"`
		CWD      string `json:"cwd"`
		Git      struct {
			Commit string `json:"commit_hash"`
		} `json:"git"`
	}
	if err := json.Unmarshal(event.Payload, &metadata); err != nil || metadata.ID == "" {
		return agentRecord{}, errors.New("invalid session metadata")
	}
	return agentRecord{ID: metadata.ID, ParentID: metadata.ParentID, Name: metadata.Name,
		Role: metadata.Role, CWD: metadata.CWD, InitialCommit: metadata.Git.Commit, Log: path}, nil
}

func buildLedger(directory, rootID, receiptsPath string) (ledgerReport, error) {
	report := ledgerReport{SchemaVersion: 1, SessionID: rootID, GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Agents: []agentRecord{}, Warnings: []string{}}
	headers := map[string]agentRecord{}
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !strings.HasSuffix(entry.Name(), ".jsonl") {
			return nil
		}
		header, err := readHeader(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if _, exists := headers[header.ID]; exists {
			return fmt.Errorf("duplicate session ID %s", header.ID)
		}
		headers[header.ID] = header
		return nil
	})
	if err != nil {
		return report, err
	}
	if _, exists := headers[rootID]; !exists {
		return report, errors.New("root session not found")
	}
	selected := map[string]bool{rootID: true}
	for changed := true; changed; {
		changed = false
		for id, header := range headers {
			if !selected[id] && selected[header.ParentID] {
				selected[id], changed = true, true
			}
		}
	}
	closeRequests := map[string]string{}
	for id := range selected {
		record := headers[id]
		warning, err := readActivity(&record, closeRequests)
		if err != nil {
			return report, err
		}
		if warning != "" {
			report.Warnings = append(report.Warnings, warning)
		}
		record.Log, err = filepath.Rel(directory, record.Log)
		if err != nil {
			return report, err
		}
		headers[id] = record
	}
	receipts := map[string]*handoff{}
	if receiptsPath != "" {
		data, err := os.ReadFile(receiptsPath)
		if err != nil {
			return report, err
		}
		var entries []handoff
		if err := json.Unmarshal(data, &entries); err != nil {
			return report, errors.New("invalid handoff receipts JSON")
		}
		for _, receipt := range entries {
			if !selected[receipt.AgentID] || receipts[receipt.AgentID] != nil {
				return report, fmt.Errorf("unknown or duplicate receipt agent ID %s", receipt.AgentID)
			}
			receipts[receipt.AgentID] = &receipt
		}
	}
	for id := range selected {
		record := headers[id]
		record.CloseRequestedAt, record.Handoff = closeRequests[id], receipts[id]
		report.Agents = append(report.Agents, record)
	}
	sort.Slice(report.Agents, func(left, right int) bool { return report.Agents[left].ID < report.Agents[right].ID })
	sort.Strings(report.Warnings)
	return report, nil
}

func readActivity(record *agentRecord, closeRequests map[string]string) (string, error) {
	file, err := os.Open(record.Log)
	if err != nil {
		return "", err
	}
	defer file.Close()
	scanner := logScanner(file)
	line := 0
	for scanner.Scan() {
		line++
		var event sessionEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			if !scanner.Scan() && scanner.Err() == nil {
				return fmt.Sprintf("%s:%d: incomplete or malformed final record ignored", record.Log, line), nil
			}
			return "", fmt.Errorf("%s:%d: invalid JSON record", record.Log, line)
		}
		if event.Type != "event_msg" && event.Type != "response_item" {
			continue
		}
		var payload struct {
			Type      string          `json:"type"`
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return "", fmt.Errorf("%s:%d: invalid event payload", record.Log, line)
		}
		if event.Type == "event_msg" {
			switch payload.Type {
			case "task_started", "task_complete", "turn_aborted":
				record.LastTaskEvent, record.LastTaskEventAt = payload.Type, event.Timestamp
			}
		}
		if event.Type == "response_item" && payload.Type == "function_call" &&
			(payload.Name == "close_agent" || strings.HasSuffix(payload.Name, ".close_agent")) {
			var arguments struct {
				Target string `json:"target"`
			}
			var rawArguments string
			if err := json.Unmarshal(payload.Arguments, &rawArguments); err != nil {
				return "", fmt.Errorf("%s:%d: invalid close request arguments", record.Log, line)
			}
			if err := json.Unmarshal([]byte(rawArguments), &arguments); err != nil || arguments.Target == "" {
				return "", fmt.Errorf("%s:%d: invalid close request", record.Log, line)
			}
			if event.Timestamp > closeRequests[arguments.Target] {
				closeRequests[arguments.Target] = event.Timestamp
			}
		}
	}
	return "", scanner.Err()
}
