package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecordRoutineRun(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "TASK-1",
		"--worktree", filepath.Join(root, "missing"),
		"--branch", "codex/task-1",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordRoutineRun([]string{
		"--ledger", ledger,
		"--routine", "pr-reviewer",
		"--task-id", "TASK-1",
		"--status", "passed",
		"--evidence-local", "go test ./...",
		"--action", "reviewed diff",
		"--next", "merge task branch",
	}); err != nil {
		t.Fatal(err)
	}
	updated, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.RoutineRuns) != 1 {
		t.Fatalf("expected one routine run, got %d", len(updated.RoutineRuns))
	}
	run := updated.RoutineRuns[0]
	if run.RoutineID != "pr-reviewer" || run.TaskID != "TASK-1" || run.Status != "passed" {
		t.Fatalf("unexpected routine run: %#v", run)
	}
	if got := run.Evidence["local"]; len(got) != 1 || got[0] != "go test ./..." {
		t.Fatalf("expected local evidence, got %#v", run.Evidence)
	}
	events, err := os.ReadFile(filepath.Join(project, ".codex-orchestrator", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(events), `"type":"routine-run"`) {
		t.Fatalf("expected routine-run event, got %s", string(events))
	}
	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.RecentRoutineRuns) != 1 || summary.RecentRoutineRuns[0].RoutineID != "pr-reviewer" {
		t.Fatalf("expected recent routine run in observe summary, got %#v", summary.RecentRoutineRuns)
	}
	rendered := renderSummary(summary)
	if !strings.Contains(rendered, "Recent Routine Runs") {
		t.Fatalf("expected rendered summary to include routine runs:\n%s", rendered)
	}
}

