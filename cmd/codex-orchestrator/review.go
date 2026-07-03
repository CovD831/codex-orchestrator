package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

func buildReviewPack(repoPath string, ledgerPath string, packageID string, taskIDs []string, outputDir string) (ReviewPack, error) {
	report := newReviewPack(repoPath, ledgerPath, packageID)
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return report, err
	}
	report.RepoPath = ledger.ProjectRoot
	if strings.TrimSpace(report.RepoPath) == "" {
		report.RepoPath = repoPath
	}
	for _, taskID := range uniqueSortedStrings(taskIDs) {
		taskPack, err := buildMergeReadinessPack(repoPath, ledgerPath, taskID)
		if err != nil {
			return report, err
		}
		report.TaskPacks = append(report.TaskPacks, taskPack)
		report.Tasks = append(report.Tasks, taskPack.Task)
		report.ChangedPaths = append(report.ChangedPaths, taskPack.ChangedPaths...)
		report.RecordedGates = append(report.RecordedGates, taskPack.RecordedGates...)
		report.SuggestedGates = append(report.SuggestedGates, taskPack.SuggestedGates...)
		report.ActionsTaken = append(report.ActionsTaken, "Built merge-readiness input for task "+taskID)
		mergeEvidence(report.Evidence, taskPack.Evidence)
		if taskPack.Status == "blocked" {
			report.Status = "blocked"
			report.BlockedReason = firstNonEmpty(report.BlockedReason, "one or more task review inputs are blocked")
			report.NeedsHuman = true
			report.ResidualRisks = append(report.ResidualRisks, "Task "+taskID+" is blocked: "+firstNonEmpty(taskPack.BlockedReason, taskPack.NextSuggestedAction))
		}
		if taskPack.Status == "failed" && report.Status != "blocked" {
			report.Status = "failed"
			report.NeedsHuman = true
			report.ResidualRisks = append(report.ResidualRisks, "Task "+taskID+" has failed local/static merge-readiness preconditions.")
		}
		if taskPack.NeedsHuman {
			report.NeedsHuman = true
			report.ResidualRisks = append(report.ResidualRisks, "Task "+taskID+" requires orchestrator/human review before acceptance.")
		}
	}
	if len(report.TaskPacks) == 0 {
		report.Status = "blocked"
		report.BlockedReason = "no task packs were generated"
		report.NeedsHuman = true
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "No tasks were available for package review.")
	}
	report.ChangedPaths = uniqueSortedStrings(report.ChangedPaths)
	report.RecordedGates = uniqueSortedStrings(report.RecordedGates)
	report.SuggestedGates = uniqueSortedStrings(report.SuggestedGates)
	report.ResidualRisks = uniqueSortedStrings(report.ResidualRisks)
	report.Evidence = normalizedEvidence(report.Evidence)
	report.LiveProofGate = reviewPackLiveProofGate(report)
	report.AuthorizationMatrix = reviewPackAuthorizationMatrix()
	if outputDir != "" {
		resolvedOutput := expandPath(outputDir)
		if !filepath.IsAbs(resolvedOutput) {
			resolvedOutput = filepath.Join(report.RepoPath, resolvedOutput)
		}
		if err := writeReviewPackFiles(resolvedOutput, &report); err != nil {
			return report, err
		}
		report.OutputDir = resolvedOutput
		report.ReviewerPromptPath = filepath.Join(resolvedOutput, "reviewer-prompt.md")
		report.ReviewMaterialPaths = []string{
			filepath.Join(resolvedOutput, "review-pack.json"),
			filepath.Join(resolvedOutput, "changed-files.txt"),
			filepath.Join(resolvedOutput, "gates.md"),
			filepath.Join(resolvedOutput, "evidence.md"),
			filepath.Join(resolvedOutput, "residual-risks.md"),
		}
		report.ActionsTaken = append(report.ActionsTaken, "Wrote portable local/static review pack directory")
	}
	report.ActionsTaken = uniqueSortedStrings(report.ActionsTaken)
	if report.NextSuggestedAction == "" {
		report.NextSuggestedAction = "Run an external reviewer at the feature-package boundary, import the report, then generate a package acceptance decision separately."
	}
	return report, nil
}

