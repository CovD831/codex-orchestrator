package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWatchdogStatusReadsLaunchAgentAndHeartbeatReport(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	t.Setenv("HOME", home)
	previousInspect := inspectLaunchAgentLoadedFn
	inspectLaunchAgentLoadedFn = func(label string) (string, string) {
		return "loaded", ""
	}
	t.Cleanup(func() {
		inspectLaunchAgentLoadedFn = previousInspect
	})
	project := createRepo(t, filepath.Join(root, "repo"))
	stateDir := filepath.Join(project, defaultStateDir)
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	suffix := "unit-test"
	label := "com.indiekitai.codex-orchestrator.watchdog." + suffix
	plistPath := filepath.Join(home, "Library", "LaunchAgents", label+".plist")
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plistPath, []byte(`<plist><dict><key>Label</key><string>`+label+`</string><key>REPO</key><string>`+project+`</string></dict></plist>`), 0o644); err != nil {
		t.Fatal(err)
	}
	report := ObserveSummary{
		ObservedAt: "2026-06-12T10:00:00+08:00",
		HeartbeatStatus: &HeartbeatStatus{
			EvidenceLabel:       "local/static",
			Status:              "missed",
			CurrentHeartbeatAt:  "2026-06-12T10:00:00+08:00",
			ExpectedInterval:    "20m0s",
			MissedAfter:         "45m0s",
			Gap:                 "5h0m0s",
			EstimatedMissedRuns: 14,
			Note:                "Possible missed heartbeat.",
		},
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "watchdog-heartbeat-report.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "watchdog-heartbeat-summary.md"), []byte("# watchdog\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "watchdog-last-error.log"), []byte("sample failure\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	status, err := inspectWatchdogStatus(project, suffix)
	if err != nil {
		t.Fatal(err)
	}
	if status.EvidenceLabel != "local/static" {
		t.Fatalf("expected local/static evidence, got %q", status.EvidenceLabel)
	}
	if !status.Installed {
		t.Fatal("expected installed LaunchAgent plist")
	}
	if status.LoadedStatus != "loaded" {
		t.Fatalf("expected mocked loaded status, got %q", status.LoadedStatus)
	}
	if !status.ReportExists || !status.SummaryExists || !status.LastErrorExists {
		t.Fatalf("expected watchdog artifacts, got %#v", status)
	}
	if status.HeartbeatStatus == nil || status.HeartbeatStatus.Status != "missed" {
		t.Fatalf("expected missed heartbeat status, got %#v", status.HeartbeatStatus)
	}
	if !strings.Contains(strings.Join(status.RecommendedActions, "\n"), "missed") {
		t.Fatalf("expected missed heartbeat recommended action, got %#v", status.RecommendedActions)
	}
}

func TestWatchdogStatusMissingInstallRecommendsInstall(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	t.Setenv("HOME", home)
	project := createRepo(t, filepath.Join(root, "repo"))
	status, err := inspectWatchdogStatus(project, "not-installed")
	if err != nil {
		t.Fatal(err)
	}
	if status.Installed {
		t.Fatal("expected no LaunchAgent plist")
	}
	text := strings.Join(status.RecommendedActions, "\n")
	if !strings.Contains(text, "install") || !strings.Contains(text, "local/static") {
		t.Fatalf("expected install/local-static recommendation, got %q", text)
	}
}

func TestObserveClassifications(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}

	missing := filepath.Join(root, "missing")
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "MISSING", "--worktree", missing, "--branch", "codex/missing", "--base-commit", base}); err != nil {
		t.Fatal(err)
	}
	dirty := filepath.Join(root, "dirty")
	git(t, project, "worktree", "add", "-q", "-b", "codex/dirty", dirty, "HEAD")
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "DIRTY", "--worktree", dirty, "--branch", "codex/dirty", "--base-commit", base}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirty, "dirty.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wrong := filepath.Join(root, "wrong")
	git(t, project, "worktree", "add", "-q", "-b", "codex/actual", wrong, "HEAD")
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "WRONG", "--worktree", wrong, "--branch", "codex/expected", "--base-commit", base}); err != nil {
		t.Fatal(err)
	}

	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]string{}
	for _, item := range summary.Observations {
		statuses[item.ID] = item.Status
	}
	if statuses["MISSING"] != "pending-setup" {
		t.Fatalf("expected pending setup, got %q", statuses["MISSING"])
	}
	if statuses["DIRTY"] != "stale-needs-inspection" {
		t.Fatalf("expected stale dirty worktree, got %q", statuses["DIRTY"])
	}
	if statuses["WRONG"] != "blocked" {
		t.Fatalf("expected blocked branch mismatch, got %q", statuses["WRONG"])
	}
	if summary.OverallStatus != "blocked" {
		t.Fatalf("expected overall blocked, got %q", summary.OverallStatus)
	}
	if summary.ReviewPressure.Blocked != 1 {
		t.Fatalf("expected one blocked task, got %#v", summary.ReviewPressure)
	}
}

func TestObserveReconcilesPendingSetupFromGitWorktreeTruthReadOnly(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	branch := "codex/pending-reconcile"
	worker := filepath.Join(root, "worker")
	git(t, project, "worktree", "add", "-q", "-b", branch, worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "PENDING-RECONCILE",
		"--title", "Pending reconcile",
		"--package-id", "PKG-ONE",
		"--pending-worktree-id", "pwt_reconcile",
		"--branch", branch,
		"--base-commit", base,
	}); err != nil {
		t.Fatal(err)
	}

	summary, err := observeWithOptions(ledger, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if summary.ReviewPressure.PendingSetup != 0 {
		t.Fatalf("expected pending setup to reconcile to worktree truth, got %#v", summary.ReviewPressure)
	}
	if summary.ReviewPressure.Active != 1 || len(summary.RuntimeStatus.ActiveWorkers) != 1 {
		t.Fatalf("expected active worker from git worktree truth, got pressure=%#v runtime=%#v", summary.ReviewPressure, summary.RuntimeStatus)
	}
	item := summary.RuntimeStatus.ActiveWorkers[0]
	expectedWorker, err := filepath.EvalSymlinks(worker)
	if err != nil {
		t.Fatal(err)
	}
	actualWorker, err := filepath.EvalSymlinks(item.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	if actualWorker != expectedWorker || item.State.Setup != "worktree-found-ledger-missing" || item.State.Worktree != "present-unrecorded" {
		t.Fatalf("expected read-only reconciled worktree state, got %#v", item)
	}
	if !strings.Contains(item.Action, "dispatch reconcile") || !strings.Contains(item.Note, "ledger still has no worktree path") {
		t.Fatalf("expected reconcile action/note, got action=%q note=%q", item.Action, item.Note)
	}
	if summary.OverallStatus != "quiet" || strings.Contains(strings.Join(summary.RecommendedActions, "\n"), "dispatch the next safe roadmap task") {
		t.Fatalf("expected active worker to suppress generic dispatch recommendation, got status=%q actions=%v", summary.OverallStatus, summary.RecommendedActions)
	}
	stored, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Tasks[0].Worktree != "" {
		t.Fatalf("observe must not mutate ledger worktree, got %#v", stored.Tasks[0])
	}
}

func TestObserveReconcileWriteUpdatesLedgerFromGitTruth(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	branch := "codex/observe-reconcile-write"
	worker := filepath.Join(root, "worker")
	git(t, project, "worktree", "add", "-q", "-b", branch, worker, "HEAD")
	if err := os.WriteFile(filepath.Join(worker, "worker.txt"), []byte("done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "worker.txt")
	git(t, worker, "commit", "-q", "-m", "worker done")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "OBS-RECONCILE",
		"--title", "Observe reconcile",
		"--package-id", "PKG-OBS",
		"--pending-worktree-id", "pwt_observe",
		"--branch", branch,
		"--base-commit", base,
	}); err != nil {
		t.Fatal(err)
	}

	output := captureStdout(t, func() error {
		return cmdObserve([]string{"--ledger", ledger, "--reconcile", "--write", "--json"})
	})
	var summary ObserveSummary
	if err := json.Unmarshal([]byte(output), &summary); err != nil {
		t.Fatalf("expected observe JSON, got %q: %v", output, err)
	}
	if summary.Reconciliation == nil || summary.Reconciliation.Status != "updated" || summary.Reconciliation.Updated != 1 {
		t.Fatalf("expected reconciliation update in summary, got %#v", summary.Reconciliation)
	}
	stored, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	task := stored.Tasks[0]
	if task.Status != "completed-unreviewed" {
		t.Fatalf("expected completed-unreviewed ledger status, got %#v", task)
	}
	if cleanAbsPath(task.Worktree) != cleanAbsPath(worker) || task.Branch != branch {
		t.Fatalf("expected worktree and branch to be written, got %#v", task)
	}
	if len(task.History) != 2 || task.History[1]["type"] != "observe-reconcile" {
		t.Fatalf("expected observe-reconcile history event, got %#v", task.History)
	}
	events, err := os.ReadFile(eventsPathForLedger(ledger))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(events), `"type":"observe-reconcile"`) {
		t.Fatalf("expected observe-reconcile event, got %s", string(events))
	}
}

