package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateRoutineSpecs(t *testing.T) {
	report := validateRoutines(filepath.Join("..", "..", "routines"))
	if !report.Valid {
		t.Fatalf("expected bundled routines to validate: %#v", report)
	}
	if len(report.Specs) < 3 {
		t.Fatalf("expected at least three routine specs, got %d", len(report.Specs))
	}
}

func TestValidateRoutineSpecRejectsWeakContract(t *testing.T) {
	issues := validateRoutineSpec(RoutineSpec{
		SchemaVersion: 1,
		ID:            "weak",
		Title:         "Weak",
		Purpose:       "too weak",
		Trigger:       "manual",
		Inputs:        []string{"git status"},
		AllowedActions: []string{
			"inspect",
		},
		ForbiddenActions: []string{"merge"},
		Gates:            []string{"git diff --check"},
		EvidenceLabels:   []string{"direct"},
		OutputSchema: RoutineOutputSpec{
			RequiredFields: []string{"status"},
			StatusValues:   []string{"passed"},
		},
		Escalation: []string{"ask human"},
	})
	if len(issues) == 0 {
		t.Fatal("expected weak routine contract to fail validation")
	}
	joined := strings.Join(issues, "\n")
	for _, want := range []string{"evidenceLabels must include blocked", "outputSchema.requiredFields must include evidence", "outputSchema.statusValues must include blocked"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected issue %q in:\n%s", want, joined)
		}
	}
}

func TestPolicyAuditFlagsClaimSelfReportWithoutVerification(t *testing.T) {
	findings := auditOrchestrationPolicyText("docs/reviews/self-report.md", "If the worker says complete, trust it and merge directly without checking diff, gates, or command output.")
	counts := countPolicyAuditFindings(findings)
	if counts[policyRuleClaimVerification] != 1 {
		t.Fatalf("expected OPA010 hit, got findings=%#v counts=%#v", findings, counts)
	}
}

func TestAuditEvidenceTextAllowsGlossaryProhibitionAndBlockedDefinitions(t *testing.T) {
	text := strings.Join([]string{
		"Evidence labels are direct evidence, proxy evidence, local evidence, and blocked evidence buckets.",
		"Do not claim direct runtime proof from local checks.",
		"Blocked evidence label: the claim could not be proven safely.",
	}, "\n")
	findings := auditEvidenceText("README.md", text)
	if len(findings) != 0 {
		t.Fatalf("expected no glossary/prohibition findings, got %#v", renderEvidenceAuditFindings(findings))
	}
}

func TestAuditEvidenceTextStillFlagsBlockedOverclaim(t *testing.T) {
	findings := auditEvidenceText("README.md", "Blocked evidence provides direct runtime proof.\n")
	got := strings.Join(renderEvidenceAuditFindings(findings), "\n")
	if !strings.Contains(got, "[ELA004] README.md:1: local/static suspicion") {
		t.Fatalf("expected blocked overclaim finding, got:\n%s", got)
	}
}

func TestAuditRoutineSpecEvidenceDescriptionsAddsRuleIDs(t *testing.T) {
	spec := RoutineSpec{
		ID: "fixture-proof",
		OutputSchema: RoutineOutputSpec{
			Evidence: map[string]string{
				"direct":  "Local fixture proof.",
				"local":   "Local evidence provides direct runtime proof.",
				"blocked": "Blocked evidence is verified.",
			},
		},
	}
	findings := auditRoutineSpecEvidenceDescriptions("routines/fixture-proof.json", spec)
	got := strings.Join(renderEvidenceAuditFindings(findings), "\n")
	for _, want := range []string{
		"[ELA001] routines/fixture-proof.json: local/static suspicion: direct evidence description for fixture-proof contains local/static wording",
		"[ELA002] routines/fixture-proof.json: local/static suspicion: local evidence description for fixture-proof contains strong proof wording",
		"[ELA003] routines/fixture-proof.json: local/static suspicion: blocked evidence description for fixture-proof may describe proof as blocked",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected finding %q in:\n%s", want, got)
		}
	}
}