func selectPackageTaskIDs(ledgerPath string, packageID string, explicitTaskIDs []string) ([]string, error) {
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return nil, err
	}
	if len(explicitTaskIDs) > 0 {
		taskByID := map[string]Task{}
		for _, task := range ledger.Tasks {
			taskByID[task.ID] = task
		}
		for _, taskID := range uniqueSortedStrings(explicitTaskIDs) {
			task, ok := taskByID[taskID]
			if !ok {
				return nil, fmt.Errorf("task %q is not recorded in ledger", taskID)
			}
			if strings.TrimSpace(task.PackageID) != "" && strings.TrimSpace(task.PackageID) != strings.TrimSpace(packageID) {
				return nil, fmt.Errorf("task %q belongs to package %q, not %q", taskID, task.PackageID, packageID)
			}
		}
		return uniqueSortedStrings(explicitTaskIDs), nil
	}
	var taskIDs []string
	for _, task := range ledger.Tasks {
		if strings.TrimSpace(task.PackageID) == strings.TrimSpace(packageID) {
			taskIDs = append(taskIDs, task.ID)
		}
	}
	taskIDs = uniqueSortedStrings(taskIDs)
	if len(taskIDs) == 0 {
		return nil, fmt.Errorf("no tasks found for package %q; pass --task-id explicitly or record tasks with --package-id", packageID)
	}
	return taskIDs, nil
}

func buildReviewFindingTracker(runs []RoutineRun) ReviewFindingTracker {
	tracker := ReviewFindingTracker{
		Status:      "not-recorded",
		Summary:     "No imported external reviewer finding counts are recorded for this package.",
		AgingPolicy: "P0/P1 findings block package acceptance until fixed or explicitly waived. P2 findings should not survive more than three subsequent package batches without escalation.",
		Actions:     []string{},
	}
	for _, run := range runs {
		tracker.Counts = addReviewFindingCounts(tracker.Counts, run.FindingCounts)
	}
	total := reviewFindingTotal(tracker.Counts)
	switch {
	case total == 0 && len(runs) > 0:
		tracker.Status = "clear"
		tracker.Summary = "External reviewer runs are imported and no open finding counts were recorded."
	case reviewFindingsHasBlocking(tracker.Counts):
		tracker.Status = "blocked"
		tracker.Summary = "Open P0/P1 reviewer findings require fixup or explicit waiver before acceptance."
		tracker.Actions = append(tracker.Actions, "Fix or waive P0/P1 findings before package closeout.")
	case tracker.Counts.P2 > 0:
		tracker.Status = "track-p2"
		tracker.Summary = "Open P2 reviewer findings are present; track age and escalate if they survive three package batches."
		tracker.Actions = append(tracker.Actions, "Record owner/orchestrator decision for every open P2 finding.")
	case total > 0:
		tracker.Status = "track-minor"
		tracker.Summary = "Only P3/other reviewer findings are recorded; keep them visible but they do not block by default."
	default:
		tracker.Actions = append(tracker.Actions, "Import external reviewer findings with review import --p1/--p2/--p3 when package risk warrants it.")
	}
	return tracker
}

func newReviewPack(repoPath string, ledgerPath string, packageID string) ReviewPack {
	return ReviewPack{
		SchemaVersion: 1,
		Command:       "pack review",
		GeneratedAt:   nowISO(),
		Status:        "passed",
		EvidenceLabel: "local/static",
		Boundary:      "This review pack is local/static handoff material for external reviewers. It does not run reviewers by itself, does not merge, push, cleanup, dispatch, edit git state, or prove runtime correctness.",
		PackageID:     packageID,
		LedgerPath:    ledgerPath,
		RepoPath:      repoPath,
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {"Review pack generation reads only local ledger and git/worktree state."},
			"blocked": {},
		},
		ActionsTaken:        []string{"Started package-level review pack generation"},
		NextSuggestedAction: "Send this pack to a read-only external reviewer, then import the result before the package acceptance decision.",
	}
}