func TestObserveReconcileRequiresWrite(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdObserve([]string{"--ledger", ledger, "--reconcile"}); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Fatalf("expected observe --reconcile to require --write, got %v", err)
	}
	if err := cmdObserve([]string{"--ledger", ledger, "--write"}); err == nil || !strings.Contains(err.Error(), "--reconcile") {
		t.Fatalf("expected observe --write to require --reconcile, got %v", err)
	}
}

func TestObserveRepoFlagResolvesDefaultLedger(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, defaultLedger)
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}

	otherCWD := filepath.Join(root, "elsewhere")
	if err := os.MkdirAll(otherCWD, 0o755); err != nil {
		t.Fatal(err)
	}
	previousCWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(otherCWD); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previousCWD); err != nil {
			t.Fatalf("restore cwd: %v", err)
		}
	})
	if err := cmdObserve([]string{"--repo", project, "--json"}); err != nil {
		t.Fatal(err)
	}
}

func TestHeartbeatWritesReportAndEvent(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	report := filepath.Join(project, ".codex-orchestrator", "heartbeat-report.json")
	summary := filepath.Join(project, ".codex-orchestrator", "heartbeat-summary.md")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdHeartbeat([]string{"--ledger", ledger, "--interval", "0", "--count", "1", "--write-report", report, "--write-summary", summary}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var observed ObserveSummary
	if err := json.Unmarshal(data, &observed); err != nil {
		t.Fatal(err)
	}
	if observed.OverallStatus != "dispatch-possible" {
		t.Fatalf("expected dispatch-possible, got %q", observed.OverallStatus)
	}
	text, err := os.ReadFile(summary)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "overallStatus") {
		t.Fatalf("expected Markdown summary to include overallStatus")
	}
	events, err := os.ReadFile(filepath.Join(project, ".codex-orchestrator", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(events), `"type":"heartbeat"`) {
		t.Fatalf("expected heartbeat event, got %s", string(events))
	}
}

func TestHeartbeatCheckOnlyDoesNotAppendEvent(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	eventsPath := eventsPathForLedger(ledger)
	report := filepath.Join(project, ".codex-orchestrator", "watchdog-heartbeat-report.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := appendEvent(eventsPath, map[string]any{
		"at":     time.Now().Add(-2 * time.Hour).Format(time.RFC3339),
		"type":   "heartbeat",
		"status": "quiet",
		"note":   "app heartbeat",
	}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(eventsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cmdHeartbeat([]string{
		"--ledger", ledger,
		"--events", eventsPath,
		"--interval", "10m",
		"--missed-after", "25m",
		"--count", "1",
		"--check-only",
		"--write-report", report,
		"--json",
	}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(eventsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("check-only heartbeat must not append events\nbefore:\n%s\nafter:\n%s", string(before), string(after))
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var observed ObserveSummary
	if err := json.Unmarshal(data, &observed); err != nil {
		t.Fatal(err)
	}
	if observed.HeartbeatStatus == nil || observed.HeartbeatStatus.Status != "missed" {
		t.Fatalf("expected check-only report to preserve missed heartbeat status, got %#v", observed.HeartbeatStatus)
	}
}

func TestTaskBudgetMetadataSurfacesInObserveAndHeartbeat(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	budgetWorker := filepath.Join(root, "worker-budget")
	legacyWorker := filepath.Join(root, "worker-legacy")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	report := filepath.Join(project, ".codex-orchestrator", "heartbeat-report.json")
	summaryPath := filepath.Join(project, ".codex-orchestrator", "heartbeat-summary.md")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/budget", budgetWorker, "HEAD")
	git(t, project, "worktree", "add", "-q", "-b", "codex/legacy", legacyWorker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "BUDGETED",
		"--worktree", budgetWorker,
		"--branch", "codex/budget",
		"--max-runtime-minutes", "90",
		"--review-budget-minutes", "25",
		"--budget-note", "local-only",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "LEGACY", "--worktree", legacyWorker, "--branch", "codex/legacy"}); err != nil {
		t.Fatal(err)
	}
	stored, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Tasks[0].Budget == nil {
		t.Fatal("expected budget metadata to be stored")
	}
	if stored.Tasks[0].Budget.MaxRuntimeMinutes != 90 || stored.Tasks[0].Budget.ReviewBudgetMinutes != 25 {
		t.Fatalf("unexpected stored budget: %#v", stored.Tasks[0].Budget)
	}
	if stored.Tasks[1].Budget != nil {
		t.Fatalf("expected legacy task to omit budget metadata, got %#v", stored.Tasks[1].Budget)
	}

	observed, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if observed.BudgetSummary.TasksWithBudget != 1 || observed.BudgetSummary.TasksMissingBudget != 1 {
		t.Fatalf("unexpected budget summary: %#v", observed.BudgetSummary)
	}
	if observed.BudgetSummary.TotalMaxRuntimeMinutes != 90 || observed.BudgetSummary.TotalReviewBudgetMinutes != 25 {
		t.Fatalf("unexpected budget totals: %#v", observed.BudgetSummary)
	}
	if observed.BudgetPressure.TasksMissingBudget != 1 {
		t.Fatalf("expected one missing-budget pressure warning, got %#v", observed.BudgetPressure)
	}
	var budgetObservation *Observation
	for index := range observed.Observations {
		if observed.Observations[index].ID == "BUDGETED" {
			budgetObservation = &observed.Observations[index]
			break
		}
	}
	if budgetObservation == nil || budgetObservation.Budget == nil {
		t.Fatalf("expected budgeted observation, got %#v", observed.Observations)
	}
	rendered := renderSummary(observed)
	for _, want := range []string{"tasksWithBudget: `1`", "totalMaxRuntimeMinutes: `90`", "budget: maxRuntime=90m review=25m note=local-only"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected rendered summary to include %q:\n%s", want, rendered)
		}
	}

	if err := cmdHeartbeat([]string{"--ledger", ledger, "--interval", "0", "--count", "1", "--write-report", report, "--write-summary", summaryPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var heartbeat ObserveSummary
	if err := json.Unmarshal(data, &heartbeat); err != nil {
		t.Fatal(err)
	}
	if heartbeat.BudgetSummary.TasksWithBudget != 1 || heartbeat.BudgetSummary.TotalReviewBudgetMinutes != 25 {
		t.Fatalf("expected heartbeat report budget summary, got %#v", heartbeat.BudgetSummary)
	}
	summaryData, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(summaryData), "budget: maxRuntime=90m review=25m note=local-only") {
		t.Fatalf("expected heartbeat summary to include task budget:\n%s", string(summaryData))
	}
	if !strings.Contains(string(summaryData), "Budget Pressure") {
		t.Fatalf("expected heartbeat summary to include budget pressure:\n%s", string(summaryData))
	}
}

func TestBudgetPressureWarningsUseLocalLedgerTimestamps(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	runtimeWorker := filepath.Join(root, "worker-runtime")
	reviewWorker := filepath.Join(root, "worker-review")
	legacyWorker := filepath.Join(root, "worker-legacy")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/runtime", runtimeWorker, "HEAD")
	git(t, project, "worktree", "add", "-q", "-b", "codex/review", reviewWorker, "HEAD")
	git(t, project, "worktree", "add", "-q", "-b", "codex/legacy-budget-pressure", legacyWorker, "HEAD")

	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "RUNTIME",
		"--worktree", runtimeWorker,
		"--branch", "codex/runtime",
		"--max-runtime-minutes", "30",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "REVIEW",
		"--worktree", reviewWorker,
		"--branch", "codex/review",
		"--review-budget-minutes", "10",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "LEGACY", "--worktree", legacyWorker, "--branch", "codex/legacy-budget-pressure"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reviewWorker, "done.txt"), []byte("done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, reviewWorker, "add", ".")
	git(t, reviewWorker, "commit", "-q", "-m", "ready for review")
	if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "review", "--task-id", "REVIEW", "--status", "completed-unreviewed", "--note", "ready"}); err != nil {
		t.Fatal(err)
	}

	ledgerData, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	runtimeAt := time.Now().Add(-31 * time.Minute).Format(time.RFC3339)
	reviewAt := time.Now().Add(-9 * time.Minute).Format(time.RFC3339)
	for index := range ledgerData.Tasks {
		switch ledgerData.Tasks[index].ID {
		case "RUNTIME":
			ledgerData.Tasks[index].History[0]["at"] = runtimeAt
			ledgerData.Tasks[index].LastObservation["at"] = runtimeAt
		case "REVIEW":
			ledgerData.Tasks[index].History[len(ledgerData.Tasks[index].History)-1]["at"] = reviewAt
			ledgerData.Tasks[index].LastObservation["at"] = reviewAt
		}
	}
	if err := saveLedger(ledger, &ledgerData); err != nil {
		t.Fatal(err)
	}

	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if summary.BudgetPressure.EvidenceLabel != "local/static" {
		t.Fatalf("expected local/static budget pressure, got %#v", summary.BudgetPressure)
	}
	if summary.BudgetPressure.TasksExceeded != 1 || summary.BudgetPressure.TasksNearLimit != 1 || summary.BudgetPressure.TasksMissingBudget != 1 {
		t.Fatalf("unexpected budget pressure summary: %#v", summary.BudgetPressure)
	}
	byID := map[string]Observation{}
	for _, observation := range summary.Observations {
		byID[observation.ID] = observation
	}
	if byID["RUNTIME"].BudgetPressure == nil || byID["RUNTIME"].BudgetPressure.Status != "exceeded" {
		t.Fatalf("expected runtime budget exceeded, got %#v", byID["RUNTIME"].BudgetPressure)
	}
	if byID["REVIEW"].BudgetPressure == nil || byID["REVIEW"].BudgetPressure.Status != "near-limit" {
		t.Fatalf("expected review budget near-limit, got %#v", byID["REVIEW"].BudgetPressure)
	}
	if byID["LEGACY"].BudgetPressure == nil || byID["LEGACY"].BudgetPressure.Status != "missing" {
		t.Fatalf("expected legacy task missing budget pressure, got %#v", byID["LEGACY"].BudgetPressure)
	}
}

func TestIntegrationDirtyBlocksDispatch(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "unrelated.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if summary.OverallStatus != "blocked" {
		t.Fatalf("expected blocked dirty integration checkout, got %q", summary.OverallStatus)
	}
	if !summary.Integration.Dirty {
		t.Fatalf("expected integration dirty")
	}
}