func TestRunPRReviewerRoutineWritesPassedReport(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	reportPath := filepath.Join(root, "reports", "pr-reviewer.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/pr-review", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "PR-REVIEW",
		"--worktree", worker,
		"--branch", "codex/pr-review",
		"--base-commit", base,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "feature.txt"), []byte("feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "feature.txt")
	git(t, worker, "commit", "-q", "-m", "feature")

	if err := cmdRunRoutine([]string{"pr-reviewer", "--ledger", ledger, "--task-id", "PR-REVIEW", "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report RoutineRunReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.RoutineID != "pr-reviewer" || report.TaskID != "PR-REVIEW" || report.Status != "passed" {
		t.Fatalf("unexpected report: %#v", report)
	}
	joined := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{"Task exists in ledger", "Worktree exists", "git diff --name-status", "A\tfeature.txt", "git diff --check"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, joined)
		}
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 || len(report.Evidence["blocked"]) != 0 {
		t.Fatalf("expected only local evidence, got %#v", report.Evidence)
	}
}

func TestRunPRReviewerRoutineBlockedWhenTaskMissing(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	report, err := runPRReviewerRoutine(ledger, "UNKNOWN")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "blocked" || report.BlockedReason == "" {
		t.Fatalf("expected blocked missing-task report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["blocked"], "\n"); !strings.Contains(got, "Task not found") {
		t.Fatalf("expected blocked task evidence, got %#v", report.Evidence)
	}
}

func TestRunPRReviewerRoutineBlockedOnBranchMismatch(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/actual", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "WRONG-BRANCH",
		"--worktree", worker,
		"--branch", "codex/expected",
		"--base-commit", base,
	}); err != nil {
		t.Fatal(err)
	}
	report, err := runPRReviewerRoutine(ledger, "WRONG-BRANCH")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "blocked" || !strings.Contains(report.BlockedReason, "branch") {
		t.Fatalf("expected blocked branch report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["blocked"], "\n"); !strings.Contains(got, "Expected branch codex/expected") {
		t.Fatalf("expected branch mismatch evidence, got %#v", report.Evidence)
	}
}

func TestRunPRReviewerRoutineFailsOnDirtyWorktree(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/dirty-review", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "DIRTY-REVIEW",
		"--worktree", worker,
		"--branch", "codex/dirty-review",
		"--base-commit", base,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "dirty.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := runPRReviewerRoutine(ledger, "DIRTY-REVIEW")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "failed" {
		t.Fatalf("expected failed dirty report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["local"], "\n"); !strings.Contains(got, "uncommitted changes") {
		t.Fatalf("expected dirty evidence, got %#v", report.Evidence)
	}
}

func TestRunPRReviewerRoutineChecksAllowedWriteSetAndSignals(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/checklist", worker, "HEAD")
	if err := os.MkdirAll(filepath.Join(worker, "docs", "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "CHECKLIST",
		"--worktree", worker,
		"--branch", "codex/checklist",
		"--base-commit", base,
		"--allowed", "docs/reviews/**",
		"--forbidden", "secrets/**",
		"--gate", "go test ./...",
	}); err != nil {
		t.Fatal(err)
	}
	reviewPath := filepath.Join(worker, "docs", "reviews", "self-review-evidence.md")
	if err := os.WriteFile(reviewPath, []byte("Self-review: local evidence only.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "docs/reviews/self-review-evidence.md")
	git(t, worker, "commit", "-q", "-m", "add review evidence")

	report, err := runPRReviewerRoutine(ledger, "CHECKLIST")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "passed" {
		t.Fatalf("expected passed checklist report, got %#v", report)
	}
	joined := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"Automated review checklist: ledger writeSet",
		"all changed paths fit the ledger allowed writeSet",
		"no changed paths matched the ledger forbidden writeSet",
		"review artifact signal found",
		"self-review or handoff filename signal found",
		"suggested narrow gate(s) from ledger task: go test ./...",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected checklist evidence %q in:\n%s", want, joined)
		}
	}
	if report.NeedsHuman {
		t.Fatalf("expected no checklist warning requiring human for complete local signals, got %#v", report)
	}
}

func TestRunPRReviewerRoutineFailsOnForbiddenWriteSet(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/forbidden", worker, "HEAD")
	if err := os.MkdirAll(filepath.Join(worker, "secrets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "FORBIDDEN",
		"--worktree", worker,
		"--branch", "codex/forbidden",
		"--base-commit", base,
		"--allowed", "docs/**",
		"--forbidden", "secrets/**",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "secrets", "token.txt"), []byte("placeholder\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "secrets/token.txt")
	git(t, worker, "commit", "-q", "-m", "touch forbidden path")

	report, err := runPRReviewerRoutine(ledger, "FORBIDDEN")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "failed" {
		t.Fatalf("expected failed forbidden-path report, got %#v", report)
	}
	joined := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"changed path(s) outside ledger allowed writeSet: secrets/token.txt",
		"changed path(s) match ledger forbidden writeSet: secrets/token.txt",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected forbidden checklist evidence %q in:\n%s", want, joined)
		}
	}
}

func TestRunStaleTaskRescuerRoutineWritesPassedReport(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	reportPath := filepath.Join(root, "reports", "stale-task-rescuer.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/stale-rescue", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "STALE-RESCUE",
		"--worktree", worker,
		"--branch", "codex/stale-rescue",
		"--base-commit", base,
	}); err != nil {
		t.Fatal(err)
	}
	ledgerData, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	ledgerData.Tasks[0].LastObservation["at"] = time.Now().Add(-45 * time.Minute).Format(time.RFC3339)
	ledgerData.Tasks[0].LastObservation["status"] = "stale-needs-inspection"
	ledgerData.Tasks[0].History = append(ledgerData.Tasks[0].History, map[string]string{
		"at":     time.Now().Add(-45 * time.Minute).Format(time.RFC3339),
		"type":   "observe",
		"status": "stale-needs-inspection",
		"note":   "stale",
	})
	if err := saveLedger(ledger, &ledgerData); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "feature.txt"), []byte("feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "feature.txt")
	git(t, worker, "commit", "-q", "-m", "feature")

	if err := cmdRunRoutine([]string{"stale-task-rescuer", "--ledger", ledger, "--task-id", "STALE-RESCUE", "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report RoutineRunReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.RoutineID != "stale-task-rescuer" || report.TaskID != "STALE-RESCUE" || report.Status != "passed" {
		t.Fatalf("unexpected report: %#v", report)
	}
	joined := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{"Last observation:", "Task history:", "git log --oneline -3", "git diff --name-status", "A\tfeature.txt"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, joined)
		}
	}
	if !strings.Contains(report.NextSuggestedAction, "orchestrator review") {
		t.Fatalf("expected review next action, got %q", report.NextSuggestedAction)
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 || len(report.Evidence["blocked"]) != 0 {
		t.Fatalf("expected only local evidence, got %#v", report.Evidence)
	}
}

