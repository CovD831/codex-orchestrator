package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLedgerTaskLifecycle(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "repo")
	worker := filepath.Join(root, "worker")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, project, "init", "-q")
	git(t, project, "config", "user.email", "test@example.com")
	git(t, project, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(project, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, project, "add", "README.md")
	git(t, project, "commit", "-q", "-m", "base")

	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/api-auth", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "API-AUTH-LOCAL",
		"--title", "API auth local",
		"--worktree", worker,
		"--branch", "codex/api-auth",
		"--allowed", "services/api",
		"--forbidden", "secrets",
		"--gate", "go test ./...",
		"--evidence", "local",
	}); err != nil {
		t.Fatal(err)
	}

	f, err := os.OpenFile(filepath.Join(worker, "README.md"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("worker\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "README.md")
	git(t, worker, "commit", "-q", "-m", "worker change")

	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Observations) != 1 {
		t.Fatalf("expected one observation, got %d", len(summary.Observations))
	}
	if got := summary.Observations[0].Status; got != "completed-unreviewed" {
		t.Fatalf("expected completed-unreviewed, got %q", got)
	}
	if got := summary.OverallStatus; got != "review-needed" {
		t.Fatalf("expected review-needed, got %q", got)
	}
	if err := cmdAppendEvent([]string{
		"--ledger", ledger,
		"--type", "review",
		"--task-id", "API-AUTH-LOCAL",
		"--status", "completed-unreviewed",
		"--note", "ready for orchestrator review",
	}); err != nil {
		t.Fatal(err)
	}
	updated, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if got := updated.Tasks[0].Status; got != "completed-unreviewed" {
		t.Fatalf("expected updated task status, got %q", got)
	}
	if len(updated.Tasks[0].History) != 2 {
		t.Fatalf("expected two history events, got %d", len(updated.Tasks[0].History))
	}
	if _, err := os.Stat(filepath.Join(project, ".codex-orchestrator", "events.jsonl")); err != nil {
		t.Fatal(err)
	}
}

func TestPendingWorktreeIDTaskLifecycle(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}

	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "PENDING",
		"--title", "Pending setup",
		"--thread-id", "thread_123",
		"--pending-worktree-id", "pwt_123",
	}); err != nil {
		t.Fatal(err)
	}

	stored, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Tasks) != 1 {
		t.Fatalf("expected one task, got %d", len(stored.Tasks))
	}
	task := stored.Tasks[0]
	if task.PendingWorktreeID != "pwt_123" {
		t.Fatalf("expected pending worktree id, got %#v", task)
	}
	if task.Worktree != "" || task.Branch != "" {
		t.Fatalf("expected no worktree or branch before setup completes, got %#v", task)
	}
	if task.Status != "pending-setup" {
		t.Fatalf("expected pending-setup ledger status, got %q", task.Status)
	}

	statusJSON := captureStdout(t, func() error {
		return cmdStatus([]string{"--ledger", ledger, "--json"})
	})
	var statusPayload struct {
		Tasks         []Task              `json:"tasks"`
		RuntimeStatus RuntimeStatusReport `json:"runtimeStatus"`
	}
	if err := json.Unmarshal([]byte(statusJSON), &statusPayload); err != nil {
		t.Fatalf("expected status JSON, got %q: %v", statusJSON, err)
	}
	if len(statusPayload.Tasks) != 1 || statusPayload.Tasks[0].PendingWorktreeID != "pwt_123" {
		t.Fatalf("expected status JSON to expose pendingWorktreeId, got %#v", statusPayload.Tasks)
	}
	if len(statusPayload.RuntimeStatus.PendingSetup) != 1 || statusPayload.RuntimeStatus.PendingSetup[0].PendingWorktreeID != "pwt_123" {
		t.Fatalf("expected runtime status pending setup bucket, got %#v", statusPayload.RuntimeStatus)
	}

	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary.Observations[0].Status; got != "pending-setup" {
		t.Fatalf("expected pending setup observation, got %q", got)
	}
	if got := summary.Observations[0].State.Setup; got != "pending-worktree-id" {
		t.Fatalf("expected pending setup state, got %#v", summary.Observations[0].State)
	}
	if got := summary.Observations[0].PendingWorktreeID; got != "pwt_123" {
		t.Fatalf("expected observation pendingWorktreeId, got %q", got)
	}
	if summary.ReviewPressure.PendingSetup != 1 || summary.ReviewPressure.Blocked != 0 {
		t.Fatalf("expected pending setup pressure without blocker, got %#v", summary.ReviewPressure)
	}

	worker := filepath.Join(root, "worker")
	git(t, project, "worktree", "add", "-q", "-b", "codex/pending", worker, "HEAD")
	if err := cmdAppendEvent([]string{
		"--ledger", ledger,
		"--type", "setup-complete",
		"--task-id", "PENDING",
		"--status", "active",
		"--worktree", worker,
		"--branch", "codex/pending",
		"--note", "Codex App worktree setup completed.",
	}); err != nil {
		t.Fatal(err)
	}
	reconciled, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if reconciled.Tasks[0].Worktree != worker || reconciled.Tasks[0].Branch != "codex/pending" {
		t.Fatalf("expected reconciled worktree and branch, got %#v", reconciled.Tasks[0])
	}
	if reconciled.Tasks[0].PendingWorktreeID != "pwt_123" {
		t.Fatalf("expected opaque pending id to remain recorded, got %#v", reconciled.Tasks[0])
	}
	summary, err = observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary.Observations[0].Status; got != "active" {
		t.Fatalf("expected active after worktree reconciliation, got %q", got)
	}
	if state := summary.Observations[0].State; state.Setup != "worktree-present" || state.Worktree != "present" || state.Branch != "matched" {
		t.Fatalf("expected reconciled real worktree state, got %#v", state)
	}
}

