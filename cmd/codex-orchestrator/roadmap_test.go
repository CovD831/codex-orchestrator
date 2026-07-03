package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunRoadmapNextTaskSuggesterRoutineWritesPassedReport(t *testing.T) {
	root := t.TempDir()
	project, ledger := createRoadmapNextTaskFixture(t, root, true)
	reportPath := filepath.Join(root, "reports", "roadmap-next-task-suggester.json")

	if err := cmdRunRoutine([]string{"roadmap-next-task-suggester", "--repo", project, "--ledger", ledger, "--write-report", reportPath}); err != nil {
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
	if report.RoutineID != "roadmap-next-task-suggester" || report.Status != "passed" {
		t.Fatalf("unexpected report: %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"Roadmap candidate tasks: stale task rescuer, PR reviewer, CI fixer, docs drift checker, rebase helper, release verifier, evidence label auditor deeper policy/eval variants, roadmap next-task suggester, per-routine runtime budget / review budget 与 heartbeat 更深集成",
		"Runnable routines from cmd/codex-orchestrator/main.go: ci-fixer, docs-drift-checker, evidence-label-auditor, pr-reviewer, release-verifier, roadmap-next-task-suggester, stale-task-rescuer",
		"rebase helper: already represented by ledger task REBASE-HELPER",
		"local suggestion: evidence label auditor deeper policy/eval variants.",
		"local suggestion: per-routine runtime budget / review budget 与 heartbeat 更深集成.",
	} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, local)
		}
	}
	if !strings.Contains(report.NextSuggestedAction, "evidence label auditor deeper policy/eval variants") {
		t.Fatalf("expected primary next action to prefer remaining v3 read-only work, got %q", report.NextSuggestedAction)
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 || len(report.Evidence["blocked"]) != 0 {
		t.Fatalf("expected local-only passed evidence, got %#v", report.Evidence)
	}
}