func writeReviewPackFiles(outputDir string, report *ReviewPack) error {
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(outputDir, "review-pack.json"), report); err != nil {
		return err
	}
	if err := writeText(filepath.Join(outputDir, "reviewer-prompt.md"), renderReviewPackPrompt(*report)); err != nil {
		return err
	}
	if err := writeText(filepath.Join(outputDir, "changed-files.txt"), strings.Join(report.ChangedPaths, "\n")); err != nil {
		return err
	}
	if err := writeText(filepath.Join(outputDir, "gates.md"), renderReviewPackList("Recorded Gates", report.RecordedGates)+"\n\n"+renderReviewPackList("Suggested Gates", report.SuggestedGates)); err != nil {
		return err
	}
	if err := writeText(filepath.Join(outputDir, "evidence.md"), renderReviewPackEvidence(report.Evidence)); err != nil {
		return err
	}
	if err := writeText(filepath.Join(outputDir, "residual-risks.md"), renderReviewPackList("Residual Risks", report.ResidualRisks)); err != nil {
		return err
	}
	combinedDiff := strings.Builder{}
	for _, taskPack := range report.TaskPacks {
		if taskPack.Task.Worktree == "" || taskPack.Task.BaseCommit == "" {
			continue
		}
		diff, err := gitOutput(taskPack.Task.Worktree, "diff", taskPack.Task.BaseCommit+"..HEAD")
		if err != nil {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not collect diff for "+taskPack.Task.ID+": "+err.Error())
			continue
		}
		name := safeFileName(taskPack.Task.ID) + ".patch"
		if err := writeText(filepath.Join(outputDir, name), diff); err != nil {
			return err
		}
		combinedDiff.WriteString("# Task " + taskPack.Task.ID + "\n\n")
		combinedDiff.WriteString(diff)
		combinedDiff.WriteString("\n\n")
		report.ReviewMaterialPaths = append(report.ReviewMaterialPaths, filepath.Join(outputDir, name))
	}
	if combinedDiff.Len() > 0 {
		if err := writeText(filepath.Join(outputDir, "diff.patch"), combinedDiff.String()); err != nil {
			return err
		}
		report.ReviewMaterialPaths = append(report.ReviewMaterialPaths, filepath.Join(outputDir, "diff.patch"))
	}
	return nil
}

func renderReviewPackPrompt(report ReviewPack) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# External Review Request: %s\n\n", report.PackageID)
	fmt.Fprintf(&b, "You are an independent read-only reviewer. Review this feature-package handoff pack. Do not edit files, do not run destructive commands, do not merge, push, cleanup, dispatch, deploy, or claim direct runtime proof.\n\n")
	fmt.Fprintf(&b, "## Boundary\n\n%s\n\n", report.Boundary)
	fmt.Fprintf(&b, "## Review Questions\n\n")
	for _, question := range []string{
		"Do the included task diffs match the package outcome and task contracts?",
		"Are any changed paths outside allowed scope or inside forbidden scope?",
		"Are recorded gates credible for the touched surfaces, and what is missing?",
		"Are local/proxy/direct/blocked evidence labels honest?",
		"Does the package look vertically coherent, or is it a bundle of unrelated small slices?",
		"Should the orchestrator accept, request fixes, or block this package before merge/release?",
	} {
		fmt.Fprintf(&b, "- %s\n", question)
	}
	fmt.Fprintf(&b, "\n## Required Output\n\n")
	fmt.Fprintf(&b, "- Verdict: pass / concerns / reject / blocked\n")
	fmt.Fprintf(&b, "- Findings ordered by severity, with file/path references when possible\n")
	fmt.Fprintf(&b, "- Missing tests or proof\n")
	fmt.Fprintf(&b, "- Evidence-label concerns\n")
	fmt.Fprintf(&b, "- Final recommendation for the Codex App orchestrator\n\n")
	fmt.Fprintf(&b, "## Included Tasks\n\n")
	for _, task := range report.Tasks {
		fmt.Fprintf(&b, "- %s: %s branch=%s worktree=%s\n", task.ID, task.Title, task.Branch, task.Worktree)
	}
	fmt.Fprintf(&b, "\n## Review Materials\n\n")
	for _, path := range []string{"review-pack.json", "changed-files.txt", "gates.md", "evidence.md", "residual-risks.md", "diff.patch"} {
		fmt.Fprintf(&b, "- %s\n", path)
	}
	return b.String()
}

func renderReviewPackList(title string, values []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	if len(values) == 0 {
		b.WriteString("(none recorded)\n")
		return b.String()
	}
	for _, value := range values {
		fmt.Fprintf(&b, "- %s\n", value)
	}
	return b.String()
}

