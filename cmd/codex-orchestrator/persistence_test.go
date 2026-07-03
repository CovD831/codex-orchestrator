package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