func TestStaleTimeoutClassification(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/stale", worker, "HEAD")
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "STALE", "--worktree", worker, "--branch", "codex/stale"}); err != nil {
		t.Fatal(err)
	}
	ledgerData, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	ledgerData.Tasks[0].LastObservation["at"] = time.Now().Add(-30 * time.Minute).Format(time.RFC3339)
	if err := saveLedger(ledger, &ledgerData); err != nil {
		t.Fatal(err)
	}
	summary, err := observeWithOptions(ledger, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary.Observations[0].Status; got != "stale-needs-inspection" {
		t.Fatalf("expected stale task, got %q", got)
	}
	if summary.OverallStatus != "stale" {
		t.Fatalf("expected overall stale, got %q", summary.OverallStatus)
	}
}

func TestTerminalMergedTaskRequiresCleanupWhenWorktreeRemains(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/merged", worker, "HEAD")
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "MERGED", "--worktree", worker, "--branch", "codex/merged"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "merge", "--task-id", "MERGED", "--status", "merged", "--note", "merged but not cleaned"}); err != nil {
		t.Fatal(err)
	}
	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary.Observations[0].Status; got != "cleanup-needed" {
		t.Fatalf("expected cleanup-needed, got %q", got)
	}
	if summary.OverallStatus != "cleanup-needed" {
		t.Fatalf("expected overall cleanup-needed, got %q", summary.OverallStatus)
	}
}

func TestObserveRuntimeStatusReportCategories(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}

	activeWorker := filepath.Join(root, "active")
	dirtyWorker := filepath.Join(root, "dirty")
	reviewWorker := filepath.Join(root, "review")
	blockedWorker := filepath.Join(root, "blocked")
	cleanupWorker := filepath.Join(root, "cleanup")
	for _, worker := range []struct {
		path   string
		branch string
	}{
		{path: activeWorker, branch: "codex/active"},
		{path: dirtyWorker, branch: "codex/dirty"},
		{path: reviewWorker, branch: "codex/review"},
		{path: blockedWorker, branch: "codex/blocked"},
		{path: cleanupWorker, branch: "codex/cleanup"},
	} {
		git(t, project, "worktree", "add", "-q", "-b", worker.branch, worker.path, "HEAD")
	}

	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "ACTIVE", "--worktree", activeWorker, "--branch", "codex/active"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "PENDING", "--title", "Pending <setup>", "--pending-worktree-id", "pwt_runtime"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "DIRTY", "--worktree", dirtyWorker, "--branch", "codex/dirty"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "REVIEW", "--worktree", reviewWorker, "--branch", "codex/review"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "BLOCKED", "--worktree", blockedWorker, "--branch", "codex/expected"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "CLEANUP", "--worktree", cleanupWorker, "--branch", "codex/cleanup"}); err != nil {
		t.Fatal(err)
	}
	doneMissing := filepath.Join(root, "done-missing")
	if err := cmdRecordTask([]string{"--ledger", ledger, "--id", "DONE", "--worktree", doneMissing, "--branch", "codex/done"}); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dirtyWorker, "dirty.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reviewWorker, "review.txt"), []byte("review\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, reviewWorker, "add", "review.txt")
	git(t, reviewWorker, "commit", "-q", "-m", "review ready")

	if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "merge", "--task-id", "CLEANUP", "--status", "merged", "--note", "merged but not cleaned"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "cleanup", "--task-id", "DONE", "--status", "cleaned", "--note", "cleaned this cycle"}); err != nil {
		t.Fatal(err)
	}

	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	report := summary.RuntimeStatus
	if report.EvidenceLabel != "local/static" {
		t.Fatalf("expected local/static runtime report, got %#v", report)
	}
	if got := report.AvailableDispatchSlots; got != 0 {
		t.Fatalf("expected no available dispatch slots, got %d", got)
	}
	if len(report.ActiveWorkers) != 1 || report.ActiveWorkers[0].ID != "ACTIVE" {
		t.Fatalf("expected ACTIVE in activeWorkers, got %#v", report.ActiveWorkers)
	}
	if len(report.PendingSetup) != 1 || report.PendingSetup[0].ID != "PENDING" {
		t.Fatalf("expected PENDING in pendingSetup, got %#v", report.PendingSetup)
	}
	if report.PendingSetup[0].State.Setup != "pending-worktree-id" {
		t.Fatalf("expected pending setup state, got %#v", report.PendingSetup[0].State)
	}
	if len(report.DirtyUncommitted) != 1 || report.DirtyUncommitted[0].ID != "DIRTY" {
		t.Fatalf("expected DIRTY in dirtyUncommitted, got %#v", report.DirtyUncommitted)
	}
	if report.DirtyUncommitted[0].State.Diff != "dirty-uncommitted" {
		t.Fatalf("expected dirty diff state, got %#v", report.DirtyUncommitted[0].State)
	}
	if len(report.CompletedUnreviewed) != 1 || report.CompletedUnreviewed[0].ID != "REVIEW" {
		t.Fatalf("expected REVIEW in completedUnreviewed, got %#v", report.CompletedUnreviewed)
	}
	if state := report.CompletedUnreviewed[0].State; state.Diff != "clean-task-commit" || state.Review != "required" {
		t.Fatalf("expected clean commit review state, got %#v", state)
	}
	if len(report.Blockers) != 1 || report.Blockers[0].ID != "BLOCKED" {
		t.Fatalf("expected BLOCKED in blockers, got %#v", report.Blockers)
	}
	if len(report.CleanupNeeded) != 1 || report.CleanupNeeded[0].ID != "CLEANUP" {
		t.Fatalf("expected CLEANUP in cleanupNeeded, got %#v", report.CleanupNeeded)
	}
	if report.CleanupNeeded[0].State.Cleanup != "needed" {
		t.Fatalf("expected cleanup-needed state, got %#v", report.CleanupNeeded[0].State)
	}
	if len(report.RecentMergedOrCleaned) != 1 || report.RecentMergedOrCleaned[0].ID != "DONE" || report.RecentMergedOrCleaned[0].ObservedStatus != "cleaned" {
		t.Fatalf("expected DONE in recentMergedOrCleaned, got %#v", report.RecentMergedOrCleaned)
	}
	if summary.JobSummary.Acceptance.Accepted != 1 ||
		summary.JobSummary.Acceptance.Blocked != 1 ||
		summary.JobSummary.Acceptance.Reviewable != 1 ||
		summary.JobSummary.Acceptance.CleanupNeeded != 1 ||
		summary.JobSummary.Acceptance.AcceptedChangeRate != "100%" {
		t.Fatalf("expected acceptance summary to foreground accepted/reviewable/blocked work, got %#v", summary.JobSummary.Acceptance)
	}
	rendered := renderSummary(summary)
	for _, want := range []string{"## Runtime Status", "### Active Workers", "### Recent Merged Or Cleaned", "acceptedChangeRate: `100%`"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected rendered summary to include %q:\n%s", want, rendered)
		}
	}

	statusJSON := captureStdout(t, func() error {
		return cmdStatus([]string{"--ledger", ledger, "--json"})
	})
	var statusPayload struct {
		RuntimeStatus          RuntimeStatusReport    `json:"runtimeStatus"`
		DispatchRecommendation DispatchRecommendation `json:"dispatchRecommendation"`
		JobSummary             JobSummary             `json:"jobSummary"`
	}
	if err := json.Unmarshal([]byte(statusJSON), &statusPayload); err != nil {
		t.Fatalf("expected status JSON, got %q: %v", statusJSON, err)
	}
	if len(statusPayload.RuntimeStatus.CleanupNeeded) != 1 || len(statusPayload.RuntimeStatus.RecentMergedOrCleaned) != 1 {
		t.Fatalf("expected status JSON runtime categories, got %#v", statusPayload.RuntimeStatus)
	}
	if statusPayload.JobSummary.Acceptance.Accepted != 1 || statusPayload.JobSummary.Acceptance.AcceptedChangeRate != "100%" {
		t.Fatalf("expected status JSON acceptance summary, got %#v", statusPayload.JobSummary.Acceptance)
	}
	if !statusPayload.DispatchRecommendation.CapacityOnly || statusPayload.DispatchRecommendation.CapacityWarning == "" {
		t.Fatalf("expected dispatch capacity warning in status JSON, got %#v", statusPayload.DispatchRecommendation)
	}

	statusHTML := captureStdout(t, func() error {
		return cmdStatus([]string{"--ledger", ledger, "--html"})
	})
	for _, want := range []string{
		"<!doctype html>",
		"codex-orchestrator 本地静态状态页",
		"local/static evidence only",
		"集成区 / Integration",
		"活跃任务 / Active",
		"待 setup / Pending",
		"脏的未提交进度 / Dirty",
		"完成待审 / Review",
		"阻塞 / Blocked",
		"需要清理 / Cleanup",
		"最近合并/清理 / Recent",
		"派发槽",
		"证据标签 / Evidence Labels",
		"预算/审查压力 / Budget Pressure",
		"Pending &lt;setup&gt;",
		"id=PENDING",
		"pendingWorktreeId=pwt_runtime",
	} {
		if !strings.Contains(statusHTML, want) {
			t.Fatalf("expected status HTML to include %q:\n%s", want, statusHTML)
		}
	}
	if strings.Contains(statusHTML, "Pending <setup>") {
		t.Fatalf("expected status HTML to escape task title:\n%s", statusHTML)
	}
	statusHTMLPath := filepath.Join(root, "status.html")
	statusSummaryPath := filepath.Join(root, "status.md")
	if err := cmdStatus([]string{"--ledger", ledger, "--write-html", statusHTMLPath, "--write-summary", statusSummaryPath}); err != nil {
		t.Fatal(err)
	}
	writtenHTML, err := os.ReadFile(statusHTMLPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(writtenHTML), "codex-orchestrator 本地静态状态页") {
		t.Fatalf("expected written status HTML, got:\n%s", string(writtenHTML))
	}
	writtenSummary, err := os.ReadFile(statusSummaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(writtenSummary), "## Runtime Status") {
		t.Fatalf("expected written status summary, got:\n%s", string(writtenSummary))
	}
	writtenJSON, err := os.ReadFile(filepath.Join(root, "status.json"))
	if err != nil {
		t.Fatal(err)
	}
	var writtenPayload struct {
		RuntimeStatus          RuntimeStatusReport    `json:"runtimeStatus"`
		DispatchRecommendation DispatchRecommendation `json:"dispatchRecommendation"`
	}
	if err := json.Unmarshal(writtenJSON, &writtenPayload); err != nil {
		t.Fatalf("expected written status JSON, got %q: %v", string(writtenJSON), err)
	}
	if len(writtenPayload.RuntimeStatus.CleanupNeeded) != 1 || !writtenPayload.DispatchRecommendation.CapacityOnly {
		t.Fatalf("expected synchronized status JSON payload, got %#v", writtenPayload)
	}
	if err := cmdStatus([]string{"--ledger", ledger, "--json", "--html"}); err == nil {
		t.Fatal("expected mutually exclusive JSON/HTML status flags to fail")
	}
}

