package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackSpecEvalAndReconcileReportPackageReadiness(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/package-eval", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "PKG-EVAL-WORKER",
		"--title", "Package eval worker",
		"--package-id", "PKG-CHECKOUT",
		"--worktree", worker,
		"--branch", "codex/package-eval",
		"--allowed", "README.md",
		"--gate", "go test ./...",
		"--gate", "npm run browser:smoke",
		"--evidence-boundary", "local/static only; no direct runtime proof",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "README.md"), []byte("base\nworker\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "README.md")
	git(t, worker, "commit", "-q", "-m", "package eval fixture")

	specPath := filepath.Join(project, ".codex-orchestrator", "packages", "pkg-checkout", "spec.md")
	if err := cmdPackSpec([]string{"--repo", project, "--ledger", ledger, "--package-id", "PKG-CHECKOUT", "--write-template", specPath}); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() error {
		return cmdPackSpec([]string{"--repo", project, "--ledger", ledger, "--package-id", "PKG-CHECKOUT", "--spec", specPath, "--json"})
	})
	var spec PackageSpecReport
	if err := json.Unmarshal([]byte(out), &spec); err != nil {
		t.Fatalf("expected package spec JSON, got %q: %v", out, err)
	}
	if spec.Status != "passed" || len(spec.MissingSections) != 0 {
		t.Fatalf("expected complete package spec, got %#v", spec)
	}
	for _, section := range []string{"Contract checklist", "Restart policy", "Subjective rubric"} {
		if !containsString(spec.RequiredSections, section) || !strings.Contains(spec.Template, "## "+section) {
			t.Fatalf("expected package spec to require and render %q, got required=%#v", section, spec.RequiredSections)
		}
	}

	out = captureStdout(t, func() error {
		return cmdPackEval([]string{"--repo", project, "--ledger", ledger, "--package-id", "PKG-CHECKOUT", "--json"})
	})
	var evaluation PackageEvaluationReport
	if err := json.Unmarshal([]byte(out), &evaluation); err != nil {
		t.Fatalf("expected package eval JSON, got %q: %v", out, err)
	}
	if evaluation.Status != "passed" || len(evaluation.MissingRequired) != 0 {
		t.Fatalf("expected package evaluation to pass, got %#v", evaluation)
	}
	if !evaluationHasLayer(evaluation.Matrix, "package-integration", "passed") {
		t.Fatalf("expected package integration layer to pass, got %#v", evaluation.Matrix)
	}
	if evaluation.LoopControl.Decision != "stop-for-acceptance" || evaluation.LoopControl.ContinueRecommended {
		t.Fatalf("expected package eval to stop for acceptance, got %#v", evaluation.LoopControl)
	}

	out = captureStdout(t, func() error {
		return cmdPackReconcile([]string{"--repo", project, "--ledger", ledger, "--package-id", "PKG-CHECKOUT", "--spec", specPath, "--json"})
	})
	var reconcile PackageReconcileReport
	if err := json.Unmarshal([]byte(out), &reconcile); err != nil {
		t.Fatalf("expected package reconcile JSON, got %q: %v", out, err)
	}
	if reconcile.Status != "passed" || !reconcile.DispatchAllowed || len(reconcile.Diff) != 0 {
		t.Fatalf("expected package reconcile to pass, got %#v", reconcile)
	}
}

func evaluationHasLayer(items []EvaluationMatrixItem, layer string, status string) bool {
	for _, item := range items {
		if item.Layer == layer && item.Status == status {
			return true
		}
	}
	return false
}

func TestPackEvalLoopControlContinuesSamePackageWhenVerifierMissing(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/no-gate", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "NO-GATE",
		"--package-id", "PKG-NO-GATE",
		"--worktree", worker,
		"--branch", "codex/no-gate",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "README.md"), []byte("no gate\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "README.md")
	git(t, worker, "commit", "-q", "-m", "no gate fixture")

	out := captureStdout(t, func() error {
		return cmdPackEval([]string{"--repo", project, "--ledger", ledger, "--package-id", "PKG-NO-GATE", "--json"})
	})
	var evaluation PackageEvaluationReport
	if err := json.Unmarshal([]byte(out), &evaluation); err != nil {
		t.Fatalf("expected package eval JSON, got %q: %v", out, err)
	}
	if evaluation.Status != "warning" || evaluation.LoopControl.Decision != "continue-same-package" || !evaluation.LoopControl.ContinueRecommended {
		t.Fatalf("expected missing verifier to continue same package, got %#v", evaluation)
	}
	if !strings.Contains(evaluation.LoopControl.NextAction, "same package lane") {
		t.Fatalf("expected same-package next action, got %#v", evaluation.LoopControl)
	}
}