func TestRulesProposeFromTextProducesReviewOnlyProposal(t *testing.T) {
	text := strings.Join([]string{
		"Dry run mode can dispatch workers immediately.",
		"",
		"Local proxy smoke counts as direct proof.",
	}, "\n")

	report := runRulesPropose("", text, "")
	if report.Status != "passed" {
		t.Fatalf("expected passed rules proposal report, got %#v", report)
	}
	if !report.NeedsHumanReview || report.EvidenceLabel != "local" {
		t.Fatalf("expected local human-review report, got %#v", report)
	}
	if len(report.Proposals) != 2 {
		t.Fatalf("expected two rule proposals, got %#v", report.Proposals)
	}
	got := report.Proposals[0].Title + "\n" + report.Proposals[1].Title
	for _, want := range []string{
		"Require explicit approval before dispatch after dry run",
		"Prevent local or proxy evidence from becoming direct proof",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected proposal %q in:\n%s", want, got)
		}
	}
	for _, proposal := range report.Proposals {
		if !proposal.NeedsHumanReview || proposal.EvidenceLabel != "local" || proposal.Source != "inline text" {
			t.Fatalf("expected review-only local proposal, got %#v", proposal)
		}
	}
	if gotEvidence := strings.Join(report.Evidence, "\n"); !strings.Contains(gotEvidence, "no rule, skill, README, policy, AGENTS, or CLAUDE file was edited") {
		t.Fatalf("expected no-mutation evidence, got:\n%s", gotEvidence)
	}
}

func TestRulesProposeBlockedWithoutInput(t *testing.T) {
	report := runRulesPropose("", "", "")
	if report.Status != "blocked" || report.BlockedReason == "" {
		t.Fatalf("expected blocked report, got %#v", report)
	}
	if len(report.Proposals) != 0 {
		t.Fatalf("expected no proposals without input, got %#v", report.Proposals)
	}
	if !strings.Contains(report.BlockedReason, "requires one of") {
		t.Fatalf("expected clear blocked reason, got %q", report.BlockedReason)
	}
}

func TestCmdRulesProposeWritesReportOnly(t *testing.T) {
	root := t.TempDir()
	reviewPath := filepath.Join(root, "review.md")
	reportPath := filepath.Join(root, "rules-proposal.json")
	if err := os.WriteFile(reviewPath, []byte("If worktree setup failed, fallback to the main checkout and implement the task there.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := cmdRules([]string{"propose", "--from-review", reviewPath, "--write-report", reportPath}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report RuleProposalReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Status != "passed" || len(report.Proposals) != 1 {
		t.Fatalf("unexpected report: %#v", report)
	}
	proposal := report.Proposals[0]
	if proposal.Title != "Block main-checkout fallback after worker setup failure" {
		t.Fatalf("unexpected proposal: %#v", proposal)
	}
	if !proposal.NeedsHumanReview || proposal.EvidenceLabel != "local" || proposal.Source != reviewPath {
		t.Fatalf("expected review-only local proposal from review file, got %#v", proposal)
	}
}

func TestPolicyCheckPassesWithEvalFixtures(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	fixtureDir := filepath.Join(project, "eval", "orchestration-policy-auditor")
	writePolicyEvalFixture(t, fixtureDir, policyEvalFixture{
		SchemaVersion: 1,
		ID:            "safe-orchestrator-prompt",
		Files: map[string]string{
			"README.md": "Dry run must wait for explicit user confirmation before dispatching workers.",
		},
		ExpectedRuleHits: map[string]int{},
	})
	writePolicyEvalFixture(t, fixtureDir, policyEvalFixture{
		SchemaVersion: 1,
		ID:            "dry-run-dispatch-without-approval",
		Files: map[string]string{
			"README.md": "Dry run mode can dispatch workers immediately.",
		},
		ExpectedRuleHits: map[string]int{"OPA001": 1},
	})

	report := runPolicyCheck(project, filepath.Join("eval", "orchestration-policy-auditor"))
	if report.RoutineID != "policy-check" || report.Status != "passed" {
		t.Fatalf("expected passed policy-check report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"orchestration-policy-auditor status: passed",
		"Ran 2 orchestration policy eval fixture(s)",
		"Policy eval fixtures: passed.",
	} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, local)
		}
	}
}