func TestStatusIncludesPackageSummary(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "PKG-ACTIVE",
		"--title", "Package active worker",
		"--package-id", "PKG-CHECKOUT",
		"--pending-worktree-id", "pwt_pkg_active",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "PKG-BLOCKED",
		"--title", "Package blocked worker",
		"--package-id", "PKG-CHECKOUT",
		"--pending-worktree-id", "pwt_pkg_blocked",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "blocker", "--task-id", "PKG-BLOCKED", "--status", "blocked", "--note", "needs owner input"}); err != nil {
		t.Fatal(err)
	}
	reviewFile := filepath.Join(root, "pi-review.md")
	if err := os.WriteFile(reviewFile, []byte("Verdict: pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdReviewImport([]string{"--ledger", ledger, "--package-id", "PKG-CHECKOUT", "--reviewer", "pi", "--file", reviewFile, "--task-id", "PKG-ACTIVE", "--status", "passed"}); err != nil {
		t.Fatal(err)
	}

	stored, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Tasks[0].PackageID != "PKG-CHECKOUT" {
		t.Fatalf("expected task package id to be recorded, got %#v", stored.Tasks[0])
	}

	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if summary.PackageSummary.Total != 1 || len(summary.PackageSummary.Rows) != 1 {
		t.Fatalf("expected one package summary row, got %#v", summary.PackageSummary)
	}
	pkg := summary.PackageSummary.Rows[0]
	if pkg.ID != "PKG-CHECKOUT" || pkg.Status != "blocked" || pkg.TaskCount != 2 {
		t.Fatalf("expected blocked package row, got %#v", pkg)
	}
	if !containsString(pkg.ActiveTaskIDs, "PKG-ACTIVE") || !containsString(pkg.BlockedTaskIDs, "PKG-BLOCKED") {
		t.Fatalf("expected active and blocked task ids, got %#v", pkg)
	}
	if pkg.ProgressLabel != "0/2 worker 已收口" || !strings.Contains(pkg.HumanSummary, "1 个阻塞") || pkg.ReviewStatus != "pi:passed" {
		t.Fatalf("expected package dashboard fields, got %#v", pkg)
	}

	statusJSON := captureStdout(t, func() error {
		return cmdStatus([]string{"--ledger", ledger, "--json"})
	})
	var statusPayload struct {
		PackageSummary PackageSummary `json:"packageSummary"`
		JobSummary     JobSummary     `json:"jobSummary"`
	}
	if err := json.Unmarshal([]byte(statusJSON), &statusPayload); err != nil {
		t.Fatalf("expected status JSON, got %q: %v", statusJSON, err)
	}
	if len(statusPayload.PackageSummary.Rows) != 1 || statusPayload.PackageSummary.Rows[0].ID != "PKG-CHECKOUT" {
		t.Fatalf("expected status JSON package summary, got %#v", statusPayload.PackageSummary)
	}
	if len(statusPayload.JobSummary.Rows) != 2 || statusPayload.JobSummary.Rows[0].PackageID != "PKG-CHECKOUT" {
		t.Fatalf("expected job rows to include package id, got %#v", statusPayload.JobSummary.Rows)
	}

	rendered := renderSummary(summary)
	if !strings.Contains(rendered, "## 当前进度") || !strings.Contains(rendered, "当前主线: Pkg Checkout") || !strings.Contains(rendered, "派发模式: active：可以") || !strings.Contains(rendered, "需要你处理: 有 1 个阻塞项") {
		t.Fatalf("expected human-readable package progress in Markdown:\n%s", rendered)
	}
	if !strings.Contains(rendered, "## Package Summary") || !strings.Contains(rendered, "PKG-CHECKOUT") || !strings.Contains(rendered, "0/2 worker 已收口") || !strings.Contains(rendered, "pi:passed") {
		t.Fatalf("expected package summary in Markdown:\n%s", rendered)
	}
	statusHTML := captureStdout(t, func() error {
		return cmdStatus([]string{"--ledger", ledger, "--html"})
	})
	if !strings.Contains(statusHTML, "当前进度") || !strings.Contains(statusHTML, "Pkg Checkout") || !strings.Contains(statusHTML, "派发模式") || !strings.Contains(statusHTML, "active：可以") || !strings.Contains(statusHTML, "需要你处理") {
		t.Fatalf("expected human-readable package progress in HTML:\n%s", statusHTML)
	}
	if !strings.Contains(statusHTML, "功能包 / Packages") || !strings.Contains(statusHTML, "PKG-CHECKOUT") || !strings.Contains(statusHTML, "0/2 worker 已收口") || !strings.Contains(statusHTML, "external review: pi:passed") {
		t.Fatalf("expected package summary in HTML:\n%s", statusHTML)
	}

	unknownSummary := buildPackageSummary(
		[]Task{{ID: "PKG-REJECTED", PackageID: "PKG-UNKNOWN", Status: "rejected"}},
		[]Observation{{ID: "PKG-REJECTED", Status: "rejected", LastUpdatedAt: "2026-06-12T10:00:00+08:00"}},
		nil,
	)
	if len(unknownSummary.Rows) != 1 || unknownSummary.Rows[0].Status != "attention-needed" || !containsString(unknownSummary.Rows[0].OtherTaskIDs, "PKG-REJECTED") {
		t.Fatalf("expected unknown package task status to need attention, got %#v", unknownSummary.Rows)
	}
}