func TestDispatchRecordStoresPendingSetupContract(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, defaultLedger)
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}

	output := captureStdout(t, func() error {
		return cmdDispatch([]string{
			"record",
			"--repo", project,
			"--task-id", "DISPATCH-PENDING",
			"--title", "Dispatch pending",
			"--thread-id", "thread_456",
			"--pending-worktree-id", "pwt_456",
			"--branch", "codex/dispatch-pending",
			"--base-commit", gitOutputForTest(t, project, "rev-parse", "HEAD"),
			"--allowed", "cmd/codex-orchestrator/**",
			"--forbidden", ".github/workflows/**",
			"--gate", "go test ./...",
			"--json",
		})
	})
	var payload DispatchResult
	if err := json.Unmarshal([]byte(output), &payload); err != nil {
		t.Fatalf("expected dispatch record JSON, got %q: %v", output, err)
	}
	if payload.Command != "dispatch record" || payload.EvidenceLabel != "local/static" {
		t.Fatalf("unexpected payload identity: %#v", payload)
	}
	if !strings.Contains(strings.Join(payload.Warnings, "\n"), "not proof that a worker is running") {
		t.Fatalf("expected honest pending setup warning, got %#v", payload.Warnings)
	}
	if payload.Task.ID != "DISPATCH-PENDING" || payload.Task.Status != "pending-setup" {
		t.Fatalf("expected pending setup task, got %#v", payload.Task)
	}
	if payload.Task.PendingWorktreeID != "pwt_456" || payload.Task.ThreadID != "thread_456" {
		t.Fatalf("expected App setup identifiers to be stored, got %#v", payload.Task)
	}
	if payload.Task.Branch != "codex/dispatch-pending" {
		t.Fatalf("expected branch to be preserved before worktree resolution, got %#v", payload.Task)
	}
	if got := payload.Task.WriteSet["allowed"]; len(got) != 1 || got[0] != "cmd/codex-orchestrator/**" {
		t.Fatalf("expected allowed path to be stored, got %#v", payload.Task.WriteSet)
	}
	if got := payload.Task.WriteSet["forbidden"]; len(got) != 1 || got[0] != ".github/workflows/**" {
		t.Fatalf("expected forbidden path to be stored, got %#v", payload.Task.WriteSet)
	}
	if len(payload.Task.Gates) != 1 || payload.Task.Gates[0] != "go test ./..." {
		t.Fatalf("expected gate to be stored, got %#v", payload.Task.Gates)
	}
}