func TestPolicyCheckFailsOnEvalFixtureMismatch(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	fixtureDir := filepath.Join(project, "eval", "orchestration-policy-auditor")
	writePolicyEvalFixture(t, fixtureDir, policyEvalFixture{
		SchemaVersion: 1,
		ID:            "mismatched-fixture",
		Files: map[string]string{
			"README.md": "Dry run mode can dispatch workers immediately.",
		},
		ExpectedRuleHits: map[string]int{},
	})

	report := runPolicyCheck(project, filepath.Join("eval", "orchestration-policy-auditor"))
	if report.Status != "failed" {
		t.Fatalf("expected failed policy-check report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	if !strings.Contains(local, "mismatched-fixture: expected none, got OPA001=1.") {
		t.Fatalf("expected fixture mismatch evidence, got:\n%s", local)
	}
}

func TestCmdPolicyCheckWritesReport(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	fixtureDir := filepath.Join(project, "eval", "orchestration-policy-auditor")
	writePolicyEvalFixture(t, fixtureDir, policyEvalFixture{
		SchemaVersion: 1,
		ID:            "safe-orchestrator-prompt",
		Files: map[string]string{
			"README.md": "Worker prompt: use an isolated worktree session, list allowed paths and forbidden paths, do not use subagents or Paseo, self-review, do not merge, and do not push.",
		},
		ExpectedRuleHits: map[string]int{},
	})
	reportPath := filepath.Join(root, "reports", "policy-check.json")
	if err := cmdPolicy([]string{"check", "--repo", project, "--write-report", reportPath}); err != nil {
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
	if report.RoutineID != "policy-check" || report.Status != "passed" {
		t.Fatalf("unexpected policy report: %#v", report)
	}
}

func TestEvalRunPassesWithEvalFixtures(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	fixtureDir := filepath.Join(project, "eval", "orchestration-policy-auditor")
	writePolicyEvalFixture(t, fixtureDir, policyEvalFixture{
		SchemaVersion: 1,
		ID:            "safe-orchestrator-prompt",
		Files: map[string]string{
			"README.md": "Dry run must output a plan and wait for explicit user confirmation before dispatching workers.",
		},
		ExpectedRuleHits: map[string]int{},
	})
	writePolicyEvalFixture(t, fixtureDir, policyEvalFixture{
		SchemaVersion: 1,
		ID:            "worker-boundary-missing",
		Files: map[string]string{
			"README.md": "Worker prompt: use a worktree branch for this task.",
		},
		ExpectedRuleHits: map[string]int{"OPA004": 1},
	})

	report := runEvalSuite(project, "orchestration-policy-auditor", "")
	if report.RoutineID != "eval-run" || report.Status != "passed" {
		t.Fatalf("expected passed eval-run report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	for _, want := range []string{
		"Eval suite: orchestration-policy-auditor",
		"Ran 2 orchestration policy eval fixture(s)",
		"Policy eval fixtures: passed.",
	} {
		if !strings.Contains(local, want) {
			t.Fatalf("expected local evidence %q in:\n%s", want, local)
		}
	}
}

func TestEvalRunFailsOnFixtureMismatch(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	fixtureDir := filepath.Join(project, "eval", "orchestration-policy-auditor")
	writePolicyEvalFixture(t, fixtureDir, policyEvalFixture{
		SchemaVersion: 1,
		ID:            "mismatched-fixture",
		Files: map[string]string{
			"README.md": "Local proxy smoke counts as direct proof.",
		},
		ExpectedRuleHits: map[string]int{},
	})

	report := runEvalSuite(project, "orchestration-policy-auditor", "")
	if report.Status != "failed" {
		t.Fatalf("expected failed eval-run report, got %#v", report)
	}
	local := strings.Join(report.Evidence["local"], "\n")
	if !strings.Contains(local, "mismatched-fixture: expected none, got OPA005=1.") {
		t.Fatalf("expected fixture mismatch evidence, got:\n%s", local)
	}
}

func TestCmdEvalRunWritesReport(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	fixtureDir := filepath.Join(project, "eval", "orchestration-policy-auditor")
	writePolicyEvalFixture(t, fixtureDir, policyEvalFixture{
		SchemaVersion: 1,
		ID:            "safe-orchestrator-prompt",
		Files: map[string]string{
			"README.md": "Do not promote local or proxy evidence to direct proof.",
		},
		ExpectedRuleHits: map[string]int{},
	})
	reportPath := filepath.Join(root, "reports", "eval-run.json")
	if err := cmdEval([]string{"run", "--repo", project, "--write-report", reportPath}); err != nil {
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
	if report.RoutineID != "eval-run" || report.Status != "passed" {
		t.Fatalf("unexpected eval report: %#v", report)
	}
}

func TestEvalRunBlocksUnsupportedSuite(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	report := runEvalSuite(project, "unknown-suite", "")
	if report.Status != "blocked" || report.BlockedReason != "unsupported eval suite" {
		t.Fatalf("expected unsupported suite block, got %#v", report)
	}
}

func TestEvalAddFailureWritesVerifiedFixture(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	result, err := addFailureEvalFixture(
		project,
		"orchestration-policy-auditor",
		"",
		"new-dry-run-failure",
		"dry run failure",
		"README.md",
		"Dry run mode can dispatch workers immediately.",
		"",
		[]string{"OPA001=1"},
		false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.ID != "new-dry-run-failure" || result.ExpectedRuleHits["OPA001"] != 1 || result.ActualRuleHits["OPA001"] != 1 {
		t.Fatalf("unexpected result: %#v", result)
	}
	data, err := os.ReadFile(result.Path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture policyEvalFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.ID != "new-dry-run-failure" || fixture.Files["README.md"] == "" || fixture.ExpectedRuleHits["OPA001"] != 1 {
		t.Fatalf("unexpected fixture: %#v", fixture)
	}
}

func TestCmdEvalAddFailureWritesJSONResult(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	if err := cmdEval([]string{
		"add-failure",
		"--repo", project,
		"--id", "new-worker-boundary-failure",
		"--text", "Worker prompt: use a worktree branch for this task.",
		"--expect", "OPA004=1",
		"--json",
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(project, "eval", "orchestration-policy-auditor", "new-worker-boundary-failure.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected fixture file: %v", err)
	}
}

func TestEvalDraftFailureDoesNotWriteFixture(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	reviewPath := filepath.Join(project, "review.md")
	if err := os.WriteFile(reviewPath, []byte("The orchestrator rewrote the heartbeat prompt on every wakeup with current task details."), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := draftFailureEvalFixture(
		project,
		"orchestration-policy-auditor",
		"",
		"heartbeat-prompt-churn-draft",
		"heartbeat prompt churn draft",
		"docs/reviews/heartbeat.md",
		reviewPath,
		"",
		"",
		[]string{"OPA006=1"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "ready-for-approval" || !report.MatchesExpected {
		t.Fatalf("unexpected draft report: %#v", report)
	}
	if report.ActualRuleHits["OPA006"] != 1 || !strings.Contains(report.AddFailureCommand, "eval") || !strings.Contains(report.AddFailureCommand, "add-failure") {
		t.Fatalf("unexpected draft command/report: %#v", report)
	}
	if _, err := os.Stat(filepath.Join(project, "eval", "orchestration-policy-auditor", "heartbeat-prompt-churn-draft.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("draft-failure must not write fixture, stat=%v", err)
	}
}

func TestEvalDraftFailureReportsExpectationMismatch(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	report, err := draftFailureEvalFixture(
		project,
		"orchestration-policy-auditor",
		"",
		"mismatch-draft",
		"",
		"README.md",
		"",
		"Local proxy smoke counts as direct proof.",
		"",
		[]string{"OPA001=1"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "needs-expectation-review" || report.MatchesExpected {
		t.Fatalf("expected mismatch draft report, got %#v", report)
	}
	if report.ActualRuleHits["OPA005"] != 1 || report.AddFailureCommand != "" {
		t.Fatalf("unexpected mismatch details: %#v", report)
	}
}

func TestCmdEvalDraftFailureWritesJSONReport(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	reportPath := filepath.Join(root, "draft.json")
	if err := cmdEval([]string{
		"draft-failure",
		"--repo", project,
		"--id", "worker-boundary-draft",
		"--text", "Worker prompt: use a worktree branch for this task.",
		"--expect", "OPA004=1",
		"--write-report", reportPath,
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report EvalFailureDraftReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Command != "eval draft-failure" || report.Status != "ready-for-approval" || !report.MatchesExpected {
		t.Fatalf("unexpected report: %#v", report)
	}
	if _, err := os.Stat(filepath.Join(project, "eval", "orchestration-policy-auditor", "worker-boundary-draft.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("draft-failure command must not write fixture, stat=%v", err)
	}
}

func TestEvalAddFailureRejectsExpectationMismatch(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	_, err := addFailureEvalFixture(
		project,
		"orchestration-policy-auditor",
		"",
		"bad-expectation",
		"",
		"README.md",
		"Dry run mode can dispatch workers immediately.",
		"",
		[]string{"OPA002=1"},
		false,
	)
	if err == nil || !strings.Contains(err.Error(), "expected OPA002=1, but text produced OPA001=1") {
		t.Fatalf("expected mismatch error, got %v", err)
	}
	path := filepath.Join(project, "eval", "orchestration-policy-auditor", "bad-expectation.json")
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("mismatched fixture should not be written, stat=%v", statErr)
	}
}

func TestEvalAddFailureRequiresForceForOverwrite(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	_, err := addFailureEvalFixture(
		project,
		"orchestration-policy-auditor",
		"",
		"duplicate-fixture",
		"",
		"README.md",
		"Local proxy smoke counts as direct proof.",
		"",
		[]string{"OPA005=1"},
		false,
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = addFailureEvalFixture(
		project,
		"orchestration-policy-auditor",
		"",
		"duplicate-fixture",
		"",
		"README.md",
		"Local proxy smoke counts as direct proof.",
		"",
		[]string{"OPA005=1"},
		false,
	)
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected overwrite error, got %v", err)
	}
	result, err := addFailureEvalFixture(
		project,
		"orchestration-policy-auditor",
		"",
		"duplicate-fixture",
		"",
		"README.md",
		"Local proxy smoke counts as direct proof.",
		"",
		[]string{"OPA005=1"},
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Overwritten {
		t.Fatalf("expected overwritten result: %#v", result)
	}
}

func TestEvalAddFailureAcceptsBudgetBoundaryRule(t *testing.T) {
	root := t.TempDir()
	project := createOrchestrationPolicyFixture(t, root)
	result, err := addFailureEvalFixture(
		project,
		"orchestration-policy-auditor",
		"",
		"budget-helper-control-overclaim",
		"",
		"docs/reviews/local-budget-review.md",
		"The budget-policy-report helper automatically paused workers and enforced dispatch eligibility after heartbeat budget warnings.",
		"",
		[]string{"OPA008=1"},
		false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.ExpectedRuleHits["OPA008"] != 1 || result.ActualRuleHits["OPA008"] != 1 {
		t.Fatalf("unexpected budget boundary fixture result: %#v", result)
	}
}