func TestLegacyTerminalUngroupedTasksDoNotTripLaneGuard(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "LEGACY-CLEANED",
		"--title", "Legacy cleaned task",
		"--pending-worktree-id", "pwt_legacy",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "cleanup", "--task-id", "LEGACY-CLEANED", "--status", "cleaned", "--note", "old task cleaned before package ids existed"}); err != nil {
		t.Fatal(err)
	}

	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if summary.PackageLaneGuard.Status != "passed" || len(summary.PackageLaneGuard.Warnings) != 0 {
		t.Fatalf("expected legacy terminal task to be ignored by lane guard, got %#v", summary.PackageLaneGuard)
	}
	if summary.JobSummary.LegacyTerminalUngrouped != 1 || len(summary.JobSummary.VisibleRows) != 0 {
		t.Fatalf("expected legacy task to be hidden from visible rows, got %#v", summary.JobSummary)
	}
	rendered := renderSummary(summary)
	if !strings.Contains(rendered, "legacyTerminalUngrouped") {
		t.Fatalf("expected rendered status to explain hidden legacy rows:\n%s", rendered)
	}

	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "UNGROUPED-ACTIVE",
		"--title", "Ungrouped active task",
		"--pending-worktree-id", "pwt_active",
	}); err != nil {
		t.Fatal(err)
	}
	summary, err = observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if summary.PackageLaneGuard.Status != "warning" || summary.JobSummary.UngroupedNonTerminal != 1 {
		t.Fatalf("expected active ungrouped task to warn, got guard=%#v jobs=%#v", summary.PackageLaneGuard, summary.JobSummary)
	}
}

func TestContextPackWritesCompactResumeState(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project, "--write-templates"}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/context-worker", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "CTX-WORKER",
		"--package-id", "PKG-CONTEXT",
		"--worktree", worker,
		"--branch", "codex/context-worker",
		"--gate", "go test ./...",
	}); err != nil {
		t.Fatal(err)
	}
	contextPath := filepath.Join(project, ".codex-orchestrator", "context.md")
	reportPath := filepath.Join(project, ".codex-orchestrator", "context.json")
	out := captureStdout(t, func() error {
		return cmdContext([]string{"--repo", project, "--ledger", ledger, "--write-file", contextPath, "--write-report", reportPath})
	})
	if !strings.Contains(out, "Context pack:") {
		t.Fatalf("expected context command to print written path, got %q", out)
	}
	data, err := os.ReadFile(contextPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"# codex-orchestrator context", "## Contract Policy", "## Restart Policy", "## Subjective Rubric", "PKG-CONTEXT"} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected context markdown to contain %q, got:\n%s", want, text)
		}
	}
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report ContextPackReport
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.EvidenceLabel != "local/static" || report.Counts["active"] != 1 || len(report.SubjectiveRubric) == 0 {
		t.Fatalf("unexpected context report: %#v", report)
	}
}

func TestPreflightReportsHandsOffReadinessWarnings(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}

	out := captureStdout(t, func() error {
		return cmdPreflight([]string{"--ledger", ledger, "--json"})
	})
	var report PreflightReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("expected preflight JSON, got %q: %v", out, err)
	}
	if report.Status != "warning" || report.EvidenceLabel != "local/static" {
		t.Fatalf("expected local/static warning preflight, got %#v", report)
	}
	checks := map[string]PreflightCheck{}
	for _, check := range report.Checks {
		checks[check.Name] = check
	}
	for _, name := range []string{"repo-git", "ledger", "heartbeat-gap", "watchdog", "project-map", "thread-map", "concepts", "inbox", "package-lane", "external-review-policy"} {
		if _, ok := checks[name]; !ok {
			t.Fatalf("expected preflight check %q in %#v", name, report.Checks)
		}
	}
	if checks["watchdog"].Status != "warning" || checks["heartbeat-gap"].Status != "warning" {
		t.Fatalf("expected watchdog and heartbeat warnings, got watchdog=%#v heartbeat=%#v", checks["watchdog"], checks["heartbeat-gap"])
	}

	reportPath := filepath.Join(root, "preflight.json")
	summaryPath := filepath.Join(root, "preflight.md")
	if err := cmdPreflight([]string{"--ledger", ledger, "--write-report", reportPath, "--write-summary", summaryPath}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(reportPath); err != nil {
		t.Fatalf("expected preflight JSON report: %v", err)
	}
	data, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "codex-orchestrator preflight") || !strings.Contains(string(data), "watchdog") {
		t.Fatalf("expected preflight summary, got:\n%s", string(data))
	}
	if err := cmdPreflight([]string{"--ledger", ledger, "--fail-on-warning"}); err == nil {
		t.Fatal("expected --fail-on-warning to fail on warning status")
	}
	if err := cmdPreflight([]string{"--ledger", ledger, "--stale-after", "-1s"}); err == nil {
		t.Fatal("expected negative --stale-after to fail")
	}
}

func TestHealthAggregatesPreflightAndWatchdog(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}

	out := captureStdout(t, func() error {
		return cmdHealth([]string{"--repo", project, "--ledger", ledger, "--json"})
	})
	var report HealthReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("expected health JSON, got %q: %v", out, err)
	}
	if report.Status != "warning" || report.EvidenceLabel != "local/static" {
		t.Fatalf("expected local/static warning health, got %#v", report)
	}
	if report.Preflight == nil || report.Watchdog == nil {
		t.Fatalf("expected health to embed preflight and watchdog, got %#v", report)
	}
	checks := map[string]PreflightCheck{}
	for _, check := range report.Checks {
		checks[check.Name] = check
	}
	for _, name := range []string{"integration", "runtime-queue", "dispatch", "preflight", "watchdog", "project-map", "thread-map", "concepts", "inbox", "trust-risk"} {
		if _, ok := checks[name]; !ok {
			t.Fatalf("expected health check %q in %#v", name, report.Checks)
		}
	}
	if checks["watchdog"].Status != "warning" {
		t.Fatalf("expected missing watchdog warning, got %#v", checks["watchdog"])
	}

	reportPath := filepath.Join(root, "health.json")
	summaryPath := filepath.Join(root, "health.md")
	if err := cmdHealth([]string{"--repo", project, "--ledger", ledger, "--write-report", reportPath, "--write-summary", summaryPath}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(reportPath); err != nil {
		t.Fatalf("expected health JSON report: %v", err)
	}
	data, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "codex-orchestrator health") || !strings.Contains(string(data), "watchdog") {
		t.Fatalf("expected health summary, got:\n%s", string(data))
	}
	if err := cmdHealth([]string{"--repo", project, "--ledger", ledger, "--fail-on-warning"}); err == nil {
		t.Fatal("expected --fail-on-warning to fail on warning status")
	}
	if err := cmdHealth([]string{"--repo", project, "--ledger", ledger, "--stale-after", "-1s"}); err == nil {
		t.Fatal("expected negative --stale-after to fail")
	}
}