func TestDispatchReconcileResolvesPendingTaskFromGitWorktreeTruth(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, defaultLedger)
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	if err := cmdDispatch([]string{
		"record",
		"--repo", project,
		"--task-id", "DISPATCH-RECONCILE",
		"--pending-worktree-id", "pwt_789",
		"--branch", "codex/dispatch-reconcile",
		"--base-commit", base,
	}); err != nil {
		t.Fatal(err)
	}
	worker := filepath.Join(root, "worker")
	git(t, project, "worktree", "add", "-q", "-b", "codex/dispatch-reconcile", worker, "HEAD")

	output := captureStdout(t, func() error {
		return cmdDispatch([]string{
			"reconcile",
			"--repo", project,
			"--task-id", "DISPATCH-RECONCILE",
			"--json",
		})
	})
	var payload DispatchResult
	if err := json.Unmarshal([]byte(output), &payload); err != nil {
		t.Fatalf("expected dispatch reconcile JSON, got %q: %v", output, err)
	}
	if payload.Command != "dispatch reconcile" || payload.EvidenceLabel != "local/static" {
		t.Fatalf("unexpected payload identity: %#v", payload)
	}
	if cleanAbsPath(payload.Task.Worktree) != cleanAbsPath(worker) || payload.Task.Branch != "codex/dispatch-reconcile" {
		t.Fatalf("expected reconciled worktree and branch, got %#v", payload.Task)
	}
	if payload.Task.PendingWorktreeID != "pwt_789" {
		t.Fatalf("expected pending id to remain durable, got %#v", payload.Task)
	}
	if payload.GitWorktree == nil || cleanAbsPath(payload.GitWorktree.Path) != cleanAbsPath(worker) || payload.GitWorktree.Branch != "codex/dispatch-reconcile" {
		t.Fatalf("expected git worktree truth in payload, got %#v", payload.GitWorktree)
	}
	if !strings.Contains(strings.Join(payload.Warnings, "\n"), "not proof of task correctness") {
		t.Fatalf("expected correctness warning, got %#v", payload.Warnings)
	}

	stored, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	task := stored.Tasks[0]
	if cleanAbsPath(task.Worktree) != cleanAbsPath(worker) || task.Branch != "codex/dispatch-reconcile" || task.Status != "active" {
		t.Fatalf("expected ledger task to be reconciled active, got %#v", task)
	}
	if len(task.History) != 2 || task.History[1]["type"] != "dispatch-reconcile" {
		t.Fatalf("expected reconcile history event, got %#v", task.History)
	}
}

func TestDispatchReconcileRejectsBranchMismatch(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, defaultLedger)
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdDispatch([]string{
		"record",
		"--repo", project,
		"--task-id", "DISPATCH-MISMATCH",
		"--pending-worktree-id", "pwt_mismatch",
		"--branch", "codex/expected",
	}); err != nil {
		t.Fatal(err)
	}
	worker := filepath.Join(root, "worker")
	git(t, project, "worktree", "add", "-q", "-b", "codex/actual", worker, "HEAD")

	err := cmdDispatch([]string{
		"reconcile",
		"--repo", project,
		"--task-id", "DISPATCH-MISMATCH",
		"--worktree", worker,
	})
	if err == nil {
		t.Fatal("expected branch mismatch error")
	}
	if !strings.Contains(err.Error(), "branch mismatch") {
		t.Fatalf("expected branch mismatch error, got %v", err)
	}
}

func TestDetachedWorkerBranchBlocksSetupTruth(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	worker := filepath.Join(root, "detached")
	git(t, project, "worktree", "add", "-q", "-b", "codex/detached", worker, "HEAD")
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "DETACHED", "--worktree", worker, "--branch", "codex/detached", "--base-commit", base}); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "checkout", "-q", "--detach", "HEAD")

	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary.Observations[0].Status; got != "blocked" {
		t.Fatalf("expected detached worktree to be blocked, got %q", got)
	}
	state := summary.Observations[0].State
	if state.Branch != "detached" || state.Worktree != "present" || state.Setup != "worktree-present" {
		t.Fatalf("expected detached branch state, got %#v", state)
	}
	if len(summary.RuntimeStatus.Blockers) != 1 || summary.RuntimeStatus.Blockers[0].State.Branch != "detached" {
		t.Fatalf("expected runtime blocker with detached state, got %#v", summary.RuntimeStatus.Blockers)
	}
}