func renderReviewPackEvidence(evidence map[string][]string) string {
	var b strings.Builder
	b.WriteString("# Evidence\n\n")
	normalized := normalizedEvidence(evidence)
	for _, label := range []string{"direct", "proxy", "local", "blocked"} {
		fmt.Fprintf(&b, "## %s\n\n", label)
		if len(normalized[label]) == 0 {
			b.WriteString("(none recorded)\n\n")
			continue
		}
		for _, item := range normalized[label] {
			fmt.Fprintf(&b, "- %s\n", item)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func runExternalReview(repoPath, ledgerPath, packageID, reviewer, packDir string, timeoutMinutes int, timeoutSeconds int, dryRun bool) (ExternalReviewReport, error) {
	report := newExternalReviewReport(packageID, reviewer, packDir)
	resolvedPack := expandPath(packDir)
	if !filepath.IsAbs(resolvedPack) {
		resolvedPack = filepath.Join(repoPath, resolvedPack)
	}
	report.ReviewPackPath = resolvedPack
	promptPath := filepath.Join(resolvedPack, "reviewer-prompt.md")
	report.ReviewerPromptPath = promptPath
	if _, err := os.Stat(promptPath); err != nil {
		report.Status = "blocked"
		report.NeedsHuman = true
		report.BlockedReason = "reviewer-prompt.md is missing from review pack"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Missing reviewer prompt: "+promptPath)
		return finalizeExternalReviewReport(report), nil
	}
	taskIDs, _ := reviewPackTaskIDs(filepath.Join(resolvedPack, "review-pack.json"))
	report.TaskIDs = taskIDs
	outputPath := filepath.Join(resolvedPack, safeFileName(reviewer)+"-review.md")
	report.OutputPath = outputPath
	timeout := externalReviewTimeout(timeoutMinutes, timeoutSeconds)
	if timeoutSeconds > 0 {
		report.TimeoutSeconds = timeoutSeconds
	} else if timeoutMinutes > 0 {
		report.TimeoutMinutes = timeoutMinutes
	} else {
		report.TimeoutMinutes = 20
	}
	name, args, display, err := externalReviewerCommand(reviewer, promptPath)
	if err != nil {
		report.Status = "blocked"
		report.NeedsHuman = true
		report.BlockedReason = err.Error()
		report.Evidence["blocked"] = append(report.Evidence["blocked"], err.Error())
		return finalizeExternalReviewReport(report), nil
	}
	report.RunnerCommand = display
	report.Evidence["local"] = append(report.Evidence["local"], "Prepared read-only external reviewer command for "+reviewer+".")
	if dryRun {
		report.Status = "passed"
		report.RunnerOutput = strings.Join(display, " ")
		report.ActionsTaken = append(report.ActionsTaken, "Dry-run only; external reviewer was not invoked")
		report.NextSuggestedAction = "Run without --dry-run when the package boundary needs external review."
		return finalizeExternalReviewReport(report), nil
	}
	output, err := commandOutputWithTimeout(resolvedPack, timeout, name, args...)
	report.RunnerOutput = output
	if err != nil {
		report.NeedsHuman = true
		report.Status = "failed"
		report.BlockedReason = "external reviewer command failed"
		report.NextSuggestedAction = "Inspect reviewer output, rerun the review if useful, or import a manual reviewer result."
		if isCommandTimeoutError(err) {
			report.Status = "blocked"
			report.BlockedReason = "external reviewer timed out"
			report.NextSuggestedAction = "Treat this reviewer as timed out; rerun with a larger timeout, import another reviewer, or explicitly record an optional-skipped review decision when project policy allows it."
			report.ActionsTaken = append(report.ActionsTaken, "Recorded reviewer timeout as blocked/timeout; no merge, push, cleanup, or direct proof is authorized.")
		}
		report.Evidence["blocked"] = append(report.Evidence["blocked"], err.Error())
		report.ResidualRisks = append(report.ResidualRisks, "External reviewer did not complete successfully; orchestrator must inspect the command output or record an explicit waiver.")
		return finalizeExternalReviewReport(report), nil
	}
	report.Status = "passed"
	report.Evidence["proxy"] = append(report.Evidence["proxy"], "External reviewer output captured from "+reviewer+".")
	report.Evidence["local"] = append(report.Evidence["local"], "Reviewer output path: "+outputPath)
	report.ActionsTaken = append(report.ActionsTaken, "Invoked external reviewer in read-only package review mode")
	report.NextSuggestedAction = "Import/inspect reviewer findings and compare them with package acceptance criteria before merge."
	return finalizeExternalReviewReport(report), nil
}

func externalReviewTimeout(timeoutMinutes int, timeoutSeconds int) time.Duration {
	if timeoutSeconds > 0 {
		return time.Duration(timeoutSeconds) * time.Second
	}
	if timeoutMinutes > 0 {
		return time.Duration(timeoutMinutes) * time.Minute
	}
	return 20 * time.Minute
}

func isCommandTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "timed out after")
}

func externalReviewTimeoutBlocked(report ExternalReviewReport) bool {
	return report.Status == "blocked" && strings.Contains(strings.ToLower(report.BlockedReason), "timed out")
}

func newExternalReviewReport(packageID, reviewer, packDir string) ExternalReviewReport {
	return ExternalReviewReport{
		SchemaVersion:  1,
		Command:        "review run",
		GeneratedAt:    nowISO(),
		Status:         "blocked",
		EvidenceLabel:  "proxy/advisory",
		Boundary:       externalReviewBoundary(),
		PackageID:      packageID,
		Reviewer:       reviewer,
		ReviewPackPath: packDir,
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken:        []string{"Prepared external package review runner"},
		NextSuggestedAction: "Fix external review setup, or run a supported reviewer manually and import the report.",
	}
}

func finalizeExternalReviewReport(report ExternalReviewReport) ExternalReviewReport {
	report.TaskIDs = uniqueSortedStrings(report.TaskIDs)
	report.ResidualRisks = uniqueSortedStrings(report.ResidualRisks)
	report.ActionsTaken = uniqueSortedStrings(report.ActionsTaken)
	report.Evidence = normalizedEvidence(report.Evidence)
	report.AuthorizationMatrix = externalReviewAuthorizationMatrix()
	if report.NextSuggestedAction == "" {
		report.NextSuggestedAction = "Treat this reviewer output as advisory input to the package acceptance decision."
	}
	return report
}

func externalReviewBoundary() string {
	return "External reviewer output is proxy/advisory evidence only. It may find issues, but it does not authorize implementation, merge, push, cleanup, release, deploy, or direct runtime/device/provider proof."
}

func externalReviewerCommand(reviewer, promptPath string) (string, []string, []string, error) {
	switch strings.ToLower(strings.TrimSpace(reviewer)) {
	case "pi":
		args := []string{
			"-p",
			"--no-session",
			"--no-extensions",
			"--no-skills",
			"--no-context-files",
			"--thinking", "high",
			"--tools", "read,grep,ls",
			"@" + promptPath,
			"Review this package using the instructions in the attached prompt. Do not edit files.",
		}
		return "pi", args, append([]string{"pi"}, args...), nil
	case "claude":
		promptData, err := os.ReadFile(promptPath)
		if err != nil {
			return "", nil, nil, err
		}
		args := []string{
			"-p",
			"--output-format", "text",
			"--permission-mode", "plan",
			"--tools", "Read,Grep,Glob",
			"--add-dir", filepath.Dir(promptPath),
			"--append-system-prompt", string(promptData),
			"Review the package using reviewer-prompt.md and adjacent review-pack files. Do not edit files.",
		}
		display := []string{"claude", "-p", "--output-format", "text", "--permission-mode", "plan", "--tools", "Read,Grep,Glob", "--add-dir", filepath.Dir(promptPath), "--append-system-prompt", "<reviewer-prompt.md>", "<review request>"}
		return "claude", args, display, nil
	default:
		return "", nil, nil, fmt.Errorf("unsupported reviewer %q; supported reviewers: pi, claude", reviewer)
	}
}

func runReviewPolicy(repoPath, configPath, packageID, risk string, taskCount int) ReviewPolicyReport {
	repoPath = expandPath(repoPath)
	if repoPath == "" {
		repoPath = "."
	}
	policy, resolvedConfig, loadEvidence, loadErr := loadReviewPolicy(repoPath, configPath)
	report := ReviewPolicyReport{
		SchemaVersion:   1,
		Command:         "review policy check",
		GeneratedAt:     nowISO(),
		Status:          "passed",
		EvidenceLabel:   "local/static",
		Boundary:        "Review policy is local/static planning evidence only. It does not run reviewers, merge, push, cleanup, dispatch, deploy, or produce direct runtime/device/provider proof.",
		RepoPath:        repoPath,
		ConfigPath:      resolvedConfig,
		PackageID:       strings.TrimSpace(packageID),
		Risk:            normalizedReviewRisk(risk),
		TaskCount:       taskCount,
		Policy:          policy,
		ManualReviewers: append([]string(nil), policy.ManualReviewers...),
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Loaded review policy configuration",
			"Checked reviewer command availability from local PATH",
			"Computed package-level review recommendation",
		},
		NextSuggestedAction: "Use pack review to generate a package handoff, then run or import the recommended reviewer evidence before package acceptance.",
	}
	report.Evidence["local"] = append(report.Evidence["local"], loadEvidence...)
	if loadErr != nil {
		report.Status = "blocked"
		report.NeedsHuman = true
		report.BlockedReason = "could not load review policy"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], loadErr.Error())
		report.NextSuggestedAction = "Fix review policy JSON or rerun without --config to use built-in defaults."
		return finalizeReviewPolicyReport(report)
	}
	if report.Risk == "" {
		report.Risk = "medium"
	}
	decision := reviewDecisionForRisk(policy, report.Risk, taskCount)
	report.ReviewDecision = decision
	report.ReviewRequired = decision == "one-reviewer" || decision == "two-reviewers"
	report.ReviewerAvailability = reviewPolicyAvailability(policy)
	report.RecommendedReviewers = reviewPolicyRecommendedReviewers(policy, decision, report.ReviewerAvailability)
	for _, reviewer := range report.RecommendedReviewers {
		if reviewer.Status != "available" {
			report.MissingReviewers = append(report.MissingReviewers, reviewer.Name)
		}
	}
	if report.ReviewRequired && len(report.MissingReviewers) > 0 {
		report.NeedsHuman = true
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Recommended reviewer(s) unavailable: "+strings.Join(report.MissingReviewers, ", "))
		report.NextSuggestedAction = "Generate the review pack, run available reviewers, and import manual reviewer output for missing reviewer(s)."
	} else if report.ReviewRequired {
		report.Evidence["local"] = append(report.Evidence["local"], "Required package review can be run with configured local reviewer command(s).")
	} else {
		report.Evidence["local"] = append(report.Evidence["local"], "External package review is optional under the current local/static policy.")
		report.NextSuggestedAction = "Generate a review pack only if the orchestrator wants a portable handoff; otherwise continue normal acceptance gates."
	}
	report.Evidence["blocked"] = append(report.Evidence["blocked"], "External reviewer output remains proxy/advisory and cannot authorize merge/push/deploy/direct proof.")
	return finalizeReviewPolicyReport(report)
}