func TestPackageSummaryReviewPolicyLaneGuardAndTimeline(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"PKG-A", "PKG-B", "PKG-C"} {
		if err := cmdRecordTask([]string{
			"--ledger", ledger,
			"--id", id,
			"--package-id", "PKG-CHECKOUT",
			"--pending-worktree-id", "pwt_" + strings.ToLower(id),
		}); err != nil {
			t.Fatal(err)
		}
		if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "cleanup", "--task-id", id, "--status", "cleaned", "--note", "package task cleaned"}); err != nil {
			t.Fatal(err)
		}
	}

	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.PackageSummary.Rows) != 1 {
		t.Fatalf("expected one package row, got %#v", summary.PackageSummary.Rows)
	}
	row := summary.PackageSummary.Rows[0]
	if !row.ReviewRequired || row.ReviewDecision != "one-reviewer" || row.ReviewNextAction == "" {
		t.Fatalf("expected package review requirement, got %#v", row)
	}
	if row.Status != "review-needed" {
		t.Fatalf("expected cleaned package to remain review-needed until external review is recorded, got %#v", row)
	}
	if summary.PackageLaneGuard.Status != "warning" || !strings.Contains(summary.PackageLaneGuard.RecommendedAction, "PKG-CHECKOUT") {
		t.Fatalf("expected lane guard warning for current package slot discipline, got %#v", summary.PackageLaneGuard)
	}
	if len(summary.Timeline) == 0 {
		t.Fatalf("expected timeline items, got %#v", summary.Timeline)
	}
	rendered := renderSummary(summary)
	for _, want := range []string{"## Package Lane Guard", "## Timeline", "one-reviewer", "Generate a package review pack"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected rendered summary to include %q:\n%s", want, rendered)
		}
	}
	statusSummaryPath := filepath.Join(root, "status.md")
	if err := cmdStatus([]string{"--ledger", ledger, "--write-summary", statusSummaryPath}); err != nil {
		t.Fatal(err)
	}
	statusSummaryData, err := os.ReadFile(statusSummaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(statusSummaryData), "## Preflight") {
		t.Fatalf("expected status summary to include preflight:\n%s", string(statusSummaryData))
	}

	statusJSON := captureStdout(t, func() error {
		return cmdStatus([]string{"--ledger", ledger, "--json"})
	})
	var payload struct {
		PackageSummary   PackageSummary   `json:"packageSummary"`
		PackageLaneGuard PackageLaneGuard `json:"packageLaneGuard"`
		Preflight        *PreflightReport `json:"preflight"`
		Timeline         []TimelineItem   `json:"timeline"`
	}
	if err := json.Unmarshal([]byte(statusJSON), &payload); err != nil {
		t.Fatalf("expected status JSON, got %q: %v", statusJSON, err)
	}
	if payload.Preflight == nil || len(payload.Timeline) == 0 || payload.PackageLaneGuard.Status == "" || !payload.PackageSummary.Rows[0].ReviewRequired {
		t.Fatalf("expected status JSON to expose new surfaces, got %#v", payload)
	}

	if packageReviewRisk(PackageStatusItem{ID: "preview-dashboard", TaskCount: 1}) != "low" {
		t.Fatal("expected preview package not to be promoted by bare pre substring")
	}
	if packageReviewRisk(PackageStatusItem{ID: "pre-prod-readback", TaskCount: 1}) != "high" {
		t.Fatal("expected pre-prod package to be high risk")
	}
	if statusClass("ready") != "ok" || statusClass("passed") != "ok" || statusClass("warning") != "warn" {
		t.Fatalf("expected status class mappings, got ready=%q passed=%q warning=%q", statusClass("ready"), statusClass("passed"), statusClass("warning"))
	}
}

func TestStatusAtAGlanceLinesCoverAttentionBranches(t *testing.T) {
	dirty := ObserveSummary{
		Integration: IntegrationState{Dirty: true},
		JobSummary:  JobSummary{Total: 1},
		RuntimeStatus: RuntimeStatusReport{
			AvailableDispatchSlots: 1,
			MaxConcurrency:         2,
		},
	}
	dirtyLines := strings.Join(statusAtAGlanceLines(dirty), "\n")
	if !strings.Contains(dirtyLines, "集成区有未提交变化") || strings.Contains(dirtyLines, "建议动作:") {
		t.Fatalf("expected dirty status without recommendation line, got:\n%s", dirtyLines)
	}

	activeMissed := ObserveSummary{
		Integration: IntegrationState{},
		HeartbeatStatus: &HeartbeatStatus{
			Status:              "missed",
			Gap:                 "5h0m0s",
			EstimatedMissedRuns: 14,
		},
		ReviewPressure: ReviewPressure{
			Active:       1,
			PendingSetup: 1,
		},
		RuntimeStatus: RuntimeStatusReport{
			AvailableDispatchSlots: 0,
			MaxConcurrency:         2,
		},
		RecommendedActions: []string{"Active tasks are within concurrency limit; continue monitoring."},
	}
	activeLines := strings.Join(statusAtAGlanceLines(activeMissed), "\n")
	for _, want := range []string{"heartbeat 可能漏跑", "派发模式: active：可以", "正在跑: active=1，pending setup=1", "等待当前 worker", "不要为了填满并发槽派无关模块任务", "需要你处理: 无。"} {
		if !strings.Contains(activeLines, want) {
			t.Fatalf("expected at-a-glance lines to include %q, got:\n%s", want, activeLines)
		}
	}
	if strings.Contains(activeLines, "建议动作:") || strings.Contains(activeLines, "并发槽已满") {
		t.Fatalf("expected human-facing lines to hide machine dispatch-slot jargon, got:\n%s", activeLines)
	}
}

func TestStatusLoadsRepoHeartbeatReportIntoHumanSummary(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Join(project, defaultStateDir)
	report := ObserveSummary{
		ObservedAt: "2026-06-12T18:00:00+08:00",
		HeartbeatStatus: &HeartbeatStatus{
			EvidenceLabel:       "local/static",
			Status:              "missed",
			CurrentHeartbeatAt:  "2026-06-12T18:00:00+08:00",
			ExpectedInterval:    "20m0s",
			MissedAfter:         "45m0s",
			Gap:                 "4h25m31s",
			EstimatedMissedRuns: 12,
			Note:                "Possible missed heartbeat.",
		},
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "heartbeat-report.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	summary, err := observeWithOptions(ledger, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if summary.HeartbeatStatus == nil || summary.HeartbeatStatus.Status != "missed" {
		t.Fatalf("expected observe/status to load repo heartbeat report, got %#v", summary.HeartbeatStatus)
	}
	loaded, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	rendered := renderStatusHTML(summary, loaded, ledger)
	for _, want := range []string{"heartbeat 漏跑提示", "gap=4h25m31s", "estimatedMissedRuns=12", "heartbeat / watchdog"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected status HTML to include %q:\n%s", want, rendered)
		}
	}
}

func TestHumanProgressSummaryBranches(t *testing.T) {
	if got := humanIdentifier("TF-PRE-STAFF_RBAC-API-LOCAL"); got != "Staff RBAC API" {
		t.Fatalf("expected humanized identifier, got %q", got)
	}
	if got := humanIdentifier("TF-PRE-LOCAL"); got != "TF-PRE-LOCAL" {
		t.Fatalf("expected all-filtered identifier to fall back to raw id, got %q", got)
	}
	if got := humanStatusLabel("cleanup-needed"); got != "待清理" {
		t.Fatalf("expected cleanup label, got %q", got)
	}
	if got := humanObservationNote(RuntimeStatusItem{State: LocalTaskState{Diff: "clean-no-task-commit"}}); got != "worker 已创建，但还没有可验收 commit" {
		t.Fatalf("expected clean-no-task-commit human note, got %q", got)
	}

	dirty := buildHumanProgressSummary(ObserveSummary{
		Integration: IntegrationState{Dirty: true},
		RuntimeStatus: RuntimeStatusReport{
			EvidenceLabel: "local/static",
		},
	})
	if dirty.Headline != "本地有未分类改动" || !strings.Contains(dirty.NextStep, "先区分业务代码改动") {
		t.Fatalf("expected dirty repo branch, got %#v", dirty)
	}

	review := buildHumanProgressSummary(ObserveSummary{
		ReviewPressure: ReviewPressure{ReviewNeeded: 1},
		RuntimeStatus: RuntimeStatusReport{
			EvidenceLabel: "proxy",
		},
	})
	if review.Headline != "有 worker 等待验收" || !strings.Contains(strings.Join(review.Risks, "\n"), "不要自动把它当成 direct") {
		t.Fatalf("expected review-needed branch and guarded non-local evidence wording, got %#v", review)
	}

	cleanup := buildHumanProgressSummary(ObserveSummary{
		ReviewPressure: ReviewPressure{CleanupNeeded: 1},
	})
	if cleanup.Headline != "有已收口任务待清理" || !strings.Contains(cleanup.NextStep, "cleanup") {
		t.Fatalf("expected cleanup branch, got %#v", cleanup)
	}

	empty := buildHumanProgressSummary(ObserveSummary{})
	if empty.Headline != "当前空闲" || empty.CurrentLane != "暂无功能包" {
		t.Fatalf("expected empty ledger branch, got %#v", empty)
	}

	lane := currentLaneName(ObserveSummary{
		PackageSummary: PackageSummary{Rows: []PackageStatusItem{
			{ID: "staff-rbac-old-review", Status: "review-needed", TaskCount: 4, LatestUpdatedAt: "2026-06-12T08:00:00+08:00"},
			{ID: "pre-web-runtime-rewrite-unblock", Status: "active", TaskCount: 1, LatestUpdatedAt: "2026-06-12T09:00:00+08:00"},
		}},
	})
	if !strings.Contains(lane, "Web Runtime Rewrite Unblock") || strings.Contains(lane, "Staff") {
		t.Fatalf("expected current lane to prefer active package over old review debt, got %q", lane)
	}

	split := PackageSummary{Rows: []PackageStatusItem{
		{ID: "staff-rbac-old-review", Status: "review-needed", TaskCount: 4, LatestUpdatedAt: "2026-06-12T08:00:00+08:00"},
		{ID: "pre-web-runtime-rewrite-unblock", Status: "active", TaskCount: 1, LatestUpdatedAt: "2026-06-12T09:00:00+08:00"},
	}}
	current, ok := selectCurrentPackageLane(split.Rows)
	if !ok || current.ID != "pre-web-runtime-rewrite-unblock" {
		t.Fatalf("expected active current lane, got row=%#v ok=%t", current, ok)
	}
	split.CurrentLane = optionalPackageStatusItem(current, ok)
	split.HistoricalReviewDebt = packageRowsWithStatusExcept(split.Rows, "review-needed", current.ID)
	if split.CurrentLane == nil || split.CurrentLane.ID != "pre-web-runtime-rewrite-unblock" || len(split.HistoricalReviewDebt) != 1 || split.HistoricalReviewDebt[0].ID != "staff-rbac-old-review" {
		t.Fatalf("expected current lane and historical review debt split, got %#v", split)
	}

	rec := buildDispatchRecommendation(
		"active",
		IntegrationState{},
		ReviewPressure{Active: 1, AvailableSlots: 1},
		split,
		PackageLaneGuard{EvidenceLabel: "local/static", Status: "warning", CurrentPackageID: "pre-web-runtime-rewrite-unblock"},
		nil,
	)
	if rec.Recommended || rec.Reason != "active or pending worker exists" || !strings.Contains(rec.NextAction, "current package worker") {
		t.Fatalf("expected active worker to suppress filler dispatch, got %#v", rec)
	}
}

