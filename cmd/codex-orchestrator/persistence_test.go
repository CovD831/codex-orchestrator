package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWriteJSONUsesReplaceableTargetWithoutTempLeak(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "state", "ledger.json")
	if err := writeJSON(target, map[string]any{"version": 1, "status": "ok"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("expected valid json, got %q: %v", string(data), err)
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(target), ".ledger.json.tmp-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected no temporary files, got %#v", matches)
	}
	if _, err := os.Stat(target + ".lock"); !os.IsNotExist(err) {
		t.Fatalf("expected persistence lock to be released, got %v", err)
	}
	if err := writeJSON(target, map[string]any{"version": 2, "status": "updated"}); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(updated), `"version": 2`) {
		t.Fatalf("expected replaced json, got %s", string(updated))
	}
}

func TestSaveLedgerRejectsStaleWriterWithoutOverwritingNewerState(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "ledger.json")
	initial := Ledger{Version: 1, Tasks: []Task{}}
	if err := writeJSON(target, initial); err != nil {
		t.Fatal(err)
	}

	first, err := loadLedger(target)
	if err != nil {
		t.Fatal(err)
	}
	second, err := loadLedger(target)
	if err != nil {
		t.Fatal(err)
	}
	first.DispatchMode = "drain"
	second.DispatchNote = "stale writer"
	if err := saveLedger(target, &first); err != nil {
		t.Fatalf("first writer should commit: %v", err)
	}
	if err := saveLedger(target, &second); err == nil || !strings.Contains(err.Error(), "changed since it was loaded") {
		t.Fatalf("expected stale writer conflict, got %v", err)
	}

	stored, err := loadLedger(target)
	if err != nil {
		t.Fatal(err)
	}
	if stored.DispatchMode != "drain" || stored.DispatchNote != "" {
		t.Fatalf("stale writer overwrote newer state: %#v", stored)
	}

	retry, err := loadLedger(target)
	if err != nil {
		t.Fatal(err)
	}
	retry.DispatchNote = "fresh retry"
	if err := saveLedger(target, &retry); err != nil {
		t.Fatalf("fresh retry should commit: %v", err)
	}
	stored, err = loadLedger(target)
	if err != nil {
		t.Fatal(err)
	}
	if stored.DispatchMode != "drain" || stored.DispatchNote != "fresh retry" {
		t.Fatalf("expected newer state plus fresh retry, got %#v", stored)
	}
}

func TestSaveLedgerRequiresLoadedSnapshot(t *testing.T) {
	target := filepath.Join(t.TempDir(), "ledger.json")
	if err := writeJSON(target, Ledger{Version: 1, Tasks: []Task{}}); err != nil {
		t.Fatal(err)
	}
	if err := saveLedger(target, &Ledger{Version: 1, Tasks: []Task{}}); err == nil || !strings.Contains(err.Error(), "loaded before saving") {
		t.Fatalf("expected unloaded ledger save to be rejected, got %v", err)
	}
}

func TestSaveLedgerPreservesUnknownFieldsAndRejectsRawStaleWriter(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "ledger.json")
	initial := map[string]any{
		"version":        1,
		"projectRoot":    root,
		"defaultBranch":  "main",
		"remote":         "origin",
		"pushPolicy":     "manual",
		"maxConcurrency": 2,
		"createdAt":      "created",
		"updatedAt":      "created",
		"tasks": []map[string]any{{
			"id":         "KNOWN",
			"status":     "active",
			"baseCommit": "known-base",
			"futureTaskField": map[string]any{
				"nested": "keep",
			},
		}},
		"futureField": map[string]any{
			"nested": "keep",
		},
	}
	if err := writeJSON(target, initial); err != nil {
		t.Fatal(err)
	}

	stale, err := loadLedger(target)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := loadLedger(target)
	if err != nil {
		t.Fatal(err)
	}
	fresh.Tasks[0].BaseCommit = ""
	fresh.DispatchMode = "drain"
	if err := saveLedger(target, &fresh); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	var preserved map[string]json.RawMessage
	if err := json.Unmarshal(data, &preserved); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(preserved["futureField"]), `"nested": "keep"`) {
		t.Fatalf("expected unknown top-level field to survive save, got %s", string(data))
	}
	var preservedTasks []map[string]json.RawMessage
	if err := json.Unmarshal(preserved["tasks"], &preservedTasks); err != nil {
		t.Fatal(err)
	}
	if len(preservedTasks) != 1 || !strings.Contains(string(preservedTasks[0]["futureTaskField"]), `"nested": "keep"`) {
		t.Fatalf("expected unknown nested field to survive save, got %s", string(data))
	}
	if _, ok := preservedTasks[0]["baseCommit"]; ok {
		t.Fatalf("expected known baseCommit field to remain intentionally cleared, got %s", string(data))
	}

	var external map[string]json.RawMessage
	if err := json.Unmarshal(data, &external); err != nil {
		t.Fatal(err)
	}
	external["futureField"] = json.RawMessage(`{"nested":"changed"}`)
	if err := writeJSON(target, external); err != nil {
		t.Fatal(err)
	}
	stale.DispatchNote = "must not overwrite external unknown-field update"
	if err := saveLedger(target, &stale); err == nil || !strings.Contains(err.Error(), "changed since it was loaded") {
		t.Fatalf("expected raw stale-writer conflict, got %v", err)
	}

	data, err = os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	var after map[string]json.RawMessage
	if err := json.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	var futureField map[string]string
	if err := json.Unmarshal(after["futureField"], &futureField); err != nil {
		t.Fatal(err)
	}
	if futureField["nested"] != "changed" {
		t.Fatalf("stale save rewrote the external unknown field: %s", string(data))
	}
	if _, ok := after["dispatchNote"]; ok {
		t.Fatalf("stale save unexpectedly wrote known state after conflict: %s", string(data))
	}
}

