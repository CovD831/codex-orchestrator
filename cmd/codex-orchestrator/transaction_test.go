package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readTransactionTestEvents(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	events := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("invalid event line %q: %v", line, err)
		}
		events = append(events, event)
	}
	return events
}

func TestCommitLedgerAndEventsRecoversAtEveryCommitPhase(t *testing.T) {
	phases := []string{"after-manifest", "after-ledger", "after-events"}
	for _, phase := range phases {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			ledgerPath := filepath.Join(root, "ledger.json")
			eventsPath := filepath.Join(root, "events.jsonl")
			initial := Ledger{Version: 1, Tasks: []Task{}}
			if err := writeJSON(ledgerPath, initial); err != nil {
				t.Fatal(err)
			}
			if err := appendEvent(eventsPath, map[string]any{"type": "init"}); err != nil {
				t.Fatal(err)
			}
			ledger, err := loadLedger(ledgerPath)
			if err != nil {
				t.Fatal(err)
			}
			ledger.DispatchMode = "drain"
			persistenceTransactionFailpoint = func(stage string) error {
				if stage == phase {
					return errors.New("injected transaction failure")
				}
				return nil
			}
			t.Cleanup(func() { persistenceTransactionFailpoint = nil })
			event := map[string]any{"type": "run-mode", "status": "drain"}
			if err := commitLedgerAndEvents(ledgerPath, eventsPath, &ledger, []map[string]any{event}); err == nil || !strings.Contains(err.Error(), "injected transaction failure") {
				t.Fatalf("expected injected failure, got %v", err)
			}

			recovered, err := loadLedger(ledgerPath)
			if err != nil {
				t.Fatal(err)
			}
			events := readTransactionTestEvents(t, eventsPath)
			if _, err := os.Stat(ledgerPath + ".txn.json"); !os.IsNotExist(err) {
				t.Fatalf("expected transaction manifest cleanup, got %v", err)
			}
			if phase == "after-manifest" {
				if recovered.DispatchMode != "" || len(events) != 1 {
					t.Fatalf("expected pre-commit state after manifest failure, ledger=%#v events=%#v", recovered, events)
				}
			} else {
				if recovered.DispatchMode != "drain" || len(events) != 2 {
					t.Fatalf("expected recovered commit, ledger=%#v events=%#v", recovered, events)
				}
			}
		})
	}
}

func TestCommitLedgerAndEventsRepairsPartialEventAfterLedgerCommit(t *testing.T) {
	root := t.TempDir()
	ledgerPath := filepath.Join(root, "ledger.json")
	eventsPath := filepath.Join(root, "events.jsonl")
	if err := writeJSON(ledgerPath, Ledger{Version: 1, Tasks: []Task{}}); err != nil {
		t.Fatal(err)
	}
	if err := appendEvent(eventsPath, map[string]any{"type": "init"}); err != nil {
		t.Fatal(err)
	}
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	ledger.DispatchMode = "paused"
	persistenceTransactionFailpoint = func(stage string) error {
		if stage == "after-ledger" {
			return errors.New("injected transaction failure")
		}
		return nil
	}
	if err := commitLedgerAndEvents(ledgerPath, eventsPath, &ledger, []map[string]any{{"type": "run-mode", "status": "paused"}}); err == nil {
		t.Fatal("expected injected failure")
	}
	persistenceTransactionFailpoint = nil
	manifest, err := readPersistenceTransactionManifest(ledgerPath)
	if err != nil || manifest == nil {
		t.Fatalf("expected pending transaction manifest, manifest=%#v err=%v", manifest, err)
	}
	partial := manifest.EventsData[:len(manifest.EventsData)/2]
	data, err := os.ReadFile(eventsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(eventsPath, append(data, partial...), 0o644); err != nil {
		t.Fatal(err)
	}

	recovered, err := loadLedger(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.DispatchMode != "paused" {
		t.Fatalf("expected ledger commit to survive recovery, got %#v", recovered)
	}
	if events := readTransactionTestEvents(t, eventsPath); len(events) != 2 || events[1]["status"] != "paused" {
		t.Fatalf("expected one repaired event, got %#v", events)
	}
	if _, err := os.Stat(ledgerPath + ".txn.json"); !os.IsNotExist(err) {
		t.Fatalf("expected transaction manifest cleanup, got %v", err)
	}
}