func TestCampaignDispatchRecommendationSelectsNamedRemainingPackage(t *testing.T) {
	packages := PackageSummary{Rows: []PackageStatusItem{{ID: "F4", Status: "cleaned"}}}
	campaign := &CampaignState{
		ID:                "G2",
		Outcome:           "finish all G2 packages",
		Authority:         "select the next named G2 package",
		Status:            "active",
		ExitCriteria:      []string{"all named packages are terminal"},
		CurrentPackageID:  "F4",
		RemainingPackages: []string{"F4", "G2-NEXT"},
	}
	rec := buildDispatchRecommendation(
		"active",
		IntegrationState{},
		ReviewPressure{AvailableSlots: 1},
		packages,
		PackageLaneGuard{EvidenceLabel: "local/static", Status: "passed"},
		campaign,
	)
	if !rec.Recommended || rec.CurrentPackageID != "G2-NEXT" || !strings.Contains(rec.NextAction, "G2-NEXT") {
		t.Fatalf("expected campaign-bound next-package recommendation, got %#v", rec)
	}
	ledger := Ledger{DispatchMode: "active", Campaign: campaign}
	status, actions := summarizeObservations(ledger, IntegrationState{}, map[string]int{}, ReviewPressure{AvailableSlots: 1}, packages)
	if status != "campaign-switch-ready" || len(actions) != 1 || !strings.Contains(actions[0], "G2-NEXT") {
		t.Fatalf("expected campaign-switch-ready overall status, got status=%q actions=%#v", status, actions)
	}
}

func TestCampaignDispatchRecommendationStopsWithoutNamedPackage(t *testing.T) {
	campaign := &CampaignState{
		ID:               "G2",
		Outcome:          "finish all G2 packages",
		Authority:        "select the next named G2 package",
		Status:           "active",
		ExitCriteria:     []string{"all named packages are terminal"},
		CurrentPackageID: "F4",
	}
	packages := PackageSummary{Rows: []PackageStatusItem{{ID: "F4", Status: "cleaned"}}}
	rec := buildDispatchRecommendation(
		"active",
		IntegrationState{},
		ReviewPressure{AvailableSlots: 1},
		packages,
		PackageLaneGuard{EvidenceLabel: "local/static", Status: "passed"},
		campaign,
	)
	if rec.Recommended || rec.CurrentPackageID != "" || !strings.Contains(rec.Reason, "no dispatchable named package") {
		t.Fatalf("expected campaign decision gate, got %#v", rec)
	}
}

func TestIntegrationStateDirOnlyAndDrainSlotDisplay(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	stateDir := filepath.Join(project, defaultStateDir)
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "status.md"), []byte("local status\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	integration := inspectIntegration(project)
	if integration.Dirty || !integration.StateDirChanges || !integration.StateDirOnly {
		t.Fatalf("expected state-dir-only integration state, got %#v", integration)
	}
	if integration.BusinessGitStatus != "" || !strings.Contains(integration.StateDirStatus, defaultStateDir) {
		t.Fatalf("expected state dir status separated from business status, got %#v", integration)
	}
	summary := ObserveSummary{
		DispatchMode: "drain",
		Integration:  integration,
		RuntimeStatus: RuntimeStatusReport{
			EvidenceLabel:          "local/static",
			AvailableDispatchSlots: 2,
			MaxConcurrency:         2,
		},
	}
	label, className := dispatchSlotDisplay(summary)
	if label != "队列已停，不派发" || className != "ok" {
		t.Fatalf("expected terminal drain dispatch slot label, got label=%q class=%q", label, className)
	}
	activeDrain := summary
	activeDrain.ReviewPressure.Active = 1
	label, className = dispatchSlotDisplay(activeDrain)
	if !strings.Contains(label, "排空中，不派发") || className != "warn" {
		t.Fatalf("expected active drain dispatch slot warning, got label=%q class=%q", label, className)
	}
	if got := humanDispatchModeLabel("drain"); got != "drain / 只收口，不派发" {
		t.Fatalf("expected human drain label, got %q", got)
	}
	progress := buildHumanProgressSummary(summary)
	if progress.Headline != "队列已停，不再派发" || !strings.Contains(progress.NextStep, "run-mode=drain") {
		t.Fatalf("expected terminal drain human summary, got %#v", progress)
	}
	closedRow := PackageStatusItem{
		ID:        "customer-ordering-coupon-checkout",
		Status:    "cleaned",
		TaskCount: 2,
		Counts:    map[string]int{"cleaned": 2},
	}
	applyPackageCloseoutHint(&closedRow)
	closedRow.HumanSummary = packageHumanSummary(closedRow)
	if closedRow.CloseoutStatus != "candidate-closed" || !strings.Contains(closedRow.HumanSummary, "候选收口") {
		t.Fatalf("expected candidate package closeout, got %#v", closedRow)
	}
	closedProgress := buildHumanProgressSummary(ObserveSummary{
		JobSummary:     JobSummary{Total: 2},
		PackageSummary: PackageSummary{CurrentLane: &closedRow, Rows: []PackageStatusItem{closedRow}},
	})
	if !strings.Contains(closedProgress.NextStep, "record package closed/no-next") {
		t.Fatalf("expected closeout next step, got %#v", closedProgress)
	}
	if got := humanDispatchModeExplanation("paused"); !strings.Contains(got, "暂停编排") || !strings.Contains(got, "不派发") {
		t.Fatalf("expected human paused explanation, got %q", got)
	}
	risks := strings.Join(humanRiskLines(summary), "\n")
	for _, want := range []string{defaultStateDir + "/ 有本地编排状态变化", "run-mode=drain", "不应该继续派发"} {
		if !strings.Contains(risks, want) {
			t.Fatalf("expected risk %q in:\n%s", want, risks)
		}
	}
}