func TestRunRoadmapNextTaskSuggesterRoutineQueueDrainedWhenOnlyUnsafeItemsRemain(t *testing.T) {
	root := t.TempDir()
	project, _ := createRoadmapNextTaskFixture(t, root, false)
	roadmap := `# roadmap

## v3：Routine library

候选 routine：

- rebase helper；
- release verifier。
`
	if err := os.WriteFile(filepath.Join(project, "docs", "roadmap.md"), []byte(roadmap), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapNextTaskSuggesterRoutine(project, "")
	if report.Status != "passed" {
		t.Fatalf("expected passed queue-drained report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	if !strings.Contains(local, "No remaining safe read-only roadmap tasks were found") {
		t.Fatalf("expected queue-drained local evidence, got:\n%s", local)
	}
	if !strings.Contains(report.NextSuggestedAction, "queue appears drained") {
		t.Fatalf("expected queue-drained next action, got %q", report.NextSuggestedAction)
	}
}

func TestRunRoadmapNextTaskSuggesterRoutineParsesNextStagePriorities(t *testing.T) {
	root := t.TempDir()
	project, _ := createRoadmapNextTaskFixture(t, root, false)
	roadmap := `# roadmap

## 下一阶段优先级

1. Runtime status report。
   - 输出 active workers、pending setup 和 completed-unreviewed。

2. First-class setup/worktree state model。
   - 把 pendingWorktreeId、真实 worktree、branch 和 clean commit 作为工具级状态。

3. Automated review checklist。
   - 检查 allowed/forbidden paths、review doc、artifact 和 evidence labels。

4. Evidence-label linter。
   - 防止 local/proxy/weak 被写成 direct/pre/prod/device proof。

5. Post-merge docs drift guard。
   - accepted merge 后提示 central docs 是否需要统领更新。

6. Case study and bootstrap docs。
   - 把真实项目经验写成脱敏案例。

暂不进入的方向：

- 重 daemon；
- 自动 session scheduler；
- Homebrew package manager route。
`
	if err := os.WriteFile(filepath.Join(project, "docs", "roadmap.md"), []byte(roadmap), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapNextTaskSuggesterRoutine(project, "")
	if report.Status != "passed" {
		t.Fatalf("expected passed report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"Roadmap candidate tasks: Runtime status report, First-class setup/worktree state model, Automated review checklist, Evidence-label linter, Post-merge docs drift guard, Case study and bootstrap docs",
		"local suggestion: Runtime status report.",
		"local suggestion: First-class setup/worktree state model.",
		"local suggestion: Automated review checklist.",
		"local suggestion: Evidence-label linter.",
		"local suggestion: Post-merge docs drift guard.",
		"local suggestion: Case study and bootstrap docs.",
	} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, local)
		}
	}
	if strings.Contains(local, "daemon") || strings.Contains(local, "Homebrew") {
		t.Fatalf("expected excluded future directions not to be suggested, got:\n%s", local)
	}
	if !strings.Contains(report.NextSuggestedAction, "Runtime status report") {
		t.Fatalf("expected primary next action to prefer first next-stage priority, got %q", report.NextSuggestedAction)
	}
}

func TestRunRoadmapNextTaskSuggesterRoutineSkipsCompletedCandidateWording(t *testing.T) {
	root := t.TempDir()
	project, _ := createRoadmapNextTaskFixture(t, root, false)
	roadmap := `# roadmap

## v2.5：Verification routine foundation

剩余：

- budget policy report runner：如果继续推进，下一步只能实现只读 run-routine budget-policy-report。

## v3：Routine library

候选 routine：

- orchestration policy auditor follow-on eval fixtures：已补 transcript-style local review-note fixtures 和 human-review transcript fixtures；
- policy auditor done coverage: already completed.
`
	if err := os.WriteFile(filepath.Join(project, "docs", "roadmap.md"), []byte(roadmap), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapNextTaskSuggesterRoutine(project, "")
	if report.Status != "passed" {
		t.Fatalf("expected passed report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	if !strings.Contains(local, "local suggestion: budget policy report runner") {
		t.Fatalf("expected budget policy report runner to remain suggestable, got:\n%s", local)
	}
	for _, blockedSuggestion := range []string{
		"local suggestion: orchestration policy auditor follow-on eval fixtures",
		"local suggestion: policy auditor done coverage",
	} {
		if strings.Contains(local, blockedSuggestion) {
			t.Fatalf("expected completed roadmap candidate not to be suggested (%q), got:\n%s", blockedSuggestion, local)
		}
	}
	if !strings.Contains(local, "skipped because the roadmap candidate text already marks it completed/done/covered") {
		t.Fatalf("expected completed candidate skip evidence, got:\n%s", local)
	}
	if !strings.Contains(report.NextSuggestedAction, "budget policy report runner") {
		t.Fatalf("expected primary next action to preserve budget policy report runner, got %q", report.NextSuggestedAction)
	}
}

func TestRunRoadmapNextTaskSuggesterRoutineBlockedWhenRoadmapMissing(t *testing.T) {
	root := t.TempDir()
	report := runRoadmapNextTaskSuggesterRoutine(root, "")
	if report.Status != "blocked" || report.BlockedReason == "" {
		t.Fatalf("expected blocked report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["blocked"], "\n"); !strings.Contains(got, "Could not read docs/roadmap.md") {
		t.Fatalf("expected roadmap blocked evidence, got %#v", report.Evidence)
	}
}

func TestRoadmapScoreUsesProjectAwareDefaultSources(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(filepath.Join(project, "docs", "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "roadmap.md"), []byte(`# Roadmap

## Remaining

- Runtime proof for PAX device smoke before claiming direct proof.
- Docs only readiness page cleanup for old queue.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "PROGRESS.md"), []byte(`# Progress

- Blocked-removal: unblock webhook projection drift in backend before next dispatch.
- Owner-gated: ask owner to confirm production deploy window.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "reviews", "accepted.md"), []byte(`# Review

## Next Actions

- Vertical completion: finish Terminal payment split across backend and web surfaces.
`), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapScore(project, "", "")
	if report.Status != "passed" {
		t.Fatalf("expected passed report, got %#v", report)
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 {
		t.Fatalf("expected local/static only evidence, got %#v", report.Evidence)
	}
	if got := report.Summary.ByClass["blocked-removal"]; got != 1 {
		t.Fatalf("expected one blocked-removal candidate, got %d in %#v", got, report.Summary.ByClass)
	}
	if got := report.Summary.ByClass["runtime-proof"]; got != 1 {
		t.Fatalf("expected one runtime-proof candidate, got %d in %#v", got, report.Summary.ByClass)
	}
	if got := report.Summary.ByClass["owner-gated"]; got != 1 {
		t.Fatalf("expected one owner-gated candidate, got %d in %#v", got, report.Summary.ByClass)
	}
	if got := report.Summary.ByClass["shallow-risk"]; got != 1 {
		t.Fatalf("expected one shallow-risk candidate, got %d in %#v", got, report.Summary.ByClass)
	}
	if report.Candidates[0].Classification != "blocked-removal" {
		t.Fatalf("expected blocked-removal to rank first, got %#v", report.Candidates[0])
	}
	if !containsString(report.Candidates[0].WriteSetHints, "backend/service surfaces") {
		t.Fatalf("expected backend write-set hint, got %#v", report.Candidates[0].WriteSetHints)
	}
	blocked := strings.Join(report.Evidence["blocked"], "\n")
	if !strings.Contains(blocked, "Real project judgement") {
		t.Fatalf("expected blocked human-judgement boundary, got %q", blocked)
	}
}

func TestRoadmapScoreReadsConfigSources(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "PLAN.md"), []byte(`# Plan

- Runtime proof: browser smoke for admin web before direct evidence.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	config := `{"sources":["PLAN.md"]}`
	if err := os.WriteFile(filepath.Join(project, "roadmap-score.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapScore(project, "roadmap-score.json", "")
	if report.Status != "passed" {
		t.Fatalf("expected passed report, got %#v", report)
	}
	if len(report.Sources) != 1 || report.Sources[0].Path != "PLAN.md" || report.Sources[0].Candidates != 1 {
		t.Fatalf("expected config source only, got %#v", report.Sources)
	}
	if report.Candidates[0].Classification != "runtime-proof" {
		t.Fatalf("expected runtime-proof candidate, got %#v", report.Candidates[0])
	}
	if !containsString(report.Candidates[0].WriteSetHints, "product app surfaces") {
		t.Fatalf("expected product app write-set hint, got %#v", report.Candidates[0].WriteSetHints)
	}
}

func TestRoadmapScoreAddsSharedResourceAndCommonRiskHints(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "PLAN.md"), []byte(`# Plan

- Feature package next task: update route registry and state machine cleanup idempotency for retry/outbox flow.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	config := `{"sources":["PLAN.md"]}`
	if err := os.WriteFile(filepath.Join(project, "roadmap-score.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapScore(project, "roadmap-score.json", "")
	if report.Status != "passed" || len(report.Candidates) != 1 {
		t.Fatalf("expected one passed roadmap candidate, got %#v", report)
	}
	candidate := report.Candidates[0]
	if !containsString(candidate.SharedResourceHints, "navigation/route registry") {
		t.Fatalf("expected shared route registry hint, got %#v", candidate.SharedResourceHints)
	}
	if !containsString(candidate.CommonRiskHints, "state-machine transition coverage") || !containsString(candidate.CommonRiskHints, "idempotency and unique-constraint handling") {
		t.Fatalf("expected common risk hints, got %#v", candidate.CommonRiskHints)
	}
	if !strings.Contains(strings.Join(candidate.RiskHints, "\n"), "shared resource writes") {
		t.Fatalf("expected shared-resource risk hint, got %#v", candidate.RiskHints)
	}
}

func TestRoadmapScoreBlockedWhenNoCandidates(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(filepath.Join(project, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "roadmap.md"), []byte(`# Roadmap

Everything is completed.
`), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapScore(project, "", "")
	if report.Status != "blocked" || report.BlockedReason == "" {
		t.Fatalf("expected blocked report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["blocked"], "\n"); !strings.Contains(got, "No actionable local/static candidate lines") {
		t.Fatalf("expected no-candidates evidence, got %q", got)
	}
}

func TestRoadmapScoreHandlesColonSectionLabels(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(filepath.Join(project, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "roadmap.md"), []byte(`# Roadmap

暂不进入的方向：

- 声称 helper 能证明 live Codex App runtime、production、payment、hardware 或设备行为。

下一阶段优先级：

- Package ledger status：待做，围绕一个功能包显示 active/review/blocked/cleaned 状态。
`), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapScore(project, "", "")
	if report.Status != "passed" {
		t.Fatalf("expected passed report, got %#v", report)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("expected only actionable priority candidate, got %#v", report.Candidates)
	}
	if !strings.Contains(report.Candidates[0].Title, "Package ledger status") {
		t.Fatalf("expected package ledger candidate, got %#v", report.Candidates[0])
	}
}

func TestRoadmapScorePrioritizesFeaturePackageLane(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(filepath.Join(project, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "roadmap.md"), []byte(`# Roadmap

## 下一阶段功能包推进顺序

- Package ledger / package status：待做，围绕一个功能包显示 active/review/blocked/cleaned 状态。
- Runtime proof for admin browser smoke before direct evidence.
`), 0o644); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapScore(project, "", "")
	if report.Status != "passed" {
		t.Fatalf("expected passed report, got %#v", report)
	}
	if !strings.Contains(report.Candidates[0].Title, "Package ledger") {
		t.Fatalf("expected package lane to rank first, got %#v", report.Candidates)
	}
	if report.Candidates[0].Score <= report.Candidates[1].Score {
		t.Fatalf("expected package lane score to outrank runtime proof, got %#v", report.Candidates)
	}
}

func TestRoadmapScoreIgnoresReviewResidualRiskFollowup(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(filepath.Join(project, "docs", "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "roadmap.md"), []byte(`# Roadmap

## 下一阶段优先级

3. Consultation Request Pack：待做。
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "reviews", "old-budget.md"), []byte(`# Budget Review

## Residual Risks

- Budget-policy static eval remains a follow-up for detecting future wording.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	config := `{"sources":["docs/roadmap.md","docs/reviews/old-budget.md"]}`
	if err := os.WriteFile(filepath.Join(project, "roadmap-score.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	ledgerPath := filepath.Join(project, defaultLedger)
	ledger := Ledger{
		Version:     1,
		ProjectRoot: project,
		Tasks: []Task{{
			ID:     "BUDGET-POLICY-STATIC-EVAL",
			Title:  "Budget-policy static eval",
			Status: "cleaned",
			History: []map[string]string{{
				"status": "cleaned",
				"note":   "Budget-policy static eval remains a follow-up for detecting future wording",
			}},
		}},
	}
	if err := writeJSON(ledgerPath, ledger); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapScore(project, "roadmap-score.json", ledgerPath)
	if report.Status != "passed" {
		t.Fatalf("expected passed report, got %#v", report)
	}
	if !strings.Contains(report.NextSuggestedAction, "Consultation Request Pack") {
		t.Fatalf("expected current roadmap pending task to rank first, got %q with candidates %#v", report.NextSuggestedAction, report.Candidates)
	}
	for _, candidate := range report.Candidates {
		if strings.Contains(candidate.Title, "Budget-policy static eval") {
			t.Fatalf("expected residual-risk review prose to be ignored, got candidate %#v", candidate)
		}
	}
	if !strings.Contains(strings.Join(report.Evidence["local"], "\n"), "completed/merged/cleaned matches are demoted") {
		t.Fatalf("expected ledger demotion evidence, got %#v", report.Evidence)
	}
}

func TestRoadmapScoreDemotesExplicitReviewNextAction(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(filepath.Join(project, "docs", "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "roadmap.md"), []byte(`# Roadmap

## 下一阶段优先级

- Runtime status page package：待做。
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "reviews", "old-budget.md"), []byte(`# Budget Review

## Next Actions

- Budget-policy static eval remains a follow-up for detecting future wording.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	config := `{"sources":["docs/roadmap.md","docs/reviews/old-budget.md"]}`
	if err := os.WriteFile(filepath.Join(project, "roadmap-score.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	ledgerPath := filepath.Join(project, defaultLedger)
	ledger := Ledger{
		Version:     1,
		ProjectRoot: project,
		Tasks: []Task{{
			ID:     "BUDGET-POLICY-STATIC-EVAL",
			Title:  "Budget-policy static eval",
			Status: "cleaned",
		}},
	}
	if err := writeJSON(ledgerPath, ledger); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapScore(project, "roadmap-score.json", ledgerPath)
	if report.Status != "passed" {
		t.Fatalf("expected passed report, got %#v", report)
	}
	if !strings.Contains(report.NextSuggestedAction, "Runtime status page package") {
		t.Fatalf("expected current roadmap package to rank first, got %q with candidates %#v", report.NextSuggestedAction, report.Candidates)
	}
	var demoted RoadmapScoreCandidate
	for _, candidate := range report.Candidates {
		if strings.Contains(candidate.Title, "Budget-policy static eval") {
			demoted = candidate
			break
		}
	}
	if demoted.Title == "" || demoted.LedgerMatch == "" || demoted.Score >= report.Candidates[0].Score {
		t.Fatalf("expected explicit but completed review next action to be demoted, top=%#v demoted=%#v", report.Candidates[0], demoted)
	}
}

func TestRoadmapScoreDemotesResolvedBlockerByLedgerOverlap(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(filepath.Join(project, "docs", "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "roadmap.md"), []byte(`# Roadmap

## 下一阶段优先级

- KDS route snapshot package：待做。
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "reviews", "old-cloud-sync.md"), []byte(`# Old Cloud Sync Review

## Next Actions

- Cloud sync outbox projection deployed readback blocker remains.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	config := `{"sources":["docs/roadmap.md","docs/reviews/old-cloud-sync.md"]}`
	if err := os.WriteFile(filepath.Join(project, "roadmap-score.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	ledgerPath := filepath.Join(project, defaultLedger)
	ledger := Ledger{
		Version:     1,
		ProjectRoot: project,
		Tasks: []Task{{
			ID:     "TF-PRE-PROJECTION-CLOSEOUT",
			Title:  "Cloud projection readback closeout",
			Status: "cleaned",
			History: []map[string]string{{
				"type":   "review",
				"status": "cleaned",
				"note":   "Outbox deployed correlation was resolved with local/static evidence.",
			}},
		}},
	}
	if err := writeJSON(ledgerPath, ledger); err != nil {
		t.Fatal(err)
	}

	report := runRoadmapScore(project, "roadmap-score.json", ledgerPath)
	if report.Status != "passed" {
		t.Fatalf("expected passed report, got %#v", report)
	}
	if !strings.Contains(report.NextSuggestedAction, "KDS route snapshot package") {
		t.Fatalf("expected current roadmap package to rank first, got %q with candidates %#v", report.NextSuggestedAction, report.Candidates)
	}
	var stale RoadmapScoreCandidate
	for _, candidate := range report.Candidates {
		if strings.Contains(candidate.Title, "Cloud sync outbox projection") {
			stale = candidate
			break
		}
	}
	if stale.Title == "" || stale.LedgerMatch == "" || stale.Score >= report.Candidates[0].Score {
		t.Fatalf("expected stale blocker to be demoted by terminal ledger overlap, top=%#v stale=%#v", report.Candidates[0], stale)
	}
	if got := strings.Join(stale.RiskHints, "\n"); !strings.Contains(got, "possibly resolved stale blocker") {
		t.Fatalf("expected resolved stale blocker risk hint, got %#v", stale.RiskHints)
	}
}

func TestRunBudgetPolicyReportRoutineWritesPassedReport(t *testing.T) {
	root := t.TempDir()
	project, ledger, heartbeat := createBudgetPolicyFixture(t, root)
	reportPath := filepath.Join(root, "reports", "budget-policy-report.json")

	if err := cmdRunRoutine([]string{"budget-policy-report", "--repo", project, "--ledger", ledger, "--heartbeat-report", heartbeat, "--write-report", reportPath}); err != nil {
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
	if report.RoutineID != "budget-policy-report" || report.Status != "passed" || !report.NeedsHuman {
		t.Fatalf("unexpected report: %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"docs/roadmap.md preserves budget-policy-report review-only boundary wording.",
		"docs/routines/README.md preserves budget-policy-report review-only boundary wording.",
		"Routine budget metadata coverage: total=2 withMaxRuntime=1 withReviewBudget=1 withBoth=1 withAnyBudget=1 withoutAnyBudget=1.",
		"Ledger budget metadata summary",
		"Heartbeat budgetPressure evidenceLabel: local/static",
		"Heartbeat budgetPressure warnings copied as local/static evidence: Task TASK-1 runtime budget near limit: 8m elapsed of 10m.",
		"No scheduler, priority engine, automatic killing, dispatch enforcement, merge, push, delete, cleanup, or worker-control action was performed.",
	} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, local)
		}
	}
	blocked := strings.Join(report.Evidence["blocked"], "\n")
	for _, want := range []string{
		"Task TASK-1 is review-ready but has no recorded review-ready timestamp; human review elapsed time is unknown.",
		"Live Codex App session runtime, worker wall-clock state, and human review elapsed time were not available from direct runtime APIs; unknown live timing remains blocked/unknown.",
	} {
		if !strings.Contains(blocked, want) {
			t.Fatalf("expected blocked evidence %q in:\n%s", want, blocked)
		}
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 {
		t.Fatalf("expected no direct/proxy evidence, got %#v", report.Evidence)
	}
	for _, action := range report.ActionsTaken {
		lower := strings.ToLower(action)
		for _, forbidden := range []string{"dispatched", "prioritized", "paused", "killed", "merged", "pushed", "deleted", "cleaned"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("expected no forbidden control action %q in actionsTaken: %#v", forbidden, report.ActionsTaken)
			}
		}
	}
}

func TestRunBudgetPolicyReportRoutineRunsWithoutOptionalInputs(t *testing.T) {
	root := t.TempDir()
	project, _, _ := createBudgetPolicyFixture(t, root)
	if err := os.RemoveAll(filepath.Join(project, defaultStateDir)); err != nil {
		t.Fatal(err)
	}

	report := runBudgetPolicyReportRoutine(project, "", "")
	if report.Status != "passed" {
		t.Fatalf("expected passed report without optional inputs, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"Repo-local ledger is absent; task budget metadata inspection skipped.",
		"Repo-local heartbeat report is absent; heartbeat budgetPressure copy skipped.",
	} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected optional-input evidence %q in:\n%s", want, local)
		}
	}
}

func TestRunBudgetPolicyReportRoutineBlockedWhenDocsMissing(t *testing.T) {
	root := t.TempDir()
	report := runBudgetPolicyReportRoutine(root, "", "")
	if report.Status != "blocked" || report.BlockedReason == "" {
		t.Fatalf("expected blocked report, got %#v", report)
	}
	if got := strings.Join(report.Evidence["blocked"], "\n"); !strings.Contains(got, "Could not read docs/roadmap.md") {
		t.Fatalf("expected roadmap blocked evidence, got %#v", report.Evidence)
	}
}