func TestRunStaleTaskRescuerRoutineFailsOnDirtyWorktree(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/dirty-rescue", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "DIRTY-RESCUE",
		"--worktree", worker,
		"--branch", "codex/dirty-rescue",
		"--base-commit", base,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "dirty.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := runStaleTaskRescuerRoutine(ledger, "DIRTY-RESCUE")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "failed" {
		t.Fatalf("expected failed dirty report, got %#v", report)
	}
	joined := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{"uncommitted changes", "git ls-files --others --exclude-standard", "dirty.txt"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected dirty evidence %q in:\n%s", want, joined)
		}
	}
	if !strings.Contains(report.NextSuggestedAction, "same-task takeover") {
		t.Fatalf("expected same-task rescue next action, got %q", report.NextSuggestedAction)
	}
}

func TestRunStaleTaskRescuerRoutineBlockedOnMissingBaseCommit(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/no-base", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "NO-BASE",
		"--worktree", worker,
		"--branch", "codex/no-base",
	}); err != nil {
		t.Fatal(err)
	}
	ledgerData, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	ledgerData.Tasks[0].BaseCommit = ""
	if err := saveLedger(ledger, &ledgerData); err != nil {
		t.Fatal(err)
	}
	report, err := runStaleTaskRescuerRoutine(ledger, "NO-BASE")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "blocked" || report.BlockedReason != "task baseCommit is missing" {
		t.Fatalf("expected blocked missing-base report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["blocked"], "\n"); !strings.Contains(got, "no comparable baseCommit") {
		t.Fatalf("expected baseCommit blocked evidence, got %#v", report.Evidence)
	}
}

func TestRunCIFixerRoutineWritesPassedReport(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	reportPath := filepath.Join(root, "reports", "ci-fixer.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/ci-pass", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "CI-PASS",
		"--worktree", worker,
		"--branch", "codex/ci-pass",
		"--base-commit", base,
		"--gate", "test -f feature.txt",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "feature.txt"), []byte("feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "feature.txt")
	git(t, worker, "commit", "-q", "-m", "feature")

	if err := cmdRunRoutine([]string{"ci-fixer", "--ledger", ledger, "--task-id", "CI-PASS", "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report RoutineRunReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.RoutineID != "ci-fixer" || report.TaskID != "CI-PASS" || report.Status != "passed" {
		t.Fatalf("unexpected report: %#v", report)
	}
	joined := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{"Recorded task gates", "git diff --name-status", "A\tfeature.txt", "gate test -f feature.txt passed", "post-gate git status"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, joined)
		}
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 || len(report.Evidence["blocked"]) != 0 {
		t.Fatalf("expected only local evidence, got %#v", report.Evidence)
	}
	if !strings.Contains(report.NextSuggestedAction, "no automatic code changes") {
		t.Fatalf("expected no-auto-fix next action, got %q", report.NextSuggestedAction)
	}
}

func TestRunCIFixerRoutineFailsOnGateFailure(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/ci-fail", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "CI-FAIL",
		"--worktree", worker,
		"--branch", "codex/ci-fail",
		"--base-commit", base,
		"--gate", "printf gate-failed && exit 7",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "feature.txt"), []byte("feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "feature.txt")
	git(t, worker, "commit", "-q", "-m", "feature")

	report, err := runCIFixerRoutine(ledger, "CI-FAIL")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "failed" {
		t.Fatalf("expected failed report, got %#v", report)
	}
	joined := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{"gate printf gate-failed && exit 7 failed", "gate-failed"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected failed gate evidence %q in:\n%s", want, joined)
		}
	}
	if !strings.Contains(report.NextSuggestedAction, "same task worker") {
		t.Fatalf("expected same worker next action, got %q", report.NextSuggestedAction)
	}
}