func TestLedgerWriterHelperProcess(t *testing.T) {
	if os.Getenv("CODEX_LEDGER_HELPER") != "1" {
		return
	}
	ledgerPath := os.Getenv("CODEX_LEDGER_PATH")
	id := os.Getenv("CODEX_LEDGER_ID")
	readyPath := filepath.Join(os.Getenv("CODEX_LEDGER_READY_DIR"), id)
	if ledgerPath == "" || id == "" {
		t.Fatal("helper process requires ledger path and id")
	}
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	ledger.DispatchNote = id
	if err := os.WriteFile(readyPath, []byte("ready\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	startPath := os.Getenv("CODEX_LEDGER_START_PATH")
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(startPath); err == nil {
			break
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if !time.Now().Before(deadline) {
			t.Fatal("timed out waiting for concurrent writer start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	result := "success"
	if err := saveLedger(ledgerPath, &ledger); err != nil {
		if !strings.Contains(err.Error(), "changed since it was loaded") {
			t.Fatal(err)
		}
		result = "conflict"
	}
	if err := os.WriteFile(os.Getenv("CODEX_LEDGER_RESULT_PATH"), []byte(result+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLedgerWritersAreSafeAcrossProcesses(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "ledger.json")
	if err := writeJSON(target, Ledger{Version: 1, Tasks: []Task{}}); err != nil {
		t.Fatal(err)
	}
	readyDir := filepath.Join(root, "ready")
	resultDir := filepath.Join(root, "results")
	if err := os.MkdirAll(readyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(resultDir, 0o755); err != nil {
		t.Fatal(err)
	}
	startPath := filepath.Join(root, "start")
	const count = 6
	commands := make([]*exec.Cmd, 0, count)
	for i := 0; i < count; i++ {
		id := "writer-" + strconv.Itoa(i)
		cmd := exec.Command(os.Args[0], "-test.run=^TestLedgerWriterHelperProcess$")
		cmd.Env = append(os.Environ(),
			"CODEX_LEDGER_HELPER=1",
			"CODEX_LEDGER_PATH="+target,
			"CODEX_LEDGER_ID="+id,
			"CODEX_LEDGER_READY_DIR="+readyDir,
			"CODEX_LEDGER_START_PATH="+startPath,
			"CODEX_LEDGER_RESULT_PATH="+filepath.Join(resultDir, id),
		)
		commands = append(commands, cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
	}
	readyDeadline := time.Now().Add(10 * time.Second)
	for {
		entries, err := os.ReadDir(readyDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) == count {
			break
		}
		if !time.Now().Before(readyDeadline) {
			t.Fatalf("timed out waiting for writers to load ledger; ready=%d", len(entries))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := os.WriteFile(startPath, []byte("start\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range commands {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("concurrent writer failed: %v", err)
		}
	}

	successes := 0
	conflicts := 0
	for i := 0; i < count; i++ {
		id := "writer-" + strconv.Itoa(i)
		data, err := os.ReadFile(filepath.Join(resultDir, id))
		if err != nil {
			t.Fatal(err)
		}
		switch strings.TrimSpace(string(data)) {
		case "success":
			successes++
		case "conflict":
			conflicts++
		default:
			t.Fatalf("unexpected writer result for %s: %q", id, string(data))
		}
	}
	if successes != 1 || conflicts != count-1 {
		t.Fatalf("expected one winner and %d conflicts, got successes=%d conflicts=%d", count-1, successes, conflicts)
	}
	stored, err := loadLedger(target)
	if err != nil {
		t.Fatal(err)
	}
	if stored.DispatchNote == "" {
		t.Fatalf("expected one writer's state to be durable: %#v", stored)
	}
}

func TestPersistenceLockTimeoutAndStaleLockAreExplicit(t *testing.T) {
	target := filepath.Join(t.TempDir(), "ledger.json")
	held, err := acquirePersistenceLock(target, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquirePersistenceLock(target, 15*time.Millisecond); err == nil || !strings.Contains(err.Error(), "timed out waiting") {
		t.Fatalf("expected lock timeout, got %v", err)
	}
	if err := held.release(); err != nil {
		t.Fatal(err)
	}

	lockPath := target + ".lock"
	if err := os.WriteFile(lockPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * persistenceLockStaleAfter)
	if err := os.Chtimes(lockPath, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := acquirePersistenceLock(target, time.Second); err == nil || !strings.Contains(err.Error(), "stale persistence lock") {
		t.Fatalf("expected stale lock error, got %v", err)
	}
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
}

func TestAppendEventSerializesConcurrentWriters(t *testing.T) {
	target := filepath.Join(t.TempDir(), "events.jsonl")
	const count = 24
	var wg sync.WaitGroup
	errCh := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			errCh <- appendEvent(target, map[string]any{"id": id, "type": "test"})
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}

	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != count {
		t.Fatalf("expected %d durable event lines, got %d: %q", count, len(lines), string(data))
	}
	seen := map[int]bool{}
	for _, line := range lines {
		var event struct {
			ID int `json:"id"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("expected one valid JSON object per line, got %q: %v", line, err)
		}
		seen[event.ID] = true
	}
	if len(seen) != count {
		t.Fatalf("expected every concurrent event once, got %#v", seen)
	}
}

func TestInitCanWriteStarterTemplates(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project, "--write-templates"}); err != nil {
		t.Fatal(err)
	}
	templateNames := []string{
		"orchestration-policy.md",
		"package-plan.md",
		"project-map.md",
		"thread-map.md",
		"pulse-threads.md",
		"concepts.md",
		"inbox.md",
		filepath.Join("packages", "example-package", "spec.md"),
		filepath.Join("packages", "example-package", "evaluation.md"),
	}
	for _, name := range templateNames {
		path := filepath.Join(project, ".codex-orchestrator", name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("expected starter template %s: %v", name, err)
		}
		if !strings.Contains(string(data), "codex-orchestrator") && name == "orchestration-policy.md" {
			t.Fatalf("expected policy template to name codex-orchestrator, got:\n%s", string(data))
		}
		if name == "thread-map.md" && !strings.Contains(string(data), "Router") {
			t.Fatalf("expected thread map template to include Router role, got:\n%s", string(data))
		}
		if name == "pulse-threads.md" && !strings.Contains(string(data), "Project Pulse") {
			t.Fatalf("expected pulse template to include Project Pulse, got:\n%s", string(data))
		}
		if name == "concepts.md" && !strings.Contains(string(data), "Historical Pitfalls") {
			t.Fatalf("expected concepts template to include Historical Pitfalls, got:\n%s", string(data))
		}
		if name == "inbox.md" && !strings.Contains(string(data), "Intake") {
			t.Fatalf("expected inbox template to include Intake, got:\n%s", string(data))
		}
		if name == filepath.Join("packages", "example-package", "spec.md") && !strings.Contains(string(data), "## Evaluation matrix") {
			t.Fatalf("expected package spec template to include evaluation matrix, got:\n%s", string(data))
		}
		if name == filepath.Join("packages", "example-package", "evaluation.md") && !strings.Contains(string(data), "task-commit-state") {
			t.Fatalf("expected package evaluation template to include task-commit-state, got:\n%s", string(data))
		}
	}
	policy := filepath.Join(project, ".codex-orchestrator", "orchestration-policy.md")
	if err := os.WriteFile(policy, []byte("custom\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	created, skipped, err := writeStarterTemplates(project, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 0 || len(skipped) != len(templateNames) {
		t.Fatalf("expected all templates skipped, got created=%#v skipped=%#v", created, skipped)
	}
	data, err := os.ReadFile(policy)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "custom\n" {
		t.Fatalf("expected template not to overwrite without force, got:\n%s", string(data))
	}
}