func loadReviewPolicy(repoPath string, configPath string) (ReviewPolicy, string, []string, error) {
	policy := defaultReviewPolicy()
	evidence := []string{}
	path := strings.TrimSpace(configPath)
	if path == "" {
		path = filepath.Join(repoPath, defaultStateDir, "review-policy.json")
	} else {
		path = expandPath(path)
		if !filepath.IsAbs(path) {
			path = filepath.Join(repoPath, path)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if strings.TrimSpace(configPath) == "" && errors.Is(err, os.ErrNotExist) {
			evidence = append(evidence, "No repo-local review policy found; using built-in defaults.")
			return policy, path, evidence, nil
		}
		return policy, path, evidence, err
	}
	if err := json.Unmarshal(data, &policy); err != nil {
		return policy, path, evidence, err
	}
	policy = normalizeReviewPolicy(policy)
	evidence = append(evidence, "Loaded repo-local review policy: "+path)
	return policy, path, evidence, nil
}

func defaultReviewPolicy() ReviewPolicy {
	return normalizeReviewPolicy(ReviewPolicy{
		ReviewPolicyVersion: 1,
		DefaultMode:         "package-boundary",
		PrimaryReviewer:     "pi",
		SecondaryReviewer:   "claude",
		FallbackReviewers:   []string{"codex"},
		ManualReviewers:     []string{"deepseek", "human"},
		Trigger: ReviewPolicyTrigger{
			MinTasksInPackage:    3,
			MaxTasksBeforeReview: 5,
			RequireForRisk: []string{
				"shared-contract",
				"db-migration",
				"api-envelope",
				"auth-security",
				"payment",
				"hardware",
				"provider",
				"pre-prod",
			},
		},
		Decision: ReviewPolicyDecision{
			LowRisk:                "optional",
			MediumRisk:             "one-reviewer",
			HighRisk:               "two-reviewers",
			ExternalReviewEvidence: "proxy/advisory",
		},
		Reviewers: map[string]ReviewPolicyReviewer{
			"pi": {
				Enabled:        true,
				TimeoutMinutes: 15,
				Tools:          []string{"read", "grep", "find", "ls"},
				Command:        "pi",
			},
			"claude": {
				Enabled:        true,
				TimeoutMinutes: 20,
				Tools:          []string{"Read", "Grep", "Glob"},
				PermissionMode: "plan",
				MaxBudgetUSD:   3,
				Command:        "claude",
			},
			"codex": {
				Enabled:        false,
				TimeoutMinutes: 15,
				Command:        "codex",
				Note:           "Same-family fallback only; not a replacement for independent review.",
			},
		},
	})
}

func normalizeReviewPolicy(policy ReviewPolicy) ReviewPolicy {
	if policy.ReviewPolicyVersion == 0 {
		policy.ReviewPolicyVersion = 1
	}
	if strings.TrimSpace(policy.DefaultMode) == "" {
		policy.DefaultMode = "package-boundary"
	}
	if strings.TrimSpace(policy.PrimaryReviewer) == "" {
		policy.PrimaryReviewer = "pi"
	}
	if strings.TrimSpace(policy.SecondaryReviewer) == "" {
		policy.SecondaryReviewer = "claude"
	}
	if policy.Trigger.MinTasksInPackage == 0 {
		policy.Trigger.MinTasksInPackage = 3
	}
	if policy.Trigger.MaxTasksBeforeReview == 0 {
		policy.Trigger.MaxTasksBeforeReview = 5
	}
	if policy.Decision.LowRisk == "" {
		policy.Decision.LowRisk = "optional"
	}
	if policy.Decision.MediumRisk == "" {
		policy.Decision.MediumRisk = "one-reviewer"
	}
	if policy.Decision.HighRisk == "" {
		policy.Decision.HighRisk = "two-reviewers"
	}
	if policy.Decision.ExternalReviewEvidence == "" {
		policy.Decision.ExternalReviewEvidence = "proxy/advisory"
	}
	if policy.Reviewers == nil {
		policy.Reviewers = map[string]ReviewPolicyReviewer{}
	}
	for name, reviewer := range policy.Reviewers {
		if reviewer.Command == "" {
			reviewer.Command = name
		}
		policy.Reviewers[name] = reviewer
	}
	return policy
}

func normalizedReviewRisk(risk string) string {
	risk = strings.ToLower(strings.TrimSpace(risk))
	switch risk {
	case "", "medium", "normal":
		return "medium"
	case "low", "high":
		return risk
	default:
		return risk
	}
}

func reviewDecisionForRisk(policy ReviewPolicy, risk string, taskCount int) string {
	risk = normalizedReviewRisk(risk)
	switch risk {
	case "low":
		if taskCount >= policy.Trigger.MaxTasksBeforeReview && policy.Trigger.MaxTasksBeforeReview > 0 {
			return policy.Decision.MediumRisk
		}
		return policy.Decision.LowRisk
	case "high":
		return policy.Decision.HighRisk
	default:
		if taskCount > 0 && taskCount < policy.Trigger.MinTasksInPackage {
			return "optional"
		}
		return policy.Decision.MediumRisk
	}
}

func reviewPolicyAvailability(policy ReviewPolicy) []ReviewPolicyReviewerStatus {
	names := []string{}
	seen := map[string]bool{}
	for _, name := range append([]string{policy.PrimaryReviewer, policy.SecondaryReviewer}, policy.FallbackReviewers...) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	for name := range policy.Reviewers {
		if strings.TrimSpace(name) == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Strings(names)
	statuses := []ReviewPolicyReviewerStatus{}
	for _, name := range names {
		reviewer := policy.Reviewers[name]
		command := reviewer.Command
		if command == "" {
			command = name
		}
		status := ReviewPolicyReviewerStatus{Name: name, Enabled: reviewer.Enabled, Command: command}
		if !reviewer.Enabled {
			status.Reason = "reviewer disabled by policy"
			statuses = append(statuses, status)
			continue
		}
		path, err := exec.LookPath(command)
		if err != nil {
			status.Reason = "command not found on PATH"
			statuses = append(statuses, status)
			continue
		}
		status.Available = true
		status.Path = path
		status.Reason = "command available on PATH"
		statuses = append(statuses, status)
	}
	return statuses
}

func reviewPolicyRecommendedReviewers(policy ReviewPolicy, decision string, availability []ReviewPolicyReviewerStatus) []ReviewPolicyReviewerDecision {
	required := 0
	switch decision {
	case "one-reviewer":
		required = 1
	case "two-reviewers":
		required = 2
	default:
		return nil
	}
	candidates := []struct {
		name string
		role string
	}{
		{policy.PrimaryReviewer, "primary"},
		{policy.SecondaryReviewer, "secondary"},
	}
	for _, name := range policy.FallbackReviewers {
		candidates = append(candidates, struct {
			name string
			role string
		}{name, "fallback"})
	}
	availabilityByName := map[string]ReviewPolicyReviewerStatus{}
	for _, status := range availability {
		availabilityByName[status.Name] = status
	}
	decisions := []ReviewPolicyReviewerDecision{}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		name := strings.TrimSpace(candidate.name)
		if name == "" || seen[name] || len(decisions) >= required {
			continue
		}
		seen[name] = true
		status := availabilityByName[name]
		reviewer := policy.Reviewers[name]
		decision := ReviewPolicyReviewerDecision{
			Name:           name,
			Role:           candidate.role,
			Status:         "missing",
			Reason:         "reviewer command is not available",
			TimeoutMinutes: reviewer.TimeoutMinutes,
			EvidenceLabel:  policy.Decision.ExternalReviewEvidence,
		}
		if !status.Enabled {
			decision.Status = "disabled"
			decision.Reason = status.Reason
		} else if status.Available {
			decision.Status = "available"
			decision.Reason = "configured reviewer command is available"
		} else if status.Reason != "" {
			decision.Reason = status.Reason
		}
		decisions = append(decisions, decision)
	}
	return decisions
}

func finalizeReviewPolicyReport(report ReviewPolicyReport) ReviewPolicyReport {
	report.Evidence = normalizedEvidence(report.Evidence)
	report.MissingReviewers = uniqueSortedStrings(report.MissingReviewers)
	report.ManualReviewers = uniqueSortedStrings(report.ManualReviewers)
	report.ActionsTaken = uniqueSortedStrings(report.ActionsTaken)
	if report.Status == "" {
		report.Status = "passed"
	}
	return report
}

func commandOutputWithTimeout(cwd string, timeout time.Duration, name string, args ...string) (string, error) {
	if timeout <= 0 {
		timeout = 20 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	output := strings.TrimSpace(string(out))
	if ctx.Err() == context.DeadlineExceeded {
		return output, fmt.Errorf("%s timed out after %s", name, timeout)
	}
	if err != nil {
		if output == "" {
			return output, err
		}
		return output, fmt.Errorf("%s", output)
	}
	return output, nil
}

func recordExternalReviewRun(ledgerPath string, report ExternalReviewReport) error {
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return err
	}
	run := RoutineRun{
		At:                  nowISO(),
		RoutineID:           "external-reviewer",
		PackageID:           report.PackageID,
		Reviewer:            report.Reviewer,
		ReportPath:          firstNonEmpty(report.ReportPath, report.OutputPath),
		Status:              report.Status,
		FindingCounts:       report.FindingCounts,
		Evidence:            normalizedEvidence(report.Evidence),
		ActionsTaken:        append([]string(nil), report.ActionsTaken...),
		NeedsHuman:          report.NeedsHuman,
		BlockedReason:       report.BlockedReason,
		NextSuggestedAction: report.NextSuggestedAction,
	}
	if len(report.TaskIDs) == 1 {
		run.TaskID = report.TaskIDs[0]
	}
	ledger.RoutineRuns = append(ledger.RoutineRuns, run)
	if err := saveLedger(ledgerPath, &ledger); err != nil {
		return err
	}
	return appendEvent(eventsPathForLedger(ledgerPath), map[string]any{
		"at":         run.At,
		"type":       "external-review",
		"status":     run.Status,
		"packageId":  run.PackageID,
		"reviewer":   run.Reviewer,
		"reportPath": run.ReportPath,
		"findings":   reviewFindingSummary(run.FindingCounts),
		"note":       run.NextSuggestedAction,
	})
}

func validateReviewFindingCounts(counts ReviewFindingCounts) error {
	if counts.P0 < 0 || counts.P1 < 0 || counts.P2 < 0 || counts.P3 < 0 || counts.Other < 0 {
		return errors.New("review finding counts cannot be negative")
	}
	return nil
}

func reviewFindingTotal(counts ReviewFindingCounts) int {
	return counts.P0 + counts.P1 + counts.P2 + counts.P3 + counts.Other
}

func reviewFindingsHasBlocking(counts ReviewFindingCounts) bool {
	return counts.P0 > 0 || counts.P1 > 0
}

func reviewFindingSummary(counts ReviewFindingCounts) string {
	return fmt.Sprintf("review findings p0=%d p1=%d p2=%d p3=%d other=%d", counts.P0, counts.P1, counts.P2, counts.P3, counts.Other)
}

func addReviewFindingCounts(left ReviewFindingCounts, right ReviewFindingCounts) ReviewFindingCounts {
	return ReviewFindingCounts{
		P0:    left.P0 + right.P0,
		P1:    left.P1 + right.P1,
		P2:    left.P2 + right.P2,
		P3:    left.P3 + right.P3,
		Other: left.Other + right.Other,
	}
}

func reviewPackTaskIDs(path string) ([]string, error) {
	var pack ReviewPack
	data, err := os.ReadFile(expandPath(path))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &pack); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, task := range pack.Tasks {
		if task.ID != "" {
			ids = append(ids, task.ID)
		}
	}
	return uniqueSortedStrings(ids), nil
}

func mergeEvidence(dst map[string][]string, src map[string][]string) {
	for _, label := range []string{"direct", "proxy", "local", "blocked"} {
		dst[label] = append(dst[label], src[label]...)
	}
}

func safeFileName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "unnamed"
	}
	var b strings.Builder
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
			continue
		}
		b.WriteRune('-')
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "unnamed"
	}
	return out
}