func TestLegacyLedgerWithoutPendingWorktreeIDStillLoads(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	worker := filepath.Join(root, "worker")
	git(t, project, "worktree", "add", "-q", "-b", "codex/legacy", worker, "HEAD")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	now := nowISO()
	legacy := map[string]any{
		"version":        1,
		"projectRoot":    project,
		"defaultBranch":  "master",
		"remote":         "origin",
		"pushPolicy":     "manual",
		"maxConcurrency": 2,
		"createdAt":      now,
		"updatedAt":      now,
		"tasks": []map[string]any{{
			"id":         "LEGACY",
			"title":      "Legacy task",
			"worktree":   worker,
			"branch":     "codex/legacy",
			"baseCommit": base,
			"status":     "active",
			"lastObservation": map[string]string{
				"at":     now,
				"result": "active",
			},
		}},
	}
	if err := writeJSON(ledger, legacy); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Tasks[0].PendingWorktreeID != "" {
		t.Fatalf("expected missing pendingWorktreeId to load as empty, got %#v", loaded.Tasks[0])
	}
	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary.Observations[0].Status; got != "active" {
		t.Fatalf("expected legacy task to remain active, got %q", got)
	}
}

func TestLedgerRepoFlagCompatibilityCommands(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, defaultLedger)
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}

	missingRepo := filepath.Join(root, "missing-repo")
	if err := cmdObserve([]string{"--repo", missingRepo, "--ledger", ledger, "--json"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdStatus([]string{"--repo", project, "--json"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdHeartbeat([]string{"--repo", project, "--interval", "0", "--count", "1", "--json"}); err != nil {
		t.Fatal(err)
	}
}

func TestBadLedgerAndUnknownTaskErrors(t *testing.T) {
	root := t.TempDir()
	badLedger := filepath.Join(root, "bad.json")
	if err := os.WriteFile(badLedger, []byte("{bad json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := observe(badLedger); err == nil {
		t.Fatal("expected bad ledger error")
	}
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "review", "--task-id", "UNKNOWN", "--status", "blocked"}); err == nil {
		t.Fatal("expected unknown task error")
	}
}

func TestRecordTaskStoresConstraintStack(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "CONSTRAINT-SNAPSHOT",
		"--pending-worktree-id", "local:constraint",
		"--package-id", "checkout-package",
		"--allowed", "apps/customer-web/**",
		"--forbidden", "services/payment/**",
		"--gate", "npm test -- --runInBand",
		"--constraint", "do not touch payment",
		"--authority", "AGENTS.md",
		"--user-instruction", "Continue checkout package only.",
		"--evidence-boundary", "local/static only",
		"--package-switch-reason", "same-package-continuation",
	}); err != nil {
		t.Fatal(err)
	}
	updated, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	stack := updated.Tasks[0].ConstraintStack
	if stack == nil {
		t.Fatal("expected constraint stack")
	}
	if stack.PackageID != "checkout-package" || stack.PackageSwitchReason != "same-package-continuation" || stack.EvidenceBoundary != "local/static only" {
		t.Fatalf("unexpected constraint stack: %#v", stack)
	}
	if got := strings.Join(stack.AllowedPaths, "\n"); !strings.Contains(got, "apps/customer-web/**") {
		t.Fatalf("expected allowed path in constraint stack, got %#v", stack.AllowedPaths)
	}
}

func TestMisalignmentRecordReportAndObserveTrustRisk(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdMisalignmentRecord([]string{
		"--repo", project,
		"--category", "inaccurate-self-report",
		"--source", "user-pushback",
		"--task-id", "UNKNOWN",
		"--severity", "high",
		"--note", "Worker claimed tests passed without command output.",
	}); err != nil {
		t.Fatal(err)
	}
	report, err := buildMisalignmentInsightsReport(project, ledger)
	if err != nil {
		t.Fatal(err)
	}
	if report.Total != 1 || report.Status != "blocked" {
		t.Fatalf("expected one high-risk blocked report, got %#v", report)
	}
	if report.TrustRisk.Status != "blocked" || len(report.TrustRisk.Items) == 0 {
		t.Fatalf("expected blocked trust risk, got %#v", report.TrustRisk)
	}
	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if summary.TrustRisk.Status != "blocked" {
		t.Fatalf("expected observe trust risk blocked, got %#v", summary.TrustRisk)
	}
}