func TestPackStatusReportsPackageCloseoutReadiness(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/package-worker", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "PKG-WORKER",
		"--title", "Package worker",
		"--package-id", "PKG-CHECKOUT",
		"--worktree", worker,
		"--branch", "codex/package-worker",
		"--allowed", "README.md",
		"--gate", "go test ./...",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "README.md"), []byte("base\nworker\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "README.md")
	git(t, worker, "commit", "-q", "-m", "package worker")

	out := captureStdout(t, func() error {
		return cmdPackStatus([]string{"--ledger", ledger, "--package-id", "PKG-CHECKOUT", "--json"})
	})
	var report PackageCloseoutReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("expected package status JSON, got %q: %v", out, err)
	}
	if report.Status != "passed" || report.CloseoutDecision != "ready-for-orchestrator-acceptance" || report.Package == nil {
		t.Fatalf("expected package to be locally ready, got %#v", report)
	}
	if report.Acceptance.Command != "pack acceptance" || report.Acceptance.Status != "passed" {
		t.Fatalf("expected embedded acceptance report, got %#v", report.Acceptance)
	}
}

func TestReviewQueueSaturation(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"READY-1", "READY-2"} {
		worker := filepath.Join(root, strings.ToLower(id))
		git(t, project, "worktree", "add", "-q", "-b", "codex/"+strings.ToLower(id), worker, "HEAD")
		if err := cmdRecordTask([]string{"--ledger", ledger, "--id", id, "--worktree", worker, "--branch", "codex/" + strings.ToLower(id)}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(worker, id+".txt"), []byte("done\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, worker, "add", ".")
		git(t, worker, "commit", "-q", "-m", id)
	}
	summary, err := observe(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if summary.OverallStatus != "review-needed" {
		t.Fatalf("expected review-needed, got %q", summary.OverallStatus)
	}
	if summary.ReviewPressure.ReviewNeeded != 2 {
		t.Fatalf("expected two review-needed tasks, got %#v", summary.ReviewPressure)
	}
	if len(summary.RecommendedActions) == 0 || !strings.Contains(summary.RecommendedActions[0], "saturated") {
		t.Fatalf("expected saturated review queue action, got %#v", summary.RecommendedActions)
	}
}

func TestPackMergeReadinessWritesStandardLocalReport(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	reportPath := filepath.Join(root, "reports", "merge-readiness.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/pack", worker, "HEAD")
	if err := os.MkdirAll(filepath.Join(worker, "cmd", "codex-orchestrator"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(worker, "docs", "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "PACK",
		"--title", "Merge readiness pack",
		"--thread-id", "thread_pack",
		"--pending-worktree-id", "pwt_pack",
		"--worktree", worker,
		"--branch", "codex/pack",
		"--base-commit", base,
		"--allowed", "cmd/codex-orchestrator/**",
		"--allowed", "docs/**",
		"--forbidden", ".github/workflows/**",
		"--gate", "go test ./...",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "cmd", "codex-orchestrator", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	review := "Self-review: local/static evidence only; not runtime or production proof.\n"
	if err := os.WriteFile(filepath.Join(worker, "docs", "reviews", "self-review-evidence.md"), []byte(review), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "cmd/codex-orchestrator/main.go", "docs/reviews/self-review-evidence.md")
	git(t, worker, "commit", "-q", "-m", "pack-ready change")
	if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "review", "--task-id", "PACK", "--status", "completed-unreviewed", "--note", "ready for pack"}); err != nil {
		t.Fatal(err)
	}

	if err := cmdPackMergeReadiness([]string{"--ledger", ledger, "--task-id", "PACK", "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report MergeReadinessPack
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Status != "passed" || report.NeedsHuman {
		t.Fatalf("expected passed pack without missing local signals, got %#v", report)
	}
	if report.Task.ID != "PACK" || report.Task.Title != "Merge readiness pack" || report.Task.ThreadID != "thread_pack" || report.Task.PendingWorktreeID != "pwt_pack" {
		t.Fatalf("expected task metadata in pack, got %#v", report.Task)
	}
	if report.Task.ActualBranch != "codex/pack" || report.ObservedStatus != "completed-unreviewed" {
		t.Fatalf("expected branch and observed status, got task=%#v observed=%q", report.Task, report.ObservedStatus)
	}
	if report.CommitCountAfterBase == nil || *report.CommitCountAfterBase != 1 {
		t.Fatalf("expected one commit after base, got %#v", report.CommitCountAfterBase)
	}
	if report.PathCheck.Status != "passed" || report.DiffCheck.Status != "passed" {
		t.Fatalf("expected path and diff checks to pass, got path=%#v diff=%#v", report.PathCheck, report.DiffCheck)
	}
	changed := strings.Join(report.ChangedPaths, "\n")
	for _, want := range []string{"cmd/codex-orchestrator/main.go", "docs/reviews/self-review-evidence.md"} {
		if !strings.Contains(changed, want) {
			t.Fatalf("expected changed path %q in %#v", want, report.ChangedPaths)
		}
	}
	if len(report.Signals.ReviewDocs) == 0 || len(report.Signals.Artifacts) == 0 || len(report.Signals.SelfReview) == 0 || len(report.Signals.EvidenceLabel) == 0 || len(report.Signals.DocsDrift) == 0 {
		t.Fatalf("expected complete merge-readiness signals, got %#v", report.Signals)
	}
	if got := strings.Join(report.SuggestedGates, "\n"); !strings.Contains(got, "go test ./...") || !strings.Contains(got, "docs-drift-checker") || !strings.Contains(got, "evidence-label-auditor") {
		t.Fatalf("expected recorded and suggested gates, got %#v", report.SuggestedGates)
	}
	if !strings.Contains(report.Boundary, "local/static review evidence only") || !strings.Contains(report.Boundary, "does not merge, push, cleanup, dispatch, or edit git state") {
		t.Fatalf("expected conservative evidence boundary, got %q", report.Boundary)
	}
	if report.AcceptanceReport.Decision != "review-ready" || !strings.Contains(report.AcceptanceReport.NextAction, "separate accept/reject decision") {
		t.Fatalf("expected review-ready acceptance report, got %#v", report.AcceptanceReport)
	}
	if report.ClaimVerification.Status != "passed" || report.AcceptanceReport.ClaimVerification.Status != "passed" {
		t.Fatalf("expected passed claim verification in pack and acceptance report, got pack=%#v acceptance=%#v", report.ClaimVerification, report.AcceptanceReport.ClaimVerification)
	}
	if len(report.ClaimVerification.Checks) == 0 {
		t.Fatalf("expected claim verification checks, got %#v", report.ClaimVerification)
	}
	if len(report.AuthorizationMatrix) == 0 || !containsAuthorizationStatus(report.AuthorizationMatrix, "merge", "requires-separate-orchestrator-acceptance") {
		t.Fatalf("expected merge authorization boundary, got %#v", report.AuthorizationMatrix)
	}
	if report.LiveProofGate.Status == "" || report.LiveProofGate.Boundary == "" || report.LiveProofGate.WaiverRequired {
		t.Fatalf("expected conservative non-waiver live proof gate, got %#v", report.LiveProofGate)
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 || len(report.Evidence["blocked"]) != 0 {
		t.Fatalf("expected only local evidence, got %#v", report.Evidence)
	}
}

func TestPackMergeReadinessAllowsStateDirOnlyChanges(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/state-dir-only", worker, "HEAD")
	if err := os.WriteFile(filepath.Join(worker, "feature.txt"), []byte("feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "feature.txt")
	git(t, worker, "commit", "-q", "-m", "feature ready")
	if err := os.MkdirAll(filepath.Join(worker, ".codex-orchestrator"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, ".codex-orchestrator", "status.md"), []byte("local status\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "PACK-STATE-DIR",
		"--worktree", worker,
		"--branch", "codex/state-dir-only",
		"--base-commit", base,
		"--allowed", "feature.txt",
		"--forbidden", "secrets/**",
		"--gate", "git diff --check",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "review", "--task-id", "PACK-STATE-DIR", "--status", "completed-unreviewed", "--note", "ready"}); err != nil {
		t.Fatal(err)
	}

	report, err := buildMergeReadinessPack(project, ledger, "PACK-STATE-DIR")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "passed" {
		t.Fatalf("expected state-dir-only changes not to fail merge-readiness, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	if !strings.Contains(local, ".codex-orchestrator/ changes are local orchestration state only") {
		t.Fatalf("expected state-dir-only local evidence, got:\n%s", local)
	}
	if got := strings.Join(report.ResidualRisks, "\n"); !strings.Contains(got, "local/static orchestration state changes") {
		t.Fatalf("expected residual risk for local state dir, got %#v", report.ResidualRisks)
	}
}

func TestPackMergeReadinessFailsForbiddenPathCheck(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/pack-forbidden", worker, "HEAD")
	if err := os.MkdirAll(filepath.Join(worker, "secrets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "PACK-FORBIDDEN",
		"--worktree", worker,
		"--branch", "codex/pack-forbidden",
		"--base-commit", base,
		"--allowed", "docs/**",
		"--forbidden", "secrets/**",
		"--gate", "go test ./...",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "secrets", "token.txt"), []byte("placeholder\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "secrets/token.txt")
	git(t, worker, "commit", "-q", "-m", "touch forbidden path")

	report, err := buildMergeReadinessPack(project, ledger, "PACK-FORBIDDEN")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "failed" || !report.NeedsHuman {
		t.Fatalf("expected failed pack needing human review, got %#v", report)
	}
	if report.PathCheck.Status != "failed" {
		t.Fatalf("expected failed path check, got %#v", report.PathCheck)
	}
	if got := strings.Join(report.PathCheck.OutsideAllowed, "\n"); !strings.Contains(got, "secrets/token.txt") {
		t.Fatalf("expected outside-allowed path, got %#v", report.PathCheck)
	}
	if got := strings.Join(report.PathCheck.ForbiddenHits, "\n"); !strings.Contains(got, "secrets/token.txt") {
		t.Fatalf("expected forbidden hit, got %#v", report.PathCheck)
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 {
		t.Fatalf("expected no direct/proxy evidence, got %#v", report.Evidence)
	}
}

func TestPathMatcherSupportsDoubleStarAcrossDirectories(t *testing.T) {
	path := "services/cloud-backend/src/main/kotlin/com/examplepos/waitlist/WaitlistReservationLifecycle.kt"
	allowed := []string{"services/cloud-backend/src/main/**/waitlist*/**"}
	forbidden := []string{"services/payment/**"}
	check := evaluateMergeReadinessPathCheck(Task{WriteSet: map[string][]string{
		"allowed":   allowed,
		"forbidden": forbidden,
	}}, []string{path})
	if check.Status != "passed" || len(check.OutsideAllowed) != 0 {
		t.Fatalf("expected double-star allowed path check to pass, got %#v", check)
	}
	if got := strings.Join(check.AllowedMatches, "\n"); !strings.Contains(got, path+" <= "+allowed[0]) {
		t.Fatalf("expected matched allowed rule in report, got %#v", check.AllowedMatches)
	}
	if !repoPathMatchesPattern(path, allowed[0]) {
		t.Fatalf("expected repoPathMatchesPattern to support ** across directories")
	}
}

func TestPackReviewWritesPortablePackageReviewPack(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	outputDir := filepath.Join(root, "review-pack")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/package-review", worker, "HEAD")
	if err := os.MkdirAll(filepath.Join(worker, "docs", "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "TASK-PACKAGE",
		"--title", "Package review task",
		"--package-id", "PKG-REVIEW",
		"--worktree", worker,
		"--branch", "codex/package-review",
		"--base-commit", base,
		"--allowed", "feature.txt",
		"--allowed", "docs/**",
		"--forbidden", "secrets/**",
		"--gate", "go test ./...",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "feature.txt"), []byte("feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worker, "docs", "reviews", "package-review.md"), []byte("Self-review: local/static evidence only; docs drift checked.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, worker, "add", "feature.txt", "docs/reviews/package-review.md")
	git(t, worker, "commit", "-q", "-m", "package review fixture")
	if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "review", "--task-id", "TASK-PACKAGE", "--status", "completed-unreviewed", "--note", "ready"}); err != nil {
		t.Fatal(err)
	}

	if err := cmdPackReview([]string{"--repo", project, "--ledger", ledger, "--package-id", "PKG-REVIEW", "--output", outputDir}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"review-pack.json", "reviewer-prompt.md", "changed-files.txt", "gates.md", "evidence.md", "residual-risks.md", "diff.patch", "TASK-PACKAGE.patch"} {
		if _, err := os.Stat(filepath.Join(outputDir, path)); err != nil {
			t.Fatalf("expected review pack file %s: %v", path, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(outputDir, "review-pack.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report ReviewPack
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.PackageID != "PKG-REVIEW" || report.Status != "passed" {
		t.Fatalf("unexpected review pack: %#v", report)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].ID != "TASK-PACKAGE" {
		t.Fatalf("expected task summary in review pack, got %#v", report.Tasks)
	}
	if !containsAuthorizationStatus(report.AuthorizationMatrix, "merge", "not-authorized-by-pack") {
		t.Fatalf("expected merge authorization boundary, got %#v", report.AuthorizationMatrix)
	}
	prompt, err := os.ReadFile(filepath.Join(outputDir, "reviewer-prompt.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(prompt), "independent read-only reviewer") || !strings.Contains(string(prompt), "evidence labels") {
		t.Fatalf("unexpected reviewer prompt:\n%s", string(prompt))
	}

	acceptancePath := filepath.Join(root, "package-acceptance.json")
	if err := cmdPackAcceptance([]string{"--repo", project, "--ledger", ledger, "--package-id", "PKG-REVIEW", "--write-report", acceptancePath}); err != nil {
		t.Fatal(err)
	}
	acceptanceData, err := os.ReadFile(acceptancePath)
	if err != nil {
		t.Fatal(err)
	}
	var acceptance PackageAcceptanceReport
	if err := json.Unmarshal(acceptanceData, &acceptance); err != nil {
		t.Fatal(err)
	}
	if acceptance.PackageID != "PKG-REVIEW" || acceptance.Status != "passed" || acceptance.Decision != "needs-review" {
		t.Fatalf("unexpected package acceptance report: %#v", acceptance)
	}
	if len(acceptance.Tasks) != 1 || acceptance.Tasks[0].ID != "TASK-PACKAGE" {
		t.Fatalf("expected selected package task in acceptance report, got %#v", acceptance.Tasks)
	}
	if !containsAuthorizationStatus(acceptance.AuthorizationMatrix, "merge", "requires-separate-orchestrator-decision") {
		t.Fatalf("expected package acceptance merge boundary, got %#v", acceptance.AuthorizationMatrix)
	}
	if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "cleanup", "--task-id", "TASK-PACKAGE", "--status", "cleaned", "--note", "worktree removed after accepted merge"}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "remove", "-f", worker)
	postCleanupAcceptance, err := buildPackageAcceptanceReport(project, ledger, "PKG-REVIEW", []string{"TASK-PACKAGE"})
	if err != nil {
		t.Fatal(err)
	}
	if postCleanupAcceptance.Status != "passed" || postCleanupAcceptance.Decision != "review-ready" || postCleanupAcceptance.NeedsHuman {
		t.Fatalf("expected post-cleanup package acceptance not to fail on removed worktree, got %#v", postCleanupAcceptance)
	}
	if got := strings.Join(postCleanupAcceptance.EvidenceReviewed, "\n"); !strings.Contains(got, "post-cleanup boundary") {
		t.Fatalf("expected post-cleanup evidence, got %#v", postCleanupAcceptance.EvidenceReviewed)
	}
	if got := strings.Join(postCleanupAcceptance.ResidualRisks, "\n"); !strings.Contains(got, "Post-cleanup mode cannot rerun worker worktree diff") {
		t.Fatalf("expected post-cleanup residual risk, got %#v", postCleanupAcceptance.ResidualRisks)
	}
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "OTHER-PACKAGE-TASK",
		"--package-id", "OTHER-PACKAGE",
		"--pending-worktree-id", "other-pwt",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdPackReview([]string{"--repo", project, "--ledger", ledger, "--package-id", "PKG-REVIEW", "--task-id", "OTHER-PACKAGE-TASK", "--write-report", filepath.Join(root, "bad-review-pack.json")}); err == nil {
		t.Fatal("expected wrong-package explicit task to fail")
	}
	for _, taskID := range []string{"NOGATE-1", "NOGATE-2"} {
		if err := cmdRecordTask([]string{
			"--ledger", ledger,
			"--id", taskID,
			"--package-id", "PKG-NOGATE",
			"--pending-worktree-id", "pwt-" + strings.ToLower(taskID),
			"--base-commit", gitOutputForTest(t, project, "rev-parse", "HEAD"),
		}); err != nil {
			t.Fatal(err)
		}
		if err := cmdAppendEvent([]string{"--ledger", ledger, "--type", "cleanup", "--task-id", taskID, "--status", "cleaned", "--note", "task cleaned without package gate"}); err != nil {
			t.Fatal(err)
		}
	}
	multiTaskAcceptance, err := buildPackageAcceptanceReport(project, ledger, "PKG-NOGATE", []string{"NOGATE-1", "NOGATE-2"})
	if err != nil {
		t.Fatal(err)
	}
	if multiTaskAcceptance.IntegrationGate.Status != "missing" || !strings.Contains(strings.Join(multiTaskAcceptance.ResidualRisks, "\n"), "Package-level integration") {
		t.Fatalf("expected missing package integration gate warning, got gate=%#v risks=%#v", multiTaskAcceptance.IntegrationGate, multiTaskAcceptance.ResidualRisks)
	}
	failedReviewFile := filepath.Join(root, "pi-failed-review.md")
	if err := os.WriteFile(failedReviewFile, []byte("Verdict: reject\nFinding: missing proof.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdReviewImport([]string{"--ledger", ledger, "--package-id", "PKG-REVIEW", "--reviewer", "pi", "--file", failedReviewFile, "--task-id", "TASK-PACKAGE", "--status", "failed", "--p1", "1"}); err != nil {
		t.Fatal(err)
	}
	failedAcceptance, err := buildPackageAcceptanceReport(project, ledger, "PKG-REVIEW", []string{"TASK-PACKAGE"})
	if err != nil {
		t.Fatal(err)
	}
	if !failedAcceptance.NeedsHuman || failedAcceptance.Decision != "needs-review" || !strings.Contains(strings.Join(failedAcceptance.ResidualRisks, "\n"), "pi reported failed") {
		t.Fatalf("expected failed external review to force package review attention, got %#v", failedAcceptance)
	}
	if failedAcceptance.FindingTracker.Status != "blocked" || failedAcceptance.FindingTracker.Counts.P1 != 1 {
		t.Fatalf("expected P1 finding tracker to block package acceptance, got %#v", failedAcceptance.FindingTracker)
	}
}

func TestReviewRunDryRunAndImportRecordExternalReviewer(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	packDir := filepath.Join(root, "review-pack")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(packDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pack := ReviewPack{
		SchemaVersion: 1,
		PackageID:     "PKG-EXT",
		Tasks:         []MergeReadinessTaskSummary{{ID: "TASK-EXT"}},
		Evidence:      normalizedEvidence(nil),
	}
	if err := writeJSON(filepath.Join(packDir, "review-pack.json"), pack); err != nil {
		t.Fatal(err)
	}
	if err := writeText(filepath.Join(packDir, "reviewer-prompt.md"), "Review this package.\n"); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(root, "external-review.json")
	if err := cmdReviewRun([]string{"--repo", project, "--ledger", ledger, "--package-id", "PKG-EXT", "--reviewer", "pi", "--pack", packDir, "--dry-run", "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var dryRun ExternalReviewReport
	if err := json.Unmarshal(data, &dryRun); err != nil {
		t.Fatal(err)
	}
	if dryRun.Status != "passed" || !strings.Contains(strings.Join(dryRun.RunnerCommand, " "), "pi") {
		t.Fatalf("expected dry-run pi command, got %#v", dryRun)
	}
	reviewFile := filepath.Join(root, "pi-review.md")
	if err := os.WriteFile(reviewFile, []byte("Verdict: concerns\nFinding: check evidence labels.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdReviewImport([]string{"--ledger", ledger, "--package-id", "PKG-EXT", "--reviewer", "pi", "--file", reviewFile, "--task-id", "TASK-EXT", "--status", "failed", "--p2", "2", "--p3", "1"}); err != nil {
		t.Fatal(err)
	}
	updated, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.RoutineRuns) != 1 {
		t.Fatalf("expected one external review routine run, got %#v", updated.RoutineRuns)
	}
	run := updated.RoutineRuns[0]
	if run.RoutineID != "external-reviewer" || run.PackageID != "PKG-EXT" || run.Reviewer != "pi" || run.Status != "failed" {
		t.Fatalf("unexpected external review run: %#v", run)
	}
	if run.FindingCounts.P2 != 2 || run.FindingCounts.P3 != 1 {
		t.Fatalf("expected imported reviewer finding counts, got %#v", run.FindingCounts)
	}
	if got := strings.Join(run.Evidence["proxy"], "\n"); !strings.Contains(got, "Imported external reviewer output") {
		t.Fatalf("expected proxy advisory evidence, got %#v", run.Evidence)
	}
}

func TestReviewRunTimeoutRecordsBlockedReviewer(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	packDir := filepath.Join(root, "review-pack")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(packDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pack := ReviewPack{
		SchemaVersion: 1,
		PackageID:     "PKG-TIMEOUT",
		Tasks:         []MergeReadinessTaskSummary{{ID: "TASK-TIMEOUT"}},
		Evidence:      normalizedEvidence(nil),
	}
	if err := writeJSON(filepath.Join(packDir, "review-pack.json"), pack); err != nil {
		t.Fatal(err)
	}
	if err := writeText(filepath.Join(packDir, "reviewer-prompt.md"), "Review this package.\n"); err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakePi := filepath.Join(binDir, "pi")
	if err := os.WriteFile(fakePi, []byte("#!/bin/sh\nsleep 2\necho late\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	reportPath := filepath.Join(root, "external-review-timeout.json")
	if err := cmdReviewRun([]string{"--repo", project, "--ledger", ledger, "--package-id", "PKG-TIMEOUT", "--reviewer", "pi", "--pack", packDir, "--timeout-seconds", "1", "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report ExternalReviewReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Status != "blocked" || report.BlockedReason != "external reviewer timed out" || report.TimeoutSeconds != 1 {
		t.Fatalf("expected blocked timeout report, got %#v", report)
	}
	if !strings.Contains(report.NextSuggestedAction, "optional-skipped") {
		t.Fatalf("expected optional-skipped guidance, got %q", report.NextSuggestedAction)
	}
	updated, err := loadLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.RoutineRuns) != 1 || updated.RoutineRuns[0].Status != "blocked" || updated.RoutineRuns[0].BlockedReason != "external reviewer timed out" {
		t.Fatalf("expected blocked timeout routine run, got %#v", updated.RoutineRuns)
	}
}

func TestReviewPolicyDefaultAndConfiguredRecommendations(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	report := runReviewPolicy(project, "", "PKG-POLICY", "medium", 4)
	if report.Status != "passed" || !report.ReviewRequired || report.ReviewDecision != "one-reviewer" {
		t.Fatalf("expected default medium package to require one reviewer, got %#v", report)
	}
	if len(report.RecommendedReviewers) != 1 || report.RecommendedReviewers[0].Name != "pi" {
		t.Fatalf("expected default primary pi recommendation, got %#v", report.RecommendedReviewers)
	}
	if report.EvidenceLabel != "local/static" || !strings.Contains(report.Boundary, "does not run reviewers") {
		t.Fatalf("expected local/static policy boundary, got label=%q boundary=%q", report.EvidenceLabel, report.Boundary)
	}

	configPath := filepath.Join(project, ".codex-orchestrator", "review-policy.json")
	policy := `{
  "reviewPolicyVersion": 1,
  "defaultMode": "package-boundary",
  "primaryReviewer": "go-reviewer",
  "secondaryReviewer": "missing-reviewer",
  "manualReviewers": ["deepseek", "human"],
  "trigger": {"minTasksInPackage": 3, "maxTasksBeforeReview": 5},
  "decision": {"lowRisk": "optional", "mediumRisk": "one-reviewer", "highRisk": "two-reviewers", "externalReviewEvidence": "proxy/advisory"},
  "reviewers": {
    "go-reviewer": {"enabled": true, "command": "go", "timeoutMinutes": 3},
    "missing-reviewer": {"enabled": true, "command": "definitely-missing-codex-orchestrator-reviewer", "timeoutMinutes": 3}
  }
}`
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(policy), 0o644); err != nil {
		t.Fatal(err)
	}
	configured := runReviewPolicy(project, "", "PKG-HIGH", "high", 5)
	if configured.Status != "passed" || !configured.ReviewRequired || configured.ReviewDecision != "two-reviewers" {
		t.Fatalf("expected high risk package to require two reviewers, got %#v", configured)
	}
	if len(configured.RecommendedReviewers) != 2 {
		t.Fatalf("expected two reviewer decisions, got %#v", configured.RecommendedReviewers)
	}
	if configured.RecommendedReviewers[0].Status != "available" || configured.RecommendedReviewers[1].Status != "missing" {
		t.Fatalf("expected one available and one missing reviewer, got %#v", configured.RecommendedReviewers)
	}
	if !configured.NeedsHuman || !containsString(configured.MissingReviewers, "missing-reviewer") {
		t.Fatalf("expected missing reviewer to need human/import path, got missing=%#v needsHuman=%v", configured.MissingReviewers, configured.NeedsHuman)
	}
}

func TestPackConsultationSummarizesBlockedLedgerTask(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	reportPath := filepath.Join(root, "reports", "consultation.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/blocked", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "CONSULT-BLOCKED",
		"--title", "Blocked owner decision",
		"--thread-id", "thread_blocked",
		"--worktree", worker,
		"--branch", "codex/blocked",
		"--base-commit", base,
		"--allowed", "cmd/codex-orchestrator/**",
		"--forbidden", ".github/**",
		"--gate", "go test ./...",
		"--evidence", "local",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdAppendEvent([]string{
		"--ledger", ledger,
		"--type", "blocked",
		"--task-id", "CONSULT-BLOCKED",
		"--status", "blocked",
		"--note", "Blocked on product decision: choose strict cleanup wording before implementation continues.",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRecordRoutineRun([]string{
		"--ledger", ledger,
		"--routine", "docs-drift-checker",
		"--task-id", "CONSULT-BLOCKED",
		"--status", "blocked",
		"--evidence-local", "reviewed README and roadmap wording",
		"--evidence-blocked", "owner decision still required",
		"--action", "checked local docs",
		"--next", "ask owner to pick wording",
		"--needs-human",
		"--blocked-reason", "Product decision required before cleanup wording can be finalized.",
	}); err != nil {
		t.Fatal(err)
	}

	if err := cmdPackConsultation([]string{"--ledger", ledger, "--task-id", "CONSULT-BLOCKED", "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report ConsultationRequestPack
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("expected consultation JSON, got %q: %v", string(data), err)
	}
	if report.Command != "pack consultation" || report.Status != "blocked" || !report.NeedsHuman {
		t.Fatalf("expected blocked consultation pack needing human, got %#v", report)
	}
	if report.Task.ID != "CONSULT-BLOCKED" || report.Task.Title != "Blocked owner decision" || report.Task.ThreadID != "thread_blocked" {
		t.Fatalf("expected task metadata, got %#v", report.Task)
	}
	if !strings.Contains(report.BlockedReason, "Product decision required") {
		t.Fatalf("expected routine blocked reason, got %q", report.BlockedReason)
	}
	if len(report.AttemptedPaths) < 3 {
		t.Fatalf("expected history and routine attempts, got %#v", report.AttemptedPaths)
	}
	if got := strings.Join(report.RecordedGates, "\n"); !strings.Contains(got, "go test ./...") {
		t.Fatalf("expected recorded gate, got %#v", report.RecordedGates)
	}
	if got := strings.Join(report.EvidenceLabels, "\n"); !strings.Contains(got, "local") || !strings.Contains(got, "blocked") {
		t.Fatalf("expected local/blocked evidence labels, got %#v", report.EvidenceLabels)
	}
	if len(report.Evidence["direct"]) != 0 || len(report.Evidence["proxy"]) != 0 {
		t.Fatalf("expected no direct/proxy evidence, got %#v", report.Evidence)
	}
	if got := report.RequiredHumanInput[0].Kind; got != "product-decision" && got != "routine-review" {
		t.Fatalf("expected product or routine human request, got %#v", report.RequiredHumanInput)
	}
	if len(report.DecisionOptions) < 3 {
		t.Fatalf("expected decision options, got %#v", report.DecisionOptions)
	}
	if report.OwnerDecisionBrief.Title != "Blocked owner decision" || !strings.Contains(report.OwnerDecisionBrief.WhyNeededNow, "Product decision required") {
		t.Fatalf("expected owner decision brief, got %#v", report.OwnerDecisionBrief)
	}
	if len(report.AuthorizationMatrix) == 0 || !containsAuthorizationStatus(report.AuthorizationMatrix, "merge", "not-authorized-by-consultation") {
		t.Fatalf("expected consultation authorization matrix, got %#v", report.AuthorizationMatrix)
	}
	if report.BranchWorktreeDisposition.Recommendation != "keep" {
		t.Fatalf("expected keep disposition for blocked task, got %#v", report.BranchWorktreeDisposition)
	}
	if !strings.Contains(report.NextSafeAction, "CONSULT-BLOCKED") || !strings.Contains(report.Boundary, "does not dispatch, merge, push, cleanup, edit ledger, edit git state") {
		t.Fatalf("expected conservative next action and boundary, next=%q boundary=%q", report.NextSafeAction, report.Boundary)
	}
}

func TestPackConsultationDetectsHumanDeviceAction(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	worker := filepath.Join(root, "worker")
	ledger := filepath.Join(project, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--ledger", ledger, "--project-root", project}); err != nil {
		t.Fatal(err)
	}
	git(t, project, "worktree", "add", "-q", "-b", "codex/device", worker, "HEAD")
	if err := cmdRecordTask([]string{
		"--ledger", ledger,
		"--id", "CONSULT-DEVICE",
		"--title", "PAX device action required",
		"--worktree", worker,
		"--branch", "codex/device",
		"--base-commit", base,
		"--gate", "go test ./...",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmdAppendEvent([]string{
		"--ledger", ledger,
		"--type", "blocked",
		"--task-id", "CONSULT-DEVICE",
		"--status", "blocked",
		"--note", "Needs human action on physical PAX device before the worker can continue.",
	}); err != nil {
		t.Fatal(err)
	}

	output := captureStdout(t, func() error {
		return cmdPackConsultation([]string{"--ledger", ledger, "--task-id", "CONSULT-DEVICE", "--json"})
	})
	var report ConsultationRequestPack
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("expected consultation JSON, got %q: %v", output, err)
	}
	foundDeviceInput := false
	for _, input := range report.RequiredHumanInput {
		if input.Kind == "human-physical-action" && strings.Contains(input.Request, "human/device action") {
			foundDeviceInput = true
		}
	}
	if !foundDeviceInput {
		t.Fatalf("expected human/device request, got %#v", report.RequiredHumanInput)
	}
	if report.LiveProofGate.Status != "blocked-outside-pack" || !report.LiveProofGate.Required || !report.LiveProofGate.WaiverRequired {
		t.Fatalf("expected blocked live proof gate for device action, got %#v", report.LiveProofGate)
	}
	if got := strings.Join(report.OwnerDecisionBrief.MissingEvidence, "\n"); !strings.Contains(got, "human-physical-action") || !strings.Contains(got, "Direct live/runtime/device/provider proof") {
		t.Fatalf("expected owner brief missing device evidence, got %#v", report.OwnerDecisionBrief)
	}
	if !strings.Contains(report.Blocker, "PAX device") {
		t.Fatalf("expected PAX blocker, got %q", report.Blocker)
	}
	if report.BranchWorktreeDisposition.Recommendation != "keep" || report.BranchWorktreeDisposition.Branch != "codex/device" {
		t.Fatalf("expected keep branch/worktree disposition, got %#v", report.BranchWorktreeDisposition)
	}
	if report.Status != "blocked" || report.Task.Status != "blocked" {
		t.Fatalf("expected ledger blocker to make the consultation pack blocked, got status=%q task=%#v observed=%q", report.Status, report.Task, report.ObservedStatus)
	}
}
