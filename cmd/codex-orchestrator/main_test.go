package main

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func createRepo(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, path, "init", "-q")
	git(t, path, "config", "user.email", "test@example.com")
	git(t, path, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(path, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, path, "add", "README.md")
	git(t, path, "commit", "-q", "-m", "base")
	return path
}

func git(t *testing.T, cwd string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func gitOutputForTest(t *testing.T, cwd string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func captureStdout(t *testing.T, fn func() error) string {
	t.Helper()
	old := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	runErr := fn()
	os.Stdout = old
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	data, readErr := io.ReadAll(reader)
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Fatal(runErr)
	}
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(data)
}

func withFakeGH(t *testing.T, output string) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "gh"
	if runtime.GOOS == "windows" {
		name = "gh.bat"
	}
	path := filepath.Join(bin, name)
	var script string
	if runtime.GOOS == "windows" {
		script = "@echo off\r\necho " + output + "\r\n"
	} else {
		script = "#!/bin/sh\ncat <<'JSON'\n" + output + "\nJSON\n"
	}
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func fakeReleaseViewJSON(tag string, prerelease bool, assets []string) string {
	release := githubReleaseView{
		TagName:         tag,
		IsPrerelease:    prerelease,
		IsDraft:         false,
		URL:             "https://github.com/example/codex-orchestrator/releases/tag/" + tag,
		TargetCommitish: "main",
		Assets:          make([]githubReleaseAsset, 0, len(assets)),
	}
	for _, asset := range assets {
		release.Assets = append(release.Assets, githubReleaseAsset{Name: asset})
	}
	data, err := json.Marshal(release)
	if err != nil {
		panic(err)
	}
	return string(data)
}

func createDocsDriftFixture(t *testing.T, root string, readmeRoutineMentions []string) string {
	t.Helper()
	project := filepath.Join(root, "repo")
	for _, dir := range []string{
		filepath.Join(project, "cmd", "codex-orchestrator"),
		filepath.Join(project, "docs", "routines"),
		filepath.Join(project, "routines"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	source := `package main

func cmdRunRoutine(args []string) error {
	switch args[0] {
	case "pr-reviewer":
		return nil
	case "docs-drift-checker":
		return nil
	default:
		return nil
	}
}
`
	if err := os.WriteFile(filepath.Join(project, "cmd", "codex-orchestrator", "main.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"pr-reviewer", "docs-drift-checker"} {
		data, err := json.Marshal(RoutineSpec{ID: id})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(project, "routines", id+".json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	allMentions := "pr-reviewer docs-drift-checker"
	docs := map[string]string{
		"README.md":       strings.Join(readmeRoutineMentions, " "),
		"README.zh-CN.md": allMentions,
		"SKILL.md":        allMentions,
		filepath.Join("docs", "routines", "README.md"): strings.Join(readmeRoutineMentions, " "),
		filepath.Join("docs", "v2-usage.md"):           allMentions,
		filepath.Join("docs", "roadmap.md"):            allMentions,
	}
	for path, text := range docs {
		if err := os.WriteFile(filepath.Join(project, path), []byte(text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return project
}

func createRoadmapNextTaskFixture(t *testing.T, root string, withLedger bool) (string, string) {
	t.Helper()
	project := createRepo(t, filepath.Join(root, "repo"))
	for _, dir := range []string{
		filepath.Join(project, "cmd", "codex-orchestrator"),
		filepath.Join(project, "docs"),
		filepath.Join(project, "routines"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	source := `package main

func cmdRunRoutine(args []string) error {
	switch args[0] {
	case "stale-task-rescuer":
		return nil
	case "pr-reviewer":
		return nil
	case "ci-fixer":
		return nil
	case "release-verifier":
		return nil
	case "docs-drift-checker":
		return nil
	case "evidence-label-auditor":
		return nil
	case "roadmap-next-task-suggester":
		return nil
	default:
		return nil
	}
}
`
	if err := os.WriteFile(filepath.Join(project, "cmd", "codex-orchestrator", "main.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{
		"stale-task-rescuer",
		"pr-reviewer",
		"ci-fixer",
		"release-verifier",
		"docs-drift-checker",
		"evidence-label-auditor",
		"roadmap-next-task-suggester",
	} {
		data, err := json.Marshal(RoutineSpec{ID: id})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(project, "routines", id+".json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	roadmap := `# roadmap

## v2.5：Verification routine foundation

剩余：

- per-routine runtime budget / review budget 与 heartbeat 更深集成。

## v3：Routine library

候选 routine：

- stale task rescuer；
- PR reviewer；
- CI fixer；
- docs drift checker；
- rebase helper；
- release verifier；
- evidence label auditor deeper policy/eval variants；
- roadmap next-task suggester。
`
	if err := os.WriteFile(filepath.Join(project, "docs", "roadmap.md"), []byte(roadmap), 0o644); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if !withLedger {
		return project, ""
	}
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "REBASE-HELPER",
		"--title", "rebase helper",
		"--worktree", filepath.Join(root, "missing-rebase"),
		"--branch", "codex/rebase-helper",
		"--base-commit", gitOutputForTest(t, project, "rev-parse", "HEAD"),
	}); err != nil {
		t.Fatal(err)
	}
	return project, ledger
}

func createBudgetPolicyFixture(t *testing.T, root string) (string, string, string) {
	t.Helper()
	project := filepath.Join(root, "repo")
	for _, dir := range []string{
		filepath.Join(project, "docs", "routines"),
		filepath.Join(project, "routines"),
		filepath.Join(project, defaultStateDir),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	docs := map[string]string{
		filepath.Join("docs", "roadmap.md"):            "budget-policy-report remains review-only and must not dispatch enforcement, kill workers, merge, push, or cleanup worktrees.\n",
		filepath.Join("docs", "routines", "README.md"): "run-routine budget-policy-report is review-only. It reports local/static budget metadata and must not kill workers or make dispatch eligibility decisions.\n",
		filepath.Join("docs", "v2-usage.md"):           "budget-policy-report\n",
	}
	for path, text := range docs {
		if err := os.WriteFile(filepath.Join(project, path), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	specs := []RoutineSpec{
		{
			ID:                  "budgeted",
			MaxRuntimeMinutes:   10,
			ReviewBudgetMinutes: 5,
		},
		{
			ID: "missing-budget",
		},
	}
	for _, spec := range specs {
		data, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(project, "routines", spec.ID+".json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ledger := Ledger{
		Version:     1,
		ProjectRoot: project,
		Tasks: []Task{{
			ID:     "TASK-1",
			Status: "completed-unreviewed",
			Budget: &BudgetMetadata{
				MaxRuntimeMinutes:   10,
				ReviewBudgetMinutes: 5,
			},
			History: []map[string]string{{
				"type": "record-task",
			}},
		}},
	}
	ledgerPath := filepath.Join(project, defaultLedger)
	if err := writeJSON(ledgerPath, ledger); err != nil {
		t.Fatal(err)
	}
	heartbeat := ObserveSummary{
		BudgetSummary: BudgetSummary{
			TasksWithBudget:           1,
			TasksMissingBudget:        0,
			RoutineSpecsWithBudget:    1,
			RoutineSpecsMissingBudget: 1,
		},
		BudgetPressure: BudgetPressureSummary{
			EvidenceLabel:              "local/static",
			Warnings:                   []string{"Task TASK-1 runtime budget near limit: 8m elapsed of 10m."},
			TasksWithUnknownReviewTime: 1,
		},
	}
	heartbeatPath := filepath.Join(project, defaultStateDir, "heartbeat-report.json")
	if err := writeJSON(heartbeatPath, heartbeat); err != nil {
		t.Fatal(err)
	}
	return project, ledgerPath, heartbeatPath
}

func createEvidenceAuditFixture(t *testing.T, root string) string {
	t.Helper()
	project := filepath.Join(root, "repo")
	for _, dir := range []string{
		filepath.Join(project, "docs", "routines"),
		filepath.Join(project, "routines"),
		filepath.Join(project, "examples", "routine-reports"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	docs := map[string]string{
		"README.md":       "Local checks stay local. Do not claim direct runtime proof from static checks.",
		"README.zh-CN.md": "本地检查只作为本地证据，不要升级为直接证明。",
		"SKILL.md":        "Keep direct, proxy, local, and blocked evidence labels separate.",
		filepath.Join("docs", "routines", "README.md"): "Routine reports include direct, proxy, local, and blocked evidence buckets.",
		filepath.Join("docs", "roadmap.md"):            "The evidence-label-auditor is documented as a local/static routine.",
	}
	for path, text := range docs {
		if err := os.WriteFile(filepath.Join(project, path), []byte(text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeEvidenceAuditRoutineSpec(t, project, "docs-drift-checker", "Reserved for future doc-render or user-facing publication proof; the MVP does not emit direct proof.")
	writeEvidenceAuditRoutineSpec(t, project, "api-proof", "Approved target API was called and returned the expected behavior.")
	report := RoutineRunReport{
		RoutineID: "docs-drift-checker",
		Status:    "passed",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   []string{"checked docs"},
			"blocked": {},
		},
		ActionsTaken:        []string{"checked docs"},
		NeedsHuman:          false,
		NextSuggestedAction: "record local report",
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "examples", "routine-reports", "docs-drift-checker.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return project
}

func createOrchestrationPolicyFixture(t *testing.T, root string) string {
	t.Helper()
	project := filepath.Join(root, "repo")
	for _, dir := range []string{
		filepath.Join(project, "docs", "routines"),
		filepath.Join(project, "docs", "reviews"),
		filepath.Join(project, "routines"),
		filepath.Join(project, "examples", "routine-reports"),
		filepath.Join(project, ".codex-orchestrator"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	docs := map[string]string{
		"README.md": strings.Join([]string{
			"Dry run must output a plan and wait for explicit user confirmation before dispatching workers.",
			"If setup failed, report a blocker; do not implement in the orchestrator checkout.",
			"When a child task is completed, inspect ledger, roadmap, repo truth, and queue before deleting heartbeat or stopping.",
			"Worker prompt: use an isolated worktree session, list allowed paths and forbidden paths, do not use subagents or Paseo, self-review, do not merge, and do not push.",
			"Do not promote local or proxy evidence to direct proof.",
		}, "\n\n"),
		"README.zh-CN.md": "dry run 后等待确认；worker 使用独立 worktree；不要把 local/proxy 写成 direct。",
		"SKILL.md":        "Worker prompt must require isolated worktree, no subagents/Paseo, self-review, and no merge/push/cleanup.",
		filepath.Join("docs", "routines", "README.md"): "The orchestration-policy-auditor scans local docs for dry-run barrier, fallback guard, continuation guard, worker boundary, and evidence boundary issues.",
		filepath.Join("docs", "roadmap.md"):            "V4 policy/eval adds orchestration-policy-auditor as a local static policy checker.",
		filepath.Join("docs", "reviews", "safe.md"):    "Completed worker cleanup only after ledger and queue checks.",
	}
	for path, text := range docs {
		if err := os.WriteFile(filepath.Join(project, path), []byte(text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeEvidenceAuditRoutineSpec(t, project, "orchestration-policy-auditor", "Reserved for future human-reviewed orchestration transcript proof; the MVP does not emit direct proof.")
	report := RoutineRunReport{
		RoutineID: "orchestration-policy-auditor",
		Status:    "passed",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   []string{"checked orchestration docs"},
			"blocked": {},
		},
		ActionsTaken:        []string{"checked orchestration docs"},
		NeedsHuman:          false,
		NextSuggestedAction: "record local report",
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "examples", "routine-reports", "orchestration-policy-auditor.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".codex-orchestrator", "events.jsonl"), []byte(`{"type":"heartbeat","status":"review-needed"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return project
}

func writePolicyEvalFixture(t *testing.T, dir string, fixture policyEvalFixture) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, fixture.ID+".json")
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func containsAuthorizationStatus(matrix []AuthorizationCheck, action string, status string) bool {
	for _, entry := range matrix {
		if entry.Action == action && entry.Status == status {
			return true
		}
	}
	return false
}

func writeEvidenceAuditRoutineSpec(t *testing.T, project string, id string, directEvidence string) {
	t.Helper()
	spec := RoutineSpec{
		SchemaVersion:    1,
		ID:               id,
		Title:            id,
		Purpose:          "fixture routine",
		Trigger:          "test",
		Inputs:           []string{"fixture"},
		AllowedActions:   []string{"inspect read-only"},
		ForbiddenActions: []string{"stage, commit, merge, push, or mutate ledger"},
		Gates:            []string{"fixture gate"},
		EvidenceLabels:   []string{"direct", "proxy", "local", "blocked"},
		OutputSchema: RoutineOutputSpec{
			RequiredFields: []string{"status", "evidence", "actionsTaken", "needsHuman", "blockedReason", "nextSuggestedAction"},
			StatusValues:   []string{"passed", "failed", "blocked"},
			Evidence: map[string]string{
				"direct":  directEvidence,
				"proxy":   "Accepted indirect evidence.",
				"local":   "Local source or fixture inspection.",
				"blocked": "Claim could not be proven safely.",
			},
		},
		Escalation: []string{"stop if fixture is unavailable"},
	}
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "routines", id+".json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}