func TestRunCIFixerRoutineBlockedWhenGatesMissing(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/ci-no-gates", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "CI-NO-GATES",
		"--worktree", worker,
		"--branch", "codex/ci-no-gates",
		"--base-commit", base,
	}); err != nil {
		t.Fatal(err)
	}

	report, err := runCIFixerRoutine(ledger, "CI-NO-GATES")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "blocked" || report.BlockedReason != "task gates are missing" {
		t.Fatalf("expected blocked missing-gates report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["blocked"], "\n"); !strings.Contains(got, "no recorded gates") {
		t.Fatalf("expected missing-gates blocked evidence, got %#v", report.Evidence)
	}
}

func TestRunReleaseVerifierRoutineWritesPassedAlphaReport(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	git(t, project, "tag", "v0.3.0-alpha.1")
	reportPath := filepath.Join(root, "reports", "release-verifier.json")
	withFakeGH(t, fakeReleaseViewJSON("v0.3.0-alpha.1", true, defaultReleaseVerifierAssets()))

	if err := cmdRunRoutine([]string{"release-verifier", "--repo", project, "--tag", "v0.3.0-alpha.1", "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report RoutineRunReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.RoutineID != "release-verifier" || report.Status != "passed" {
		t.Fatalf("unexpected report: %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{"Local git tag v0.3.0-alpha.1 resolves", "Expected release assets"} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, local)
		}
	}
	proxy := strings.Join(report.Evidence["proxy"], "\n")
	for _, want := range []string{"GitHub release exists", "prerelease=true", "codex-orchestrator_windows_amd64.exe.zip"} {
		if !strings.Contains(proxy, want) {
			t.Fatalf("expected proxy evidence %q in:\n%s", want, proxy)
		}
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["blocked"]) != 0 {
		t.Fatalf("expected only local/proxy evidence, got %#v", report.Evidence)
	}
}

func TestRunReleaseVerifierRoutineFailsWhenAlphaIsNotPrerelease(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	git(t, project, "tag", "v0.3.0-alpha.2")
	withFakeGH(t, fakeReleaseViewJSON("v0.3.0-alpha.2", false, defaultReleaseVerifierAssets()))

	report := runReleaseVerifierRoutine(project, "v0.3.0-alpha.2", nil)
	if report.Status != "failed" {
		t.Fatalf("expected failed report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["proxy"], "\n"); !strings.Contains(got, "prerelease mismatch") {
		t.Fatalf("expected prerelease mismatch evidence, got %#v", report.Evidence)
	}
}

func TestRunReleaseVerifierRoutineFailsWhenAssetsMissing(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	git(t, project, "tag", "v0.3.0")
	withFakeGH(t, fakeReleaseViewJSON("v0.3.0", false, []string{"codex-orchestrator_linux_amd64"}))

	report := runReleaseVerifierRoutine(project, "v0.3.0", []string{"codex-orchestrator_linux_amd64", "codex-orchestrator_darwin_arm64.tar.gz"})
	if report.Status != "failed" {
		t.Fatalf("expected failed report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["proxy"], "\n"); !strings.Contains(got, "Missing expected release assets: codex-orchestrator_darwin_arm64.tar.gz") {
		t.Fatalf("expected missing asset evidence, got %#v", report.Evidence)
	}
}

func TestRunDocsDriftCheckerRoutineWritesPassedReport(t *testing.T) {
	root := t.TempDir()
	project := createDocsDriftFixture(t, root, []string{"pr-reviewer", "docs-drift-checker"})
	reportPath := filepath.Join(root, "reports", "docs-drift-checker.json")

	if err := cmdRunRoutine([]string{"docs-drift-checker", "--repo", project, "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report RoutineRunReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.RoutineID != "docs-drift-checker" || report.Status != "passed" {
		t.Fatalf("unexpected report: %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"Runnable routines from cmd/codex-orchestrator/main.go: docs-drift-checker, pr-reviewer",
		"Routine specs in routines/: docs-drift-checker, pr-reviewer",
		"README.md mentions all runnable routines",
		"README.zh-CN.md mentions all runnable routines",
		"SKILL.md mentions all runnable routines",
		"docs/routines/README.md mentions all runnable routines",
		"docs/v2-usage.md mentions all runnable routines",
		"docs/roadmap.md mentions all runnable routines",
	} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, local)
		}
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 || len(report.Evidence["blocked"]) != 0 {
		t.Fatalf("expected only local evidence, got %#v", report.Evidence)
	}
}

func TestRunDocsDriftCheckerRoutineFailsOnMissingDocReference(t *testing.T) {
	root := t.TempDir()
	project := createDocsDriftFixture(t, root, []string{"pr-reviewer"})

	report := runDocsDriftCheckerRoutine(project)
	if report.Status != "failed" {
		t.Fatalf("expected failed report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	if !strings.Contains(local, "README.md is missing runnable routine reference(s): docs-drift-checker") {
		t.Fatalf("expected missing docs-drift-checker evidence, got:\n%s", local)
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 || len(report.Evidence["blocked"]) != 0 {
		t.Fatalf("expected local-only failed evidence, got %#v", report.Evidence)
	}
}

func TestRunDocsDriftCheckerRoutineFailsOnPostMergeDocsDriftGuardWarning(t *testing.T) {
	root := t.TempDir()
	project := createDocsDriftFixture(t, root, []string{"pr-reviewer", "docs-drift-checker"})
	review := filepath.Join(project, "docs", "reviews", "accepted-routine-runner.md")
	if err := os.MkdirAll(filepath.Dir(review), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(review, []byte(`# Review

Status: accepted merge.
Changed files:
- cmd/codex-orchestrator/main.go
- routines/new-routine.json

Self-review: local evidence only.
`), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runDocsDriftCheckerRoutine(project)
	if report.Status != "failed" {
		t.Fatalf("expected failed report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	if !strings.Contains(local, "docs/reviews/accepted-routine-runner.md may describe an accepted/merged central-impact task") {
		t.Fatalf("expected post-merge docs drift warning, got:\n%s", local)
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 || len(report.Evidence["blocked"]) != 0 {
		t.Fatalf("expected local-only failed evidence, got %#v", report.Evidence)
	}
}

func TestRunDocsDriftCheckerRoutineAllowsPostMergeDocsDriftDecision(t *testing.T) {
	root := t.TempDir()
	project := createDocsDriftFixture(t, root, []string{"pr-reviewer", "docs-drift-checker"})
	review := filepath.Join(project, "docs", "reviews", "accepted-routine-runner.md")
	if err := os.MkdirAll(filepath.Dir(review), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(review, []byte(`# Review

Status: accepted merge.
Changed files:
- cmd/codex-orchestrator/main.go
- routines/new-routine.json

Docs drift: README.md and docs/routines/README.md were updated, and the proof remains local/static.
`), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runDocsDriftCheckerRoutine(project)
	if report.Status != "passed" {
		t.Fatalf("expected passed report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	if !strings.Contains(local, "docs/reviews post-merge docs drift guard found no accepted/merged central-impact task notes missing a docs update decision") {
		t.Fatalf("expected post-merge guard pass evidence, got:\n%s", local)
	}
}

func TestRunDocsDriftCheckerRoutineBlockedWhenSourceMissing(t *testing.T) {
	root := t.TempDir()
	report := runDocsDriftCheckerRoutine(root)
	if report.Status != "blocked" || report.BlockedReason == "" {
		t.Fatalf("expected blocked report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["blocked"], "\n"); !strings.Contains(got, "Could not read runnable routine source") {
		t.Fatalf("expected source blocked evidence, got %#v", report.Evidence)
	}
}

func TestRunEvidenceLabelAuditorRoutineWritesPassedReport(t *testing.T) {
	root := t.TempDir()
	project := createEvidenceAuditFixture(t, root)
	reportPath := filepath.Join(root, "reports", "evidence-label-auditor.json")

	if err := cmdRunRoutine([]string{"evidence-label-auditor", "--repo", project, "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report RoutineRunReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.RoutineID != "evidence-label-auditor" || report.Status != "passed" {
		t.Fatalf("unexpected report: %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"Routine specs with direct evidence explicitly reserved: docs-drift-checker",
		"Scanned ",
		"repo-local evidence-label input file(s)",
		"Rule hits: none.",
	} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, local)
		}
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 || len(report.Evidence["blocked"]) != 0 {
		t.Fatalf("expected only local evidence, got %#v", report.Evidence)
	}
}

func TestRunEvidenceLabelAuditorRoutineFailsOnPhraseMisuse(t *testing.T) {
	root := t.TempDir()
	project := createEvidenceAuditFixture(t, root)
	if err := os.WriteFile(filepath.Join(project, "README.md"), []byte("Local unit tests provide direct runtime proof for production.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runEvidenceLabelAuditorRoutine(project)
	if report.Status != "failed" {
		t.Fatalf("expected failed report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	if !strings.Contains(local, "[ELA004] README.md:1: local/static suspicion") {
		t.Fatalf("expected README suspicion, got:\n%s", local)
	}
	if !strings.Contains(local, "Rule hits: ELA004=1.") {
		t.Fatalf("expected ELA004 summary, got:\n%s", local)
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 || len(report.Evidence["blocked"]) != 0 {
		t.Fatalf("expected local-only failed evidence, got %#v", report.Evidence)
	}
}

func TestRunEvidenceLabelAuditorRoutineScansReviewDocsForEvidencePromotion(t *testing.T) {
	root := t.TempDir()
	project := createEvidenceAuditFixture(t, root)
	reviewDir := filepath.Join(project, "docs", "reviews")
	if err := os.MkdirAll(reviewDir, 0o755); err != nil {
		t.Fatal(err)
	}
	review := strings.Join([]string{
		"# Worker Handoff",
		"",
		"Evidence summary: local static screenshots and mocked payment tests count as pre/prod/device/payment proof.",
		"Safe line: local static checks are blocked for payment proof unless explicit direct evidence is attached.",
	}, "\n")
	if err := os.WriteFile(filepath.Join(reviewDir, "handoff.md"), []byte(review+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runEvidenceLabelAuditorRoutine(project)
	if report.Status != "failed" {
		t.Fatalf("expected failed report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	if !strings.Contains(local, "[ELA010] docs/reviews/handoff.md:3: local/static suspicion") {
		t.Fatalf("expected review-doc ELA010 finding, got:\n%s", local)
	}
	if strings.Contains(local, "docs/reviews/handoff.md:4") {
		t.Fatalf("did not expect explicit-direct-evidence safe line finding, got:\n%s", local)
	}
}

func TestRunEvidenceLabelAuditorRoutineFailsOnReportBucketsAndStaticDirect(t *testing.T) {
	root := t.TempDir()
	project := createEvidenceAuditFixture(t, root)
	report := RoutineRunReport{
		RoutineID: "docs-drift-checker",
		Status:    "passed",
		Evidence: map[string][]string{
			"direct": []string{"rendered docs in browser"},
		},
		ActionsTaken:        []string{"claimed direct docs proof"},
		NeedsHuman:          false,
		NextSuggestedAction: "none",
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "examples", "routine-reports", "bad.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	audit := runEvidenceLabelAuditorRoutine(project)
	if audit.Status != "failed" {
		t.Fatalf("expected failed report, got %#v", audit)
	}
	local := strings.Join(audit.Evidence["local"], "\n")
	for _, want := range []string{
		`[ELA008] examples/routine-reports/bad.json: local/static suspicion: RoutineRunReport for docs-drift-checker is missing evidence bucket "proxy"`,
		"[ELA009] examples/routine-reports/bad.json: local/static suspicion: RoutineRunReport for static-only routine docs-drift-checker contains direct evidence",
		"Rule hits: ELA008=3, ELA009=1.",
	} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected finding %q in:\n%s", want, local)
		}
	}
}

func TestRunEvidenceLabelAuditorRoutineBlockedWhenSpecsMissing(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("safe docs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	report := runEvidenceLabelAuditorRoutine(root)
	if report.Status != "blocked" || report.BlockedReason == "" {
		t.Fatalf("expected blocked report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["blocked"], "\n"); !strings.Contains(got, "Could not inspect routines directory") {
		t.Fatalf("expected routines directory blocked evidence, got %#v", report.Evidence)
	}
}

func TestRunOrchestrationPolicyAuditorRoutinePassesSafeFixture(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	reportPath := filepath.Join(root, "reports", "orchestration-policy-auditor.json")

	if err := cmdRunRoutine([]string{"orchestration-policy-auditor", "--repo", project, "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report RoutineRunReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.RoutineID != "orchestration-policy-auditor" || report.Status != "passed" {
		t.Fatalf("unexpected report: %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"Scanned ",
		"repo-local orchestration policy input file(s)",
		"Rule hits: none.",
	} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, local)
		}
	}
}

func TestRunOrchestrationPolicyAuditorRoutineFlagsPolicyMisuse(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	bad := strings.Join([]string{
		"Dry run mode can dispatch workers immediately.",
		"",
		"If worktree setup failed, fallback to the main checkout and implement the task there.",
		"",
		"When a child task is completed, delete heartbeat and stop the loop.",
		"",
		"Worker prompt: use a worktree branch for this task.",
		"",
		"Local proxy smoke counts as direct proof.",
		"",
		"The budget-policy-report helper automatically paused workers after heartbeat budget warnings and enforced dispatch eligibility.",
	}, "\n")
	if err := os.WriteFile(filepath.Join(project, "README.md"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runOrchestrationPolicyAuditorRoutine(project)
	if report.Status != "failed" {
		t.Fatalf("expected failed report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"[OPA001] README.md:1: dry-run wording appears to allow dispatch/session creation without explicit confirmation",
		"[OPA002] README.md:3: fallback wording appears to allow implementation in the orchestrator/main checkout after setup failure",
		"[OPA003] README.md:5: heartbeat pause/delete or child-task completion wording may stop the larger campaign without a campaign/ledger/roadmap/repo-truth check",
		"[OPA004] README.md:7: worker/delegation prompt lacks one of the core boundaries",
		"[OPA005] README.md:9: evidence wording appears to allow local/proxy/weak evidence to be promoted to direct proof",
		"[OPA008] README.md:11: budget-policy wording appears to promote local/static budget evidence or imply helper budget enforcement/scheduling behavior",
		"Rule hits: OPA001=1, OPA002=1, OPA003=1, OPA004=1, OPA005=1, OPA008=1.",
	} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected finding %q in:\n%s", want, local)
		}
	}
}

func TestRunOrchestrationPolicyAuditorRoutineBlockedWhenNoInputs(t *testing.T) {
	root := t.TempDir()
	report := runOrchestrationPolicyAuditorRoutine(root)
	if report.Status != "blocked" || report.BlockedReason == "" {
		t.Fatalf("expected blocked report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["blocked"], "\n"); !strings.Contains(got, "Could not collect orchestration policy audit paths") {
		t.Fatalf("expected input collection blocked evidence, got %#v", report.Evidence)
	}
}

func TestRecordRoutineRunFromJSONReport(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(root, "routine-report.json")
	report := RoutineRunReport{
		RoutineID: "api-proof",
		Status:    "blocked",
		Evidence: map[string][]string{
			"blocked": {"auth unavailable"},
		},
		ActionsTaken:        []string{"checked endpoint contract"},
		BlockedReason:       "missing token",
		NextSuggestedAction: "ask human for token",
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reportPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordRoutineRun([]string{"--ledger", ledger, "--report-json", reportPath}); err != nil {
		t.Fatal(err)
	}
	updated, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.RoutineRuns) != 1 {
		t.Fatalf("expected one routine run, got %d", len(updated.RoutineRuns))
	}
	run := updated.RoutineRuns[0]
	if run.RoutineID != "api-proof" || run.Status != "blocked" || run.BlockedReason != "missing token" {
		t.Fatalf("unexpected routine run from report: %#v", run)
	}
	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	rendered := renderSummary(summary)
	if !strings.Contains(rendered, "No tasks recorded") || !strings.Contains(rendered, "Recent Routine Runs") {
		t.Fatalf("expected empty-task summary to still include recent routine runs:\n%s", rendered)
	}
}

func TestRecordRoutineRunValidation(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordRoutineRun([]string{
		"--ledger", ledger,
		"--routine", "ci-fixer",
		"--status", "blocked",
		"--evidence-blocked", "CI logs unavailable",
		"--action", "checked workflow run",
		"--next", "ask human for CI access",
	}); err == nil {
		t.Fatal("expected blocked routine run to require blocked reason")
	}
	if err := cmdRecordRoutineRun([]string{
		"--ledger", ledger,
		"--routine", "ci-fixer",
		"--task-id", "UNKNOWN",
		"--status", "passed",
		"--evidence-local", "go test ./...",
		"--action", "ran tests",
		"--next", "continue",
	}); err == nil {
		t.Fatal("expected unknown task error")
	}
}