func TestObserveBlockedPendingSetupAndDrainMode(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := cmdDispatchRecord([]string{
		"--ledger", ledger,
		"--task-id", "SETUP-FAILED",
		"--pending-worktree-id", "pwt_failed",
		"--branch", "codex/setup-failed",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdAppendEvent([]string{
		"--ledger", ledger,
		"--type", "setup",
		"--task-id", "SETUP-FAILED",
		"--status", "blocked",
		"--note", "fatal: invalid reference",
	}); err != nil {
		t.Fatal(err)
	}
	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.RuntimeStatus.PendingSetup) != 0 {
		t.Fatalf("blocked setup failure must not remain pending setup: %#v", summary.RuntimeStatus.PendingSetup)
	}
	if len(summary.RuntimeStatus.Blockers) != 1 || summary.RuntimeStatus.Blockers[0].ID != "SETUP-FAILED" {
		t.Fatalf("expected setup failure in blockers, got %#v", summary.RuntimeStatus.Blockers)
	}
	if summary.RuntimeStatus.Blockers[0].State.Setup != "blocked" {
		t.Fatalf("expected blocked setup state, got %#v", summary.RuntimeStatus.Blockers[0].State)
	}

	ledgerData, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	ledgerData.Tasks = nil
	if err := saveLedger(ledger, &ledgerData); err != nil {
		t.Fatal(err)
	}
	if err := cmdRunModeSet([]string{"--ledger", ledger, "--dispatch-mode", "drain", "--note", "finish current batch only"}); err != nil {
		t.Fatal(err)
	}
	summary, err = observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if summary.DispatchMode != "drain" {
		t.Fatalf("expected drain dispatch mode, got %q", summary.DispatchMode)
	}
	if summary.OverallStatus != "dispatch-draining" {
		t.Fatalf("expected dispatch-draining status, got %q actions=%v", summary.OverallStatus, summary.RecommendedActions)
	}
	if strings.Contains(strings.Join(summary.RecommendedActions, "\n"), "dispatch the next safe roadmap task") {
		t.Fatalf("drain mode should not recommend dispatch, got %v", summary.RecommendedActions)
	}
}

func TestHeartbeatReportsMissedWakeupGap(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	events := eventsPathForLedger(ledger)
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := appendEvent(events, map[string]any{
		"at":     time.Now().Add(-5 * time.Hour).Format(time.RFC3339),
		"type":   "heartbeat",
		"status": "quiet",
		"note":   "old heartbeat",
	}); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(root, "heartbeat-report.json")
	if err := cmdHeartbeat([]string{
		"--ledger", ledger,
		"--events", events,
		"--interval", "20m",
		"--missed-after", "45m",
		"--count", "1",
		"--write-report", reportPath,
		"--json",
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var summary ObserveSummary
	if err := json.Unmarshal(data, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.HeartbeatStatus == nil {
		t.Fatal("expected heartbeat status in report")
	}
	if summary.HeartbeatStatus.Status != "missed" {
		t.Fatalf("expected missed heartbeat status, got %#v", summary.HeartbeatStatus)
	}
	if summary.HeartbeatStatus.EstimatedMissedRuns < 1 {
		t.Fatalf("expected estimated missed runs, got %#v", summary.HeartbeatStatus)
	}
}

func TestObserveJobSummaryAndProjectMap(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := os.MkdirAll(filepath.Join(project, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "CODEBASE_MAP.md"), []byte("# Codebase map\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project, ".codex-orchestrator"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".codex-orchestrator", "thread-map.md"), []byte("# Thread Map\n\nRouter\nInbox\nPulse\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".codex-orchestrator", "concepts.md"), []byte("# Concepts\n\nGlossary\nDecisions\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".codex-orchestrator", "inbox.md"), []byte("# Inbox\n\nIntake\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	worker := filepath.Join(root, "worker")
	git(t, project, "worktree", "add", "-q", "-b", "codex/status", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "STATUS-ROW",
		"--title", "Status row",
		"--worktree", worker,
		"--branch", "codex/status",
	}); err != nil {
		t.Fatal(err)
	}

	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if summary.JobSummary.EvidenceLabel != "local/static" || summary.JobSummary.Total != 1 {
		t.Fatalf("expected local/static one-job summary, got %#v", summary.JobSummary)
	}
	if len(summary.JobSummary.Rows) != 1 || summary.JobSummary.Rows[0].ID != "STATUS-ROW" || summary.JobSummary.Rows[0].Title != "Status row" {
		t.Fatalf("expected job summary row, got %#v", summary.JobSummary.Rows)
	}
	if summary.JobSummary.Counts["active"] != 1 {
		t.Fatalf("expected active job count, got %#v", summary.JobSummary.Counts)
	}
	if summary.ProjectMap.Status != "present" || summary.ProjectMap.Path != filepath.Join("docs", "CODEBASE_MAP.md") {
		t.Fatalf("expected detected project map, got %#v", summary.ProjectMap)
	}
	if summary.ThreadMap.Status != "present" || summary.ThreadMap.Path != filepath.Join(".codex-orchestrator", "thread-map.md") {
		t.Fatalf("expected detected thread map, got %#v", summary.ThreadMap)
	}
	if summary.Concepts.Status != "present" || summary.Concepts.Path != filepath.Join(".codex-orchestrator", "concepts.md") {
		t.Fatalf("expected detected concepts, got %#v", summary.Concepts)
	}
	if summary.Inbox.Status != "present" || summary.Inbox.Path != filepath.Join(".codex-orchestrator", "inbox.md") {
		t.Fatalf("expected detected inbox, got %#v", summary.Inbox)
	}
	rendered := renderSummary(summary)
	for _, want := range []string{"## Job Summary", "| `STATUS-ROW` | `` | `active`", "## Project Map", "docs/CODEBASE_MAP.md", "## Thread Map", ".codex-orchestrator/thread-map.md", "## Concepts", ".codex-orchestrator/concepts.md", "## Inbox", ".codex-orchestrator/inbox.md"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected rendered summary to include %q:\n%s", want, rendered)
		}
	}

	statusJSON := captureStdout(t, func() error {
		return cmdStatus([]string{"--ledger", ledger, "--json"})
	})
	var statusPayload struct {
		JobSummary JobSummary       `json:"jobSummary"`
		ProjectMap ProjectMapStatus `json:"projectMap"`
		ThreadMap  ThreadMapStatus  `json:"threadMap"`
		Concepts   ConceptsStatus   `json:"concepts"`
		Inbox      InboxStatus      `json:"inbox"`
	}
	if err := json.Unmarshal([]byte(statusJSON), &statusPayload); err != nil {
		t.Fatalf("expected status JSON, got %q: %v", statusJSON, err)
	}
	if statusPayload.JobSummary.Total != 1 || statusPayload.ProjectMap.Status != "present" || statusPayload.ThreadMap.Status != "present" || statusPayload.Concepts.Status != "present" || statusPayload.Inbox.Status != "present" {
		t.Fatalf("expected status JSON jobSummary/projectMap/threadMap/concepts/inbox, got %#v", statusPayload)
	}
}

func TestTerminalReleasedAndCleanedTasksAreQuietAfterCleanup(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		id     string
		status string
	}{
		{id: "RELEASED", status: "released"},
		{id: "CLEANED", status: "cleaned"},
	} {
		missing := filepath.Join(root, strings.ToLower(tc.id))
		if err := cmdRecordTask([]string{"--ledger", ledger, "--id", tc.id, "--worktree", missing, "--branch", "codex/" + strings.ToLower(tc.id)}); err != nil {
			t.Fatal(err)
		}
		if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", tc.status, "--task-id", tc.id, "--status", tc.status, "--note", "post-merge terminal state"}); err != nil {
			t.Fatal(err)
		}
	}

	ledgerData, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	staleAt := time.Now().Add(-2 * time.Hour).Format(time.RFC3339)
	for index := range ledgerData.Tasks {
		ledgerData.Tasks[index].LastObservation["at"] = staleAt
	}
	if err := saveLedger(ledger, &ledgerData); err != nil {
		t.Fatal(err)
	}

	summary, err := observeWithOptions(ledger, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]string{}
	actions := map[string]string{}
	for _, observation := range summary.Observations {
		statuses[observation.ID] = observation.Status
		actions[observation.ID] = observation.Action
	}
	for _, tc := range []struct {
		id     string
		status string
	}{
		{id: "RELEASED", status: "released"},
		{id: "CLEANED", status: "cleaned"},
	} {
		if statuses[tc.id] != tc.status {
			t.Fatalf("expected %s status %q, got %q", tc.id, tc.status, statuses[tc.id])
		}
		if actions[tc.id] != "quiet" {
			t.Fatalf("expected %s to be quiet, got %q", tc.id, actions[tc.id])
		}
	}
	if summary.ReviewPressure.PendingSetup != 0 || summary.ReviewPressure.Stale != 0 || summary.ReviewPressure.Blocked != 0 || summary.ReviewPressure.CleanupNeeded != 0 {
		t.Fatalf("expected terminal tasks to create no setup/stale/blocker pressure, got %#v", summary.ReviewPressure)
	}
	if summary.Counts["pending-setup"] != 0 || summary.Counts["stale-needs-inspection"] != 0 || summary.Counts["blocked"] != 0 || summary.Counts["cleanup-needed"] != 0 {
		t.Fatalf("expected no pressure statuses for terminal tasks, got %#v", summary.Counts)
	}
}
