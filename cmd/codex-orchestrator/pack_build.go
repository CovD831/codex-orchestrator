package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func cmdRunPRReviewerRoutine(args []string) error {
	fs := flag.NewFlagSet("run-routine pr-reviewer", flag.ExitOnError)
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	taskID := fs.String("task-id", "", "task id to inspect")
	writeReport := fs.String("write-report", "", "write routine report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *taskID == "" {
		return errors.New("run-routine pr-reviewer requires --task-id")
	}
	report, err := runPRReviewerRoutine(*ledgerPath, *taskID)
	if err != nil {
		return err
	}
	if err := validateRoutineRunReport(report); err != nil {
		return err
	}
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut || *writeReport == "" {
		return printJSON(report)
	}
	fmt.Printf("Wrote routine report: %s\n", *writeReport)
	return nil
}

func runPRReviewerRoutine(ledgerPath string, taskID string) (RoutineRunReport, error) {
	report := RoutineRunReport{
		RoutineID: "pr-reviewer",
		TaskID:    taskID,
		Status:    "blocked",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Loaded ledger task record",
		},
		NeedsHuman:          false,
		BlockedReason:       "",
		NextSuggestedAction: "Fix the blocked routine precondition, then rerun pr-reviewer.",
	}
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return report, err
	}
	taskIndex := findTaskIndex(ledger.Tasks, taskID)
	if taskIndex < 0 {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Task not found in ledger: "+taskID)
		report.BlockedReason = "task not found in ledger"
		return report, nil
	}
	task := ledger.Tasks[taskIndex]
	report.Evidence["local"] = append(report.Evidence["local"], "Task exists in ledger: "+task.ID)
	if task.Worktree == "" {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Ledger task has no worktree path.")
		report.ActionsTaken = append(report.ActionsTaken, "Checked task worktree path")
		report.BlockedReason = "task worktree path is missing"
		return report, nil
	}
	worktree := expandPath(task.Worktree)
	if info, err := os.Stat(worktree); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Worktree does not exist: %s", worktree))
		report.ActionsTaken = append(report.ActionsTaken, "Checked task worktree path")
		report.BlockedReason = "task worktree is missing"
		return report, nil
	} else if !info.IsDir() {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Worktree path is not a directory: %s", worktree))
		report.ActionsTaken = append(report.ActionsTaken, "Checked task worktree path")
		report.BlockedReason = "task worktree path is not a directory"
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Worktree exists: "+worktree)
	report.ActionsTaken = append(report.ActionsTaken, "Inspected task worktree git state")

	statusOut, err := gitOutput(worktree, "status", "--short", "--branch")
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git status --short --branch failed: "+err.Error())
		report.BlockedReason = "could not inspect task worktree git status"
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "git status --short --branch:\n"+statusOut)

	branch := currentBranch(statusOut)
	if task.Branch != "" {
		if branch == "" {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "Expected branch "+task.Branch+", but current branch could not be determined.")
			report.BlockedReason = "could not determine current branch"
			return report, nil
		}
		if branch != task.Branch {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Expected branch %s, found %s.", task.Branch, branch))
			report.BlockedReason = "task worktree branch does not match ledger branch"
			return report, nil
		}
		report.Evidence["local"] = append(report.Evidence["local"], "Branch matches ledger branch: "+branch)
	}

	if hasDirtyChanges(statusOut) {
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], "Worktree has uncommitted changes; routine is read-only and did not stage or modify them.")
		report.NextSuggestedAction = "Return to the same task worker for commit, cleanup, or explicit handoff of the dirty diff."
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Worktree is clean.")

	base := strings.TrimSpace(task.BaseCommit)
	if base == "" || allZeros(base) {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Task has no comparable baseCommit.")
		report.BlockedReason = "task baseCommit is missing"
		return report, nil
	}

	countOut, err := gitOutput(worktree, "rev-list", "--count", base+"..HEAD")
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git rev-list --count "+base+"..HEAD failed: "+err.Error())
		report.BlockedReason = "could not compare task branch with baseCommit"
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "git rev-list --count "+base+"..HEAD: "+countOut)
	if strings.TrimSpace(countOut) == "0" {
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], "No commits are present after baseCommit.")
		report.NextSuggestedAction = "Do not merge; ask the task worker for a committed implementation or mark the task abandoned."
		return report, nil
	}

	nameStatusOut, err := gitOutput(worktree, "diff", "--name-status", base+"..HEAD")
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git diff --name-status "+base+"..HEAD failed: "+err.Error())
		report.BlockedReason = "could not inspect task branch diff"
		return report, nil
	}
	if nameStatusOut == "" {
		nameStatusOut = "(no changed files)"
	}
	report.Evidence["local"] = append(report.Evidence["local"], "git diff --name-status "+base+"..HEAD:\n"+nameStatusOut)
	report.ActionsTaken = append(report.ActionsTaken, "Checked committed file list against baseCommit")

	changedPaths := parseNameStatusPaths(nameStatusOut)
	checklistFailures, checklistWarnings := evaluateReviewChecklist(task, changedPaths)
	report.ActionsTaken = append(report.ActionsTaken, "Generated local/static automated review checklist")
	checklistFailed := len(checklistFailures) > 0
	if len(checklistFailures) > 0 {
		report.Evidence["local"] = append(report.Evidence["local"], checklistFailures...)
	}
	report.Evidence["local"] = append(report.Evidence["local"], checklistWarnings...)
	if reviewChecklistNeedsHuman(checklistWarnings) {
		report.NeedsHuman = true
	}

	diffCheckOut, err := gitOutput(worktree, "diff", "--check", base+"..HEAD")
	if err != nil {
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], "git diff --check "+base+"..HEAD failed:\n"+err.Error())
		report.NextSuggestedAction = "Return to the same task worker to fix whitespace/conflict-marker issues, then rerun pr-reviewer."
		return report, nil
	}
	if diffCheckOut == "" {
		diffCheckOut = "passed with no output"
	}
	report.Evidence["local"] = append(report.Evidence["local"], "git diff --check "+base+"..HEAD: "+diffCheckOut)
	report.ActionsTaken = append(report.ActionsTaken, "Ran read-only committed diff checks")

	if checklistFailed {
		report.Status = "failed"
		report.NextSuggestedAction = "Return to the same task worker for a bounded fixup of the automated review checklist failures, then rerun pr-reviewer."
		return report, nil
	}

	report.Status = "passed"
	report.BlockedReason = ""
	report.NextSuggestedAction = "Review the local/static checklist and rerun narrow task gates before any separate merge decision; record it with record-routine-run --report-json only if the evidence is sufficient."
	return report, nil
}

func parseNameStatusPaths(nameStatus string) []string {
	paths := []string{}
	for _, line := range strings.Split(nameStatus, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "(") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		for _, path := range fields[1:] {
			path = normalizeRepoPath(path)
			if path != "" {
				paths = append(paths, path)
			}
		}
	}
	return uniqueSortedStrings(paths)
}

func evaluateReviewChecklist(task Task, changedPaths []string) ([]string, []string) {
	failures := []string{}
	warnings := []string{}
	allowed := cleanPathPatterns(task.WriteSet["allowed"])
	forbidden := cleanPathPatterns(task.WriteSet["forbidden"])
	if len(allowed) == 0 && len(forbidden) == 0 {
		warnings = append(warnings, "Automated review checklist: ledger writeSet has no allowed/forbidden paths; path-boundary check is advisory-only.")
	} else {
		warnings = append(warnings, fmt.Sprintf("Automated review checklist: ledger writeSet allowed=%s forbidden=%s.", formatStringList(allowed), formatStringList(forbidden)))
		if len(allowed) > 0 {
			outsideAllowed := pathsOutsidePatterns(changedPaths, allowed)
			if len(outsideAllowed) > 0 {
				failures = append(failures, "Automated review checklist failed: changed path(s) outside ledger allowed writeSet: "+formatStringList(outsideAllowed)+".")
			} else {
				warnings = append(warnings, "Automated review checklist: all changed paths fit the ledger allowed writeSet.")
				if matches := pathsMatchingPatternRules(changedPaths, allowed); len(matches) > 0 {
					warnings = append(warnings, "Automated review checklist: allowed path matches="+formatStringList(matches)+".")
				}
			}
		}
		if len(forbidden) > 0 {
			forbiddenHits := pathsMatchingPatterns(changedPaths, forbidden)
			if len(forbiddenHits) > 0 {
				failures = append(failures, "Automated review checklist failed: changed path(s) match ledger forbidden writeSet: "+formatStringList(forbiddenHits)+".")
				if matches := pathsMatchingPatternRules(changedPaths, forbidden); len(matches) > 0 {
					failures = append(failures, "Automated review checklist failed: forbidden path matches="+formatStringList(matches)+".")
				}
			} else {
				warnings = append(warnings, "Automated review checklist: no changed paths matched the ledger forbidden writeSet.")
			}
		}
	}

	warnings = append(warnings, reviewSignalEvidence(changedPaths)...)
	if len(task.Gates) > 0 {
		warnings = append(warnings, "Automated review checklist: suggested narrow gate(s) from ledger task: "+formatStringList(task.Gates)+".")
	} else {
		warnings = append(warnings, "Automated review checklist: no ledger task gates are recorded; reviewer should choose the narrowest credible local gate before merge.")
	}
	return failures, warnings
}

func reviewSignalEvidence(changedPaths []string) []string {
	signals := []string{}
	if anyPathHasPrefix(changedPaths, "docs/reviews/") {
		signals = append(signals, "Automated review checklist: review artifact signal found under docs/reviews/.")
	} else {
		signals = append(signals, "Automated review checklist warning: no changed review artifact under docs/reviews/ was locally detectable.")
	}
	if anyPathLooksLikeArtifact(changedPaths) {
		signals = append(signals, "Automated review checklist: artifact/report evidence path signal found in changed files.")
	} else {
		signals = append(signals, "Automated review checklist warning: no changed artifact/report evidence path was locally detectable.")
	}
	if anyPathContainsFold(changedPaths, []string{"self-review", "self_review", "selfreview", "handoff", "review"}) {
		signals = append(signals, "Automated review checklist: self-review or handoff filename signal found in changed files.")
	} else {
		signals = append(signals, "Automated review checklist warning: worker self-review is not locally detectable from changed filenames; verify the final handoff before merge.")
	}
	if anyPathContainsFold(changedPaths, []string{"evidence", "proof", "report", "review"}) {
		signals = append(signals, "Automated review checklist: evidence-label review signal found in changed filenames.")
	} else {
		signals = append(signals, "Automated review checklist warning: evidence-label review signal is not locally detectable from changed filenames; verify direct/proxy/local/blocked claims manually.")
	}
	return signals
}

func reviewChecklistNeedsHuman(warnings []string) bool {
	for _, warning := range warnings {
		if strings.Contains(strings.ToLower(warning), "warning:") {
			return true
		}
	}
	return false
}

func buildMergeReadinessPack(repoPath string, ledgerPath string, taskID string) (MergeReadinessPack, error) {
	report := newMergeReadinessPack(repoPath, ledgerPath, taskID)
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return report, err
	}
	report.RepoPath = ledger.ProjectRoot
	if strings.TrimSpace(report.RepoPath) == "" {
		report.RepoPath = repoPath
	}
	taskIndex := findTaskIndex(ledger.Tasks, taskID)
	if taskIndex < 0 {
		report.Status = "blocked"
		report.BlockedReason = "task not found in ledger"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Task not found in ledger: "+taskID)
		report.ResidualRisks = append(report.ResidualRisks, "No merge-readiness package can be built without a ledger task record.")
		report.NeedsHuman = true
		return report, nil
	}
	task := ledger.Tasks[taskIndex]
	report.Task = mergeReadinessTaskSummary(task)
	report.RecordedGates = append([]string(nil), task.Gates...)
	report.Evidence["local"] = append(report.Evidence["local"], "Loaded ledger task record: "+task.ID)

	observation := inspectTask(task, 15*time.Minute)
	report.ObservedStatus = observation.Status
	report.ActionsTaken = append(report.ActionsTaken, "Classified task state using local ledger and git worktree evidence")
	report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf("Observed task status from local git state: %s.", observation.Status))
	if task.Status != "completed-unreviewed" && observation.Status != "completed-unreviewed" {
		report.NeedsHuman = true
		report.ResidualRisks = append(report.ResidualRisks, fmt.Sprintf("Task is not clearly completed-unreviewed (ledger=%s observed=%s).", emptyToUnknown(task.Status), emptyToUnknown(observation.Status)))
	}

	if task.Worktree == "" {
		report.Status = "blocked"
		report.BlockedReason = "task worktree path is missing"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Ledger task has no worktree path.")
		report.ResidualRisks = append(report.ResidualRisks, "Worktree evidence is unavailable.")
		report.NeedsHuman = true
		return finalizeMergeReadinessPack(report), nil
	}
	worktree := expandPath(task.Worktree)
	if info, err := os.Stat(worktree); err != nil {
		report.Status = "blocked"
		report.BlockedReason = "task worktree is missing"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Worktree does not exist: %s", worktree))
		report.ResidualRisks = append(report.ResidualRisks, "Local git evidence could not be collected from the worker worktree.")
		report.NeedsHuman = true
		return finalizeMergeReadinessPack(report), nil
	} else if !info.IsDir() {
		report.Status = "blocked"
		report.BlockedReason = "task worktree path is not a directory"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Worktree path is not a directory: %s", worktree))
		report.NeedsHuman = true
		return finalizeMergeReadinessPack(report), nil
	}
	report.ActionsTaken = append(report.ActionsTaken, "Inspected worker worktree git status")

	statusOut, err := gitOutput(worktree, "status", "--short", "--branch")
	report.GitStatus = CommandResult{Command: "git status --short --branch"}
	if err != nil {
		report.Status = "blocked"
		report.BlockedReason = "could not inspect task worktree git status"
		report.GitStatus.Status = "blocked"
		report.GitStatus.Output = err.Error()
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git status --short --branch failed: "+err.Error())
		report.NeedsHuman = true
		return finalizeMergeReadinessPack(report), nil
	}
	report.GitStatus.Status = "passed"
	report.GitStatus.Output = emptyDefault(statusOut, "(no output)")
	report.Evidence["local"] = append(report.Evidence["local"], "git status --short --branch:\n"+report.GitStatus.Output)

	actualBranch := currentBranch(statusOut)
	report.Task.ActualBranch = actualBranch
	if task.Branch != "" {
		if actualBranch == "" {
			report.Status = "blocked"
			report.BlockedReason = "could not determine current branch"
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "Expected branch "+task.Branch+", but current branch could not be determined.")
			report.NeedsHuman = true
			return finalizeMergeReadinessPack(report), nil
		}
		if actualBranch != task.Branch {
			report.Status = "blocked"
			report.BlockedReason = "task worktree branch does not match ledger branch"
			report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Expected branch %s, found %s.", task.Branch, actualBranch))
			report.NeedsHuman = true
			return finalizeMergeReadinessPack(report), nil
		}
		report.Evidence["local"] = append(report.Evidence["local"], "Branch matches ledger branch: "+actualBranch)
	}
	if hasDirtyChangesIgnoringStateDir(statusOut) {
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], "Worktree has uncommitted changes; pack did not stage, commit, or modify them.")
		report.ResidualRisks = append(report.ResidualRisks, "Uncommitted worker changes must be classified before merge readiness can be accepted.")
		report.NeedsHuman = true
		return finalizeMergeReadinessPack(report), nil
	}
	if hasDirtyChanges(statusOut) {
		stateDirLines := stateDirStatusLines(statusOut)
		report.Evidence["local"] = append(report.Evidence["local"], defaultStateDir+"/ changes are local orchestration state only and do not count as business dirty work for merge-readiness.")
		if len(stateDirLines) > 0 {
			report.Evidence["local"] = append(report.Evidence["local"], defaultStateDir+"/ status:\n"+strings.Join(stateDirLines, "\n"))
		}
		report.ResidualRisks = append(report.ResidualRisks, defaultStateDir+"/ contains local/static orchestration state changes; do not treat them as product proof or committed business changes.")
	} else {
		report.Evidence["local"] = append(report.Evidence["local"], "Worktree is clean.")
	}

	base := strings.TrimSpace(task.BaseCommit)
	if base == "" || allZeros(base) {
		report.Status = "blocked"
		report.BlockedReason = "task baseCommit is missing"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Task has no comparable baseCommit.")
		report.ResidualRisks = append(report.ResidualRisks, "Commit count and diff cannot be bounded without baseCommit.")
		report.NeedsHuman = true
		return finalizeMergeReadinessPack(report), nil
	}

	countOut, err := gitOutput(worktree, "rev-list", "--count", base+"..HEAD")
	if err != nil {
		report.Status = "blocked"
		report.BlockedReason = "could not compare task branch with baseCommit"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git rev-list --count "+base+"..HEAD failed: "+err.Error())
		report.NeedsHuman = true
		return finalizeMergeReadinessPack(report), nil
	}
	commitCount, err := strconv.Atoi(strings.TrimSpace(countOut))
	if err != nil {
		report.Status = "blocked"
		report.BlockedReason = "could not parse commit count after baseCommit"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git rev-list --count "+base+"..HEAD returned an unparsable value: "+countOut)
		report.NeedsHuman = true
		return finalizeMergeReadinessPack(report), nil
	}
	report.CommitCountAfterBase = &commitCount
	report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf("git rev-list --count %s..HEAD: %d", base, commitCount))
	if commitCount == 0 {
		report.Status = "failed"
		report.ResidualRisks = append(report.ResidualRisks, "No commits are present after baseCommit.")
		report.NeedsHuman = true
		return finalizeMergeReadinessPack(report), nil
	}

	nameStatusOut, err := gitOutput(worktree, "diff", "--name-status", base+"..HEAD")
	if err != nil {
		report.Status = "blocked"
		report.BlockedReason = "could not inspect task branch diff"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git diff --name-status "+base+"..HEAD failed: "+err.Error())
		report.NeedsHuman = true
		return finalizeMergeReadinessPack(report), nil
	}
	if strings.TrimSpace(nameStatusOut) == "" {
		nameStatusOut = "(no changed files)"
	}
	report.DiffNameStatus = parseNameStatusEntries(nameStatusOut)
	report.ChangedPaths = parseNameStatusPaths(nameStatusOut)
	report.ActionsTaken = append(report.ActionsTaken, "Collected committed diff name-status against baseCommit")
	report.Evidence["local"] = append(report.Evidence["local"], "git diff --name-status "+base+"..HEAD:\n"+nameStatusOut)

	report.PathCheck = evaluateMergeReadinessPathCheck(task, report.ChangedPaths)
	report.ActionsTaken = append(report.ActionsTaken, "Checked committed paths against ledger allowed/forbidden writeSet")
	report.Evidence["local"] = append(report.Evidence["local"], report.PathCheck.Summary)
	if report.PathCheck.Status == "failed" {
		report.Status = "failed"
		report.NeedsHuman = true
		report.ResidualRisks = append(report.ResidualRisks, "Committed paths violate the ledger writeSet boundary.")
	}
	if report.PathCheck.Status == "warning" {
		report.NeedsHuman = true
		report.ResidualRisks = append(report.ResidualRisks, "Ledger writeSet is incomplete, so path-boundary proof is advisory only.")
	}

	diffCheckOut, err := gitOutput(worktree, "diff", "--check", base+"..HEAD")
	report.DiffCheck = CommandResult{Command: "git diff --check " + base + "..HEAD"}
	if err != nil {
		report.DiffCheck.Status = "failed"
		report.DiffCheck.Output = err.Error()
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], report.DiffCheck.Command+" failed:\n"+err.Error())
		report.ResidualRisks = append(report.ResidualRisks, "Whitespace or conflict-marker issues must be fixed before merge.")
		report.NeedsHuman = true
	} else {
		report.DiffCheck.Status = "passed"
		report.DiffCheck.Output = emptyDefault(diffCheckOut, "passed with no output")
		report.Evidence["local"] = append(report.Evidence["local"], report.DiffCheck.Command+": "+report.DiffCheck.Output)
	}
	report.ActionsTaken = append(report.ActionsTaken, "Ran read-only committed diff whitespace/conflict-marker check")

	report.Signals = detectMergeReadinessSignals(task, report.ChangedPaths)
	report.ActionsTaken = append(report.ActionsTaken, "Collected review doc, artifact, self-review, evidence-label, and docs-drift signals from committed paths")
	for _, missing := range report.Signals.Missing {
		report.NeedsHuman = true
		report.ResidualRisks = append(report.ResidualRisks, missing)
	}
	report.SuggestedGates = suggestedMergeReadinessGates(task, report.ChangedPaths, base)
	if len(task.Gates) == 0 {
		report.NeedsHuman = true
		report.ResidualRisks = append(report.ResidualRisks, "No ledger gates are recorded; reviewer must choose credible gates before merge.")
	}
	if report.Status == "passed" && report.NeedsHuman {
		report.NextSuggestedAction = "Use this local/static pack for human review, rerun the suggested gates, and only then make a separate merge decision."
	}
	return finalizeMergeReadinessPack(report), nil
}

func newMergeReadinessPack(repoPath string, ledgerPath string, taskID string) MergeReadinessPack {
	return MergeReadinessPack{
		SchemaVersion: 1,
		Command:       "pack merge-readiness",
		GeneratedAt:   nowISO(),
		Status:        "passed",
		EvidenceLabel: "local/static",
		Boundary:      "This pack is local/static review evidence only. It is not runtime, production, device, payment, hardware, or direct Codex App worker proof, and it does not merge, push, cleanup, dispatch, or edit git state.",
		LedgerPath:    ledgerPath,
		RepoPath:      repoPath,
		Task: MergeReadinessTaskSummary{
			ID: taskID,
		},
		PathCheck: MergeReadinessPathCheck{Status: "not-run", Summary: "Path check did not run."},
		DiffCheck: CommandResult{Command: "git diff --check", Status: "not-run"},
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Loaded local merge-readiness pack inputs",
		},
		NextSuggestedAction: "Review this local/static pack, rerun appropriate gates, and make any merge/push/cleanup decision separately.",
	}
}

func finalizeMergeReadinessPack(report MergeReadinessPack) MergeReadinessPack {
	report.ResidualRisks = uniqueSortedStrings(report.ResidualRisks)
	report.RecordedGates = uniqueSortedStrings(report.RecordedGates)
	report.SuggestedGates = uniqueSortedStrings(report.SuggestedGates)
	report.ChangedPaths = uniqueSortedStrings(report.ChangedPaths)
	report.Evidence = normalizedEvidence(report.Evidence)
	report.LiveProofGate = mergeReadinessLiveProofGate(report)
	report.AuthorizationMatrix = mergeReadinessAuthorizationMatrix(report)
	report.ClaimVerification = mergeReadinessClaimVerification(report)
	if report.ClaimVerification.Status != "passed" {
		report.NeedsHuman = true
		report.ResidualRisks = append(report.ResidualRisks, report.ClaimVerification.Summary)
	}
	if report.Status == "blocked" && report.BlockedReason == "" {
		report.BlockedReason = "merge-readiness pack could not collect required local/static evidence"
	}
	if report.Status == "failed" {
		report.NextSuggestedAction = "Return to the same worker for bounded fixups, then regenerate the merge-readiness pack."
	}
	if report.Status == "blocked" {
		report.NextSuggestedAction = "Resolve the blocked local/static evidence precondition, then regenerate the merge-readiness pack."
	}
	report.AcceptanceReport = mergeReadinessAcceptanceReport(report)
	return report
}

func buildConsultationRequestPack(repoPath string, ledgerPath string, taskID string) (ConsultationRequestPack, error) {
	report := newConsultationRequestPack(repoPath, ledgerPath, taskID)
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return report, err
	}
	report.RepoPath = ledger.ProjectRoot
	if strings.TrimSpace(report.RepoPath) == "" {
		report.RepoPath = repoPath
	}
	taskIndex := findTaskIndex(ledger.Tasks, taskID)
	if taskIndex < 0 {
		report.Status = "blocked"
		report.Blocker = "Task not found in ledger: " + taskID
		report.BlockedReason = "task not found in ledger"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], report.Blocker)
		report.RequiredHumanInput = append(report.RequiredHumanInput, ConsultationHumanInput{
			Kind:     "ledger",
			Request:  "Provide a valid ledger task id or record the blocked task before requesting consultation.",
			Reason:   "The consultation pack is intentionally local/static and cannot reconstruct missing task state.",
			Required: true,
		})
		report.BranchWorktreeDisposition = ConsultationBranchDisposition{
			Recommendation: "not-applicable",
			Reason:         "No ledger task record exists, so no branch or worktree disposition can be inferred.",
		}
		report.DecisionOptions = defaultConsultationDecisionOptions(report.BranchWorktreeDisposition)
		return finalizeConsultationRequestPack(report), nil
	}

	task := ledger.Tasks[taskIndex]
	report.Task = consultationTaskSummary(task)
	report.RecordedGates = append([]string(nil), task.Gates...)
	report.EvidenceLabels = consultationEvidenceLabels(task, ledger.RoutineRuns)
	report.AttemptedPaths = consultationAttempts(task, ledger.RoutineRuns)
	report.ActionsTaken = append(report.ActionsTaken, "Loaded ledger task metadata, task history, recorded gates, and recent routine-run evidence")
	report.Evidence["local"] = append(report.Evidence["local"], "Loaded local ledger task record: "+task.ID)
	if len(task.Gates) > 0 {
		report.Evidence["local"] = append(report.Evidence["local"], "Recorded gates: "+strings.Join(task.Gates, " | "))
	}

	observation := inspectTask(task, 15*time.Minute)
	report.ObservedStatus = observation.Status
	report.ActionsTaken = append(report.ActionsTaken, "Classified task state using local ledger and git worktree metadata")
	report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf("Observed task status from local metadata: %s (%s).", observation.Status, observation.Signal))
	if observation.Note != "" {
		report.Evidence["local"] = append(report.Evidence["local"], "Observation note: "+observation.Note)
	}

	report.Blocker = consultationBlocker(task, observation, ledger.RoutineRuns)
	if report.Blocker != "" {
		report.BlockedReason = report.Blocker
		report.Evidence["blocked"] = append(report.Evidence["blocked"], report.Blocker)
	}
	report.RequiredHumanInput = consultationHumanInputs(task, observation, ledger.RoutineRuns, report.Blocker)
	report.BranchWorktreeDisposition = consultationBranchDisposition(task, observation)
	report.DecisionOptions = defaultConsultationDecisionOptions(report.BranchWorktreeDisposition)
	report.NextSafeAction = consultationNextSafeAction(task, observation, report.RequiredHumanInput)
	report.NextSuggestedAction = report.NextSafeAction

	if observation.Status != "blocked" && observation.Status != "stale-needs-inspection" && !consultationNeedsHuman(task, ledger.RoutineRuns) {
		report.Status = "passed"
		report.ResidualRisks = append(report.ResidualRisks, "Task is not locally classified as blocked or stale; this pack is still only a consultation draft, not proof of task correctness.")
	} else {
		report.Status = "blocked"
	}
	report.NeedsHuman = len(report.RequiredHumanInput) > 0 || report.Status == "blocked"
	report.ResidualRisks = append(report.ResidualRisks,
		"Actual product decision or human/physical action remains outside this local/static pack.",
		"No direct runtime, production, device, payment, hardware, network, or Codex App automation proof was collected.",
	)
	return finalizeConsultationRequestPack(report), nil
}

func newConsultationRequestPack(repoPath string, ledgerPath string, taskID string) ConsultationRequestPack {
	return ConsultationRequestPack{
		SchemaVersion: 1,
		Command:       "pack consultation",
		GeneratedAt:   nowISO(),
		Status:        "blocked",
		EvidenceLabel: "local/static",
		Boundary:      "This pack is local/static consultation planning evidence only. It reads local ledger/worktree metadata and does not dispatch, merge, push, cleanup, edit ledger, edit git state, call the network, or claim direct runtime/product/device proof.",
		LedgerPath:    ledgerPath,
		RepoPath:      repoPath,
		Task: ConsultationTaskSummary{
			ID: taskID,
		},
		EvidenceLabels: []string{"local/static", "blocked"},
		RequiredHumanInput: []ConsultationHumanInput{{
			Kind:     "decision",
			Request:  "Review the local/static consultation pack and provide the missing decision or human action.",
			Required: true,
		}},
		DecisionOptions: []ConsultationDecisionOption{},
		NextSafeAction:  "Send this consultation request to the user or reviewer; do not dispatch, merge, push, or cleanup until the missing decision is answered.",
		BranchWorktreeDisposition: ConsultationBranchDisposition{
			Recommendation: "keep",
			Reason:         "Default to preserving task state until a human reviews the blocker.",
		},
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Loaded local consultation request pack inputs",
		},
		NextSuggestedAction: "Send this consultation request to the user or reviewer; do not dispatch, merge, push, or cleanup until the missing decision is answered.",
	}
}

func finalizeConsultationRequestPack(report ConsultationRequestPack) ConsultationRequestPack {
	report.AttemptedPaths = uniqueConsultationAttempts(report.AttemptedPaths)
	report.RecordedGates = uniqueSortedStrings(report.RecordedGates)
	report.EvidenceLabels = uniqueSortedStrings(report.EvidenceLabels)
	if len(report.EvidenceLabels) == 0 {
		report.EvidenceLabels = []string{"local/static", "blocked"}
	}
	report.RequiredHumanInput = uniqueConsultationHumanInputs(report.RequiredHumanInput)
	report.DecisionOptions = uniqueConsultationDecisionOptions(report.DecisionOptions)
	report.ResidualRisks = uniqueSortedStrings(report.ResidualRisks)
	report.ActionsTaken = uniqueSortedStrings(report.ActionsTaken)
	report.Evidence = normalizedEvidence(report.Evidence)
	if report.BlockedReason == "" && report.Blocker != "" {
		report.BlockedReason = report.Blocker
	}
	if report.NextSafeAction == "" {
		report.NextSafeAction = "Send this consultation request to the user or reviewer; do not dispatch, merge, push, or cleanup until the missing decision is answered."
	}
	if report.NextSuggestedAction == "" {
		report.NextSuggestedAction = report.NextSafeAction
	}
	report.NeedsHuman = report.NeedsHuman || len(report.RequiredHumanInput) > 0 || report.Status == "blocked"
	report.LiveProofGate = consultationLiveProofGate(report)
	report.AuthorizationMatrix = consultationAuthorizationMatrix(report)
	report.OwnerDecisionBrief = consultationOwnerDecisionBrief(report)
	return report
}

func buildPackageAcceptanceReport(repoPath string, ledgerPath string, packageID string, taskIDs []string) (PackageAcceptanceReport, error) {
	report := PackageAcceptanceReport{
		SchemaVersion: 1,
		Command:       "pack acceptance",
		GeneratedAt:   nowISO(),
		Status:        "passed",
		EvidenceLabel: "local/static",
		Boundary:      "This package acceptance report is local/static orchestration evidence. It aggregates merge-readiness packs and imported external reviewer signals, but it does not merge, push, cleanup, dispatch, deploy, or produce direct runtime/device/provider proof.",
		PackageID:     packageID,
		LedgerPath:    ledgerPath,
		RepoPath:      repoPath,
		Decision:      "review-ready",
		Evidence: normalizedEvidence(map[string][]string{
			"local": {"Package acceptance report reads local ledger and git/worktree state."},
		}),
		ActionsTaken: []string{"Started package-level acceptance report generation"},
		NextAction:   "Have the Codex App orchestrator review this report, rerun appropriate gates, and make a separate merge/reject/block decision.",
	}
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return report, err
	}
	report.RepoPath = firstNonEmpty(ledger.ProjectRoot, repoPath)
	for _, taskID := range uniqueSortedStrings(taskIDs) {
		taskIndex := findTaskIndex(ledger.Tasks, taskID)
		if taskIndex < 0 {
			report.Status = "blocked"
			report.Decision = "blocked"
			report.NeedsHuman = true
			report.BlockedReason = firstNonEmpty(report.BlockedReason, "one or more selected tasks are missing from the ledger")
			report.Why = append(report.Why, "Task "+taskID+" is missing from the ledger.")
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "Task not found in ledger: "+taskID)
			continue
		}
		task := ledger.Tasks[taskIndex]
		var pack MergeReadinessPack
		if packageAcceptanceShouldUsePostCleanupMode(task) {
			pack = buildPostCleanupMergeReadinessPack(report.RepoPath, ledgerPath, task)
		} else {
			var err error
			pack, err = buildMergeReadinessPack(repoPath, ledgerPath, taskID)
			if err != nil {
				return report, err
			}
		}
		report.Tasks = append(report.Tasks, pack.Task)
		report.TaskReports = append(report.TaskReports, pack.AcceptanceReport)
		report.ClaimVerification = mergeClaimVerificationReports(report.ClaimVerification, pack.ClaimVerification)
		report.EvidenceReviewed = append(report.EvidenceReviewed, pack.AcceptanceReport.EvidenceReviewed...)
		report.GatesReviewed = append(report.GatesReviewed, pack.AcceptanceReport.GatesReviewed...)
		report.ResidualRisks = append(report.ResidualRisks, pack.AcceptanceReport.ResidualRisks...)
		report.ActionsTaken = append(report.ActionsTaken, "Generated merge-readiness acceptance input for task "+taskID)
		mergeEvidence(report.Evidence, pack.Evidence)
		if pack.Status == "blocked" || pack.AcceptanceReport.Decision == "blocked" {
			report.Status = "blocked"
			report.Decision = "blocked"
			report.NeedsHuman = true
			report.BlockedReason = firstNonEmpty(report.BlockedReason, "one or more task acceptance inputs are blocked")
			report.Why = append(report.Why, "Task "+taskID+" is blocked: "+firstNonEmpty(pack.BlockedReason, pack.AcceptanceReport.NextAction))
		} else if pack.Status == "failed" || pack.AcceptanceReport.Decision == "reject-for-fixup" {
			if report.Status != "blocked" {
				report.Status = "failed"
				report.Decision = "reject-for-fixup"
			}
			report.NeedsHuman = true
			report.Why = append(report.Why, "Task "+taskID+" failed local/static merge-readiness checks.")
		} else if pack.AcceptanceReport.Decision == "needs-review" && report.Status == "passed" {
			report.Decision = "needs-review"
			report.NeedsHuman = true
			report.Why = append(report.Why, "Task "+taskID+" still needs orchestrator review.")
		}
		if pack.ClaimVerification.Status == "failed" {
			if report.Status != "blocked" {
				report.Status = "failed"
				report.Decision = "reject-for-fixup"
			}
			report.NeedsHuman = true
			report.Why = append(report.Why, "Task "+taskID+" failed claim verification.")
		} else if pack.ClaimVerification.Status == "needs-evidence" && report.Status == "passed" {
			report.Decision = "needs-review"
			report.NeedsHuman = true
			report.Why = append(report.Why, "Task "+taskID+" needs additional claim evidence before package acceptance.")
		}
		report.LiveProofGate = mergeLiveProofGates(report.LiveProofGate, pack.AcceptanceReport.LiveProofGate)
	}
	if len(report.Tasks) == 0 {
		report.Status = "blocked"
		report.Decision = "blocked"
		report.NeedsHuman = true
		report.BlockedReason = "no package tasks were available"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "No task ids were selected for package acceptance.")
	}
	for _, run := range ledger.RoutineRuns {
		if strings.TrimSpace(run.PackageID) != strings.TrimSpace(packageID) || run.RoutineID != "external-reviewer" {
			continue
		}
		report.ExternalReviewRuns = append(report.ExternalReviewRuns, run)
		report.EvidenceReviewed = append(report.EvidenceReviewed, "external reviewer "+firstNonEmpty(run.Reviewer, "unknown")+": "+run.Status)
		if reviewFindingTotal(run.FindingCounts) > 0 {
			report.EvidenceReviewed = append(report.EvidenceReviewed, "external reviewer "+firstNonEmpty(run.Reviewer, "unknown")+" findings: "+reviewFindingSummary(run.FindingCounts))
		}
		if run.Status == "blocked" || run.Status == "failed" {
			report.NeedsHuman = true
			report.ResidualRisks = append(report.ResidualRisks, "External reviewer "+firstNonEmpty(run.Reviewer, "unknown")+" reported "+run.Status+".")
			if report.Status == "passed" {
				report.Decision = "needs-review"
			}
		}
	}
	report.FindingTracker = buildReviewFindingTracker(report.ExternalReviewRuns)
	if reviewFindingsHasBlocking(report.FindingTracker.Counts) {
		report.NeedsHuman = true
		report.ResidualRisks = append(report.ResidualRisks, "Package has open P0/P1 reviewer findings; fix or explicit waiver is required before acceptance.")
		if report.Status == "passed" {
			report.Decision = "needs-review"
		}
	} else if report.FindingTracker.Counts.P2 > 0 {
		report.ResidualRisks = append(report.ResidualRisks, "Package has open P2 reviewer findings; track them and escalate if they survive three package batches.")
	}
	report.IntegrationGate = buildPackageIntegrationGate(report)
	if report.IntegrationGate.Status == "missing" {
		report.ResidualRisks = append(report.ResidualRisks, "Package-level integration/post-merge gate evidence is missing; do not treat task-level gates as full feature-package proof.")
		if report.Status == "passed" {
			report.Decision = "needs-review"
		}
	}
	if len(report.Why) == 0 {
		report.Why = append(report.Why, "All selected task acceptance inputs are locally review-ready.")
	}
	report.EvidenceReviewed = uniqueSortedStrings(report.EvidenceReviewed)
	report.GatesReviewed = uniqueSortedStrings(report.GatesReviewed)
	report.ResidualRisks = uniqueSortedStrings(report.ResidualRisks)
	report.ActionsTaken = uniqueSortedStrings(report.ActionsTaken)
	report.ClaimVerification.MissingEvidence = uniqueSortedStrings(report.ClaimVerification.MissingEvidence)
	report.Evidence = normalizedEvidence(report.Evidence)
	if report.LiveProofGate.Status == "" {
		report.LiveProofGate = LiveProofGate{
			Status:          "not-collected-by-acceptance-report",
			Required:        false,
			MissingEvidence: []string{"Reviewer must still verify whether this package requires direct live/runtime/device/provider proof."},
			Boundary:        "Package acceptance reports aggregate local/static evidence and optional proxy/advisory external review signals. Direct live/runtime/device/provider proof must be collected separately when required.",
		}
	}
	report.AuthorizationMatrix = packageAcceptanceAuthorizationMatrix()
	return report, nil
}

func packageAcceptanceShouldUsePostCleanupMode(task Task) bool {
	if !packageAcceptanceTerminalCleanupStatus(task.Status) {
		return false
	}
	worktree := strings.TrimSpace(task.Worktree)
	if worktree == "" {
		return true
	}
	if _, err := os.Stat(expandPath(worktree)); err != nil {
		return os.IsNotExist(err)
	}
	return false
}

func buildPackageIntegrationGate(report PackageAcceptanceReport) IntegrationGateReport {
	gate := IntegrationGateReport{
		Status:  "not-required",
		Summary: "Single-task package or no package-level integration gate requirement inferred from local/static inputs.",
	}
	allGates := uniqueSortedStrings(append([]string{}, report.GatesReviewed...))
	for _, candidate := range allGates {
		lower := strings.ToLower(candidate)
		if containsAny(lower, []string{"integration", "e2e", "end-to-end", "post-merge", "package", "browser", "smoke", "build", "test"}) {
			gate.DetectedGates = append(gate.DetectedGates, candidate)
		}
	}
	if len(gate.DetectedGates) > 0 {
		gate.Status = "passed"
		gate.Summary = "Local/static acceptance found package-level or integration-like gate evidence; orchestrator must still verify command output before merge."
		return gate
	}
	if len(report.Tasks) > 1 {
		gate.Status = "missing"
		gate.Summary = "Multi-task package has no recorded integration/post-merge gate evidence."
		gate.MissingEvidence = []string{"Record or run a package-level integration, e2e, browser, smoke, build, or equivalent post-merge gate before claiming feature-package closeout."}
	}
	return gate
}

func packageAcceptanceTerminalCleanupStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case "merged", "released", "cleaned":
		return true
	default:
		return false
	}
}

func buildPostCleanupMergeReadinessPack(repoPath string, ledgerPath string, task Task) MergeReadinessPack {
	report := newMergeReadinessPack(repoPath, ledgerPath, task.ID)
	report.Status = "passed"
	report.RepoPath = repoPath
	report.Task = mergeReadinessTaskSummary(task)
	report.ObservedStatus = firstNonEmpty(task.Status, "terminal")
	report.RecordedGates = append([]string(nil), task.Gates...)
	report.PathCheck = MergeReadinessPathCheck{
		Status:  "post-cleanup-skipped",
		Summary: "Skipped committed path inspection because the worker worktree has already been cleaned after a terminal ledger closeout.",
	}
	report.DiffCheck = CommandResult{
		Command: "git diff --check",
		Status:  "post-cleanup-skipped",
		Output:  "Worker worktree is absent after terminal ledger closeout; rerun integration-level gates if fresh proof is required.",
	}
	report.Evidence["local"] = append(report.Evidence["local"],
		"Loaded terminal ledger task record: "+task.ID+" status="+firstNonEmpty(task.Status, "unknown"),
		"Using post-cleanup acceptance mode because the task worktree is already absent or intentionally not recorded after closeout.",
	)
	if len(task.Gates) > 0 {
		report.Evidence["local"] = append(report.Evidence["local"], "Recorded gates before cleanup: "+strings.Join(task.Gates, " | "))
	}
	report.ActionsTaken = append(report.ActionsTaken,
		"Classified terminal ledger task in post-cleanup mode",
		"Did not recreate or inspect the removed worker worktree",
	)
	report.ResidualRisks = append(report.ResidualRisks,
		"Post-cleanup mode cannot rerun worker worktree diff or path checks; rely on prior orchestrator acceptance evidence and rerun integration gates if needed.",
	)
	report.ClaimVerification = postCleanupClaimVerification(task)
	report.LiveProofGate = LiveProofGate{
		Status:          "not-collected-by-post-cleanup-report",
		Required:        false,
		MissingEvidence: []string{"Post-cleanup reports do not provide fresh direct runtime/device/provider proof."},
		Boundary:        "This report is local/static ledger evidence after cleanup. It does not reconstruct removed worker worktrees or authorize direct proof claims.",
	}
	report.AuthorizationMatrix = packageAcceptanceAuthorizationMatrix()
	report.AcceptanceReport = postCleanupAcceptanceReport(report)
	report.RecordedGates = uniqueSortedStrings(report.RecordedGates)
	report.ResidualRisks = uniqueSortedStrings(report.ResidualRisks)
	report.ActionsTaken = uniqueSortedStrings(report.ActionsTaken)
	report.Evidence = normalizedEvidence(report.Evidence)
	return report
}

func postCleanupAcceptanceReport(report MergeReadinessPack) AcceptanceReport {
	decision := "review-ready"
	next := "Use this post-cleanup ledger report for package closeout; rerun integration gates if fresh diff proof is required."
	if report.ClaimVerification.Status == "needs-evidence" {
		decision = "needs-review"
		next = "Review prior closeout evidence or rerun integration gates because recorded task gates are missing."
	}
	return AcceptanceReport{
		Decision: decision,
		Why: uniqueSortedStrings([]string{
			"Task is in a terminal ledger state and its worktree may have been removed as part of accepted cleanup.",
			"Post-cleanup package acceptance treats missing worker worktree as expected cleanup state, not a failure.",
		}),
		EvidenceReviewed: uniqueSortedStrings([]string{
			"ledger task metadata",
			"terminal task status",
			"recorded gates before cleanup",
			"post-cleanup boundary",
		}),
		GatesReviewed:       append([]string(nil), report.RecordedGates...),
		AuthorizationMatrix: append([]AuthorizationCheck(nil), report.AuthorizationMatrix...),
		LiveProofGate:       report.LiveProofGate,
		ClaimVerification:   report.ClaimVerification,
		ResidualRisks:       append([]string(nil), report.ResidualRisks...),
		NextAction:          next,
	}
}

func buildPackageCloseoutReport(repoPath string, ledgerPath string, packageID string, taskIDs []string) (PackageCloseoutReport, error) {
	report := PackageCloseoutReport{
		SchemaVersion:    1,
		Command:          "pack status",
		GeneratedAt:      nowISO(),
		Status:           "blocked",
		EvidenceLabel:    "local/static",
		Boundary:         "Package status is local/static closeout guidance only. It does not merge, push, cleanup, dispatch, deploy, or prove direct runtime/device/provider behavior.",
		PackageID:        packageID,
		LedgerPath:       ledgerPath,
		RepoPath:         repoPath,
		Evidence:         normalizedEvidence(map[string][]string{"local": {"Read local ledger, package summary, and package acceptance inputs."}}),
		ActionsTaken:     []string{"Started package closeout status report generation"},
		NeedsHuman:       true,
		BlockedReason:    "package status could not be determined",
		CloseoutDecision: "blocked",
	}
	acceptance, err := buildPackageAcceptanceReport(repoPath, ledgerPath, packageID, taskIDs)
	if err != nil {
		return report, err
	}
	report.Acceptance = acceptance
	report.RepoPath = acceptance.RepoPath
	mergeEvidence(report.Evidence, acceptance.Evidence)
	report.Evidence = normalizedEvidence(report.Evidence)
	report.ActionsTaken = append(report.ActionsTaken, acceptance.ActionsTaken...)

	summary, err := observe(ledgerPath)
	if err != nil {
		return report, err
	}
	for _, row := range summary.PackageSummary.Rows {
		if row.ID == packageID {
			rowCopy := row
			report.Package = &rowCopy
			report.ReviewStatus = row.ReviewStatus
			break
		}
	}
	if report.Package == nil {
		report.Status = "blocked"
		report.CloseoutDecision = "blocked"
		report.NeedsHuman = true
		report.BlockedReason = "package was not found in ledger package summary"
		report.NextSuggestedAction = "Record worker tasks with --package-id " + packageID + " or pass explicit --task-id values that belong to this package."
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "No package summary row exists for "+packageID+".")
		return report, nil
	}

	report.BlockedReason = ""
	report.Status = "passed"
	report.CloseoutDecision = "ready-for-orchestrator-acceptance"
	report.NeedsHuman = acceptance.NeedsHuman
	report.NextSuggestedAction = "Codex App orchestrator should make the final accept/reject/block decision, then merge/push/cleanup only if accepted."
	if acceptance.Status == "blocked" || acceptance.Decision == "blocked" {
		report.Status = "blocked"
		report.CloseoutDecision = "blocked"
		report.NeedsHuman = true
		report.BlockedReason = firstNonEmpty(acceptance.BlockedReason, "package acceptance report is blocked")
		report.NextSuggestedAction = firstNonEmpty(acceptance.NextAction, "Resolve package acceptance blockers before closeout.")
		return report, nil
	}
	if acceptance.Status == "failed" || acceptance.Decision == "reject-for-fixup" {
		report.Status = "failed"
		report.CloseoutDecision = "reject-for-fixup"
		report.NeedsHuman = true
		report.BlockedReason = "package has failed local/static acceptance checks"
		report.NextSuggestedAction = firstNonEmpty(acceptance.NextAction, "Fix the failing worker(s), then rerun pack status.")
		return report, nil
	}
	if report.Package.ReviewRequired && packageExternalReviewMissing(report.Package.ReviewStatus) {
		report.Status = "warning"
		report.CloseoutDecision = "external-review-needed"
		report.NeedsHuman = true
		report.NextSuggestedAction = firstNonEmpty(report.Package.ReviewNextAction, "Generate a package review pack and import external reviewer output before closeout.")
		return report, nil
	}
	if report.Package.Status == "active" || report.Package.Status == "cleanup-needed" || report.Package.Status == "blocked" || report.Package.Status == "attention-needed" {
		report.Status = "warning"
		report.CloseoutDecision = "not-ready"
		report.NeedsHuman = true
		report.NextSuggestedAction = firstNonEmpty(report.Package.NextSuggestedAction, "Finish, block, or cleanup remaining package tasks before closeout.")
		return report, nil
	}
	report.NextSuggestedAction = "Package is locally/static review-ready; orchestrator should rerun gates and record its own acceptance decision before merge/push/cleanup."
	return report, nil
}

func buildPackageSpecReport(repoPath string, ledgerPath string, packageID string, specPath string) (PackageSpecReport, error) {
	required := packageSpecRequiredSections()
	report := PackageSpecReport{
		SchemaVersion:       1,
		Command:             "pack spec",
		GeneratedAt:         nowISO(),
		Status:              "passed",
		EvidenceLabel:       "local/static",
		Boundary:            "Package spec reports are local/static planning evidence only. They do not dispatch, merge, push, cleanup, deploy, or prove direct runtime behavior.",
		PackageID:           packageID,
		LedgerPath:          ledgerPath,
		RepoPath:            repoPath,
		SpecPath:            specPath,
		Template:            packageSpecTemplate(packageID),
		RequiredSections:    required,
		NextSuggestedAction: "Use this package spec as the desired state before dispatching bounded worker tasks.",
		Evidence: normalizedEvidence(map[string][]string{
			"local": {"Read local package spec path and required section list."},
		}),
		ActionsTaken: []string{"Started package spec report generation"},
	}
	data, err := os.ReadFile(expandPath(specPath))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			report.Status = "warning"
			report.NeedsHuman = true
			report.MissingSections = append([]string(nil), required...)
			report.NextSuggestedAction = "Write a package spec template, fill the missing sections, then rerun pack spec."
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "Package spec file does not exist: "+specPath)
			return report, nil
		}
		return report, err
	}
	report.ActionsTaken = append(report.ActionsTaken, "Read package spec file "+specPath)
	report.MissingSections = missingPackageSpecSections(string(data), required)
	if len(report.MissingSections) > 0 {
		report.Status = "warning"
		report.NeedsHuman = true
		report.NextSuggestedAction = "Fill missing package spec sections: " + strings.Join(report.MissingSections, ", ")
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Package spec is missing %d required section(s).", len(report.MissingSections)))
	}
	report.Evidence = normalizedEvidence(report.Evidence)
	return report, nil
}

func buildPackageEvaluationReport(repoPath string, ledgerPath string, packageID string, taskIDs []string) (PackageEvaluationReport, error) {
	report := PackageEvaluationReport{
		SchemaVersion:       1,
		Command:             "pack eval",
		GeneratedAt:         nowISO(),
		Status:              "passed",
		EvidenceLabel:       "local/static",
		Boundary:            "Package evaluation matrices are local/static ledger summaries only. They do not replace fresh gates, external review, direct runtime proof, or orchestrator acceptance.",
		PackageID:           packageID,
		LedgerPath:          ledgerPath,
		RepoPath:            repoPath,
		NextSuggestedAction: "Use this matrix to decide which package layer still needs proof before package closeout.",
		Evidence: normalizedEvidence(map[string][]string{
			"local": {"Read local ledger task metadata, gates, statuses, and evidence boundaries."},
		}),
		ActionsTaken: []string{"Started package evaluation matrix generation"},
	}
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return report, err
	}
	report.RepoPath = firstNonEmpty(ledger.ProjectRoot, repoPath)
	tasks := []Task{}
	for _, taskID := range uniqueSortedStrings(taskIDs) {
		taskIndex := findTaskIndex(ledger.Tasks, taskID)
		if taskIndex < 0 {
			report.Matrix = append(report.Matrix, EvaluationMatrixItem{
				Layer:         "ledger-task:" + taskID,
				Status:        "blocked",
				EvidenceLabel: "blocked",
				Required:      true,
				Source:        "ledger",
				Details:       "Task id was selected but is missing from the ledger.",
				NextAction:    "Record the task in the ledger or remove it from the package evaluation input.",
			})
			continue
		}
		tasks = append(tasks, ledger.Tasks[taskIndex])
	}
	report.Matrix = append(report.Matrix, buildEvaluationMatrixItems(tasks)...)
	report.MissingRequired = missingRequiredEvaluationLayers(report.Matrix)
	report.LoopControl = buildLoopControlReport(tasks, report.Matrix, report.MissingRequired)
	if len(tasks) == 0 {
		report.Status = "blocked"
		report.NeedsHuman = true
		report.NextSuggestedAction = "Record at least one task for package " + packageID + " before evaluating package readiness."
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "No package tasks were available for evaluation.")
	} else if len(report.MissingRequired) > 0 {
		report.Status = "warning"
		report.NeedsHuman = true
		report.NextSuggestedAction = "Close missing required evaluation layers before package closeout: " + strings.Join(report.MissingRequired, ", ")
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Package evaluation has %d missing required layer(s).", len(report.MissingRequired)))
	}
	report.Evidence = normalizedEvidence(report.Evidence)
	return report, nil
}

func buildLoopControlReport(tasks []Task, items []EvaluationMatrixItem, missing []string) LoopControlReport {
	report := LoopControlReport{
		EvidenceLabel: "local/static",
		Decision:      "blocked",
		NextAction:    "Record package tasks before deciding whether this loop should continue or stop.",
		StopConditions: []string{
			"accepted: required evaluation layers pass and orchestrator accepts package closeout",
			"reject-for-fixup: review/eval finds a concrete issue for the same worker or same package",
			"restart: worker branch/worktree is noisy, repeatedly fails the same verifier, or drifts from the contract",
			"blocked: missing owner/runtime/provider/device/pre/prod input prevents defensible progress",
			"drained: local/proxy scope is complete and no same-package safe next worker remains",
		},
	}
	if len(tasks) == 0 {
		report.Rationale = append(report.Rationale, "No package tasks are recorded in the ledger.")
		return report
	}
	report.Rationale = append(report.Rationale, fmt.Sprintf("%d package task(s) selected from ledger.", len(tasks)))
	for _, item := range items {
		if item.Required {
			report.Rationale = append(report.Rationale, fmt.Sprintf("%s=%s", item.Layer, item.Status))
		}
	}
	if len(missing) > 0 {
		report.Decision = "continue-same-package"
		report.ContinueRecommended = true
		report.Rationale = append(report.Rationale, "Missing required layer(s): "+strings.Join(missing, ", "))
		report.NextAction = "Continue inside the same package lane to close missing verifier/evidence layers; do not switch lanes or dispatch filler work."
		return report
	}
	report.Decision = "stop-for-acceptance"
	report.ContinueRecommended = false
	report.Rationale = append(report.Rationale, "All required local/static evaluation layers passed.")
	report.NextAction = "Stop the implementation loop and run package acceptance/review closeout before dispatching more work."
	return report
}

func buildPackageReconcileReport(repoPath string, ledgerPath string, packageID string, taskIDs []string, specPath string) (PackageReconcileReport, error) {
	spec, err := buildPackageSpecReport(repoPath, ledgerPath, packageID, specPath)
	if err != nil {
		return PackageReconcileReport{}, err
	}
	evaluation, err := buildPackageEvaluationReport(repoPath, ledgerPath, packageID, taskIDs)
	if err != nil {
		return PackageReconcileReport{}, err
	}
	closeout, err := buildPackageCloseoutReport(repoPath, ledgerPath, packageID, taskIDs)
	if err != nil {
		return PackageReconcileReport{}, err
	}
	report := PackageReconcileReport{
		SchemaVersion: 1,
		Command:       "pack reconcile",
		GeneratedAt:   nowISO(),
		Status:        "passed",
		EvidenceLabel: "local/static",
		Boundary:      "Package reconcile compares desired package spec, local/static evaluation matrix, and closeout status. It does not dispatch, merge, push, cleanup, deploy, or produce direct proof.",
		PackageID:     packageID,
		LedgerPath:    ledgerPath,
		RepoPath:      repoPath,
		DesiredState: map[string]string{
			"spec":       spec.Status,
			"evaluation": "all required layers passed",
			"closeout":   "ready-for-orchestrator-acceptance",
		},
		ObservedState: map[string]string{
			"spec":       spec.Status,
			"evaluation": evaluation.Status,
			"closeout":   closeout.CloseoutDecision,
		},
		Spec:       spec,
		Evaluation: evaluation,
		Closeout:   closeout,
		NeedsHuman: false,
		Evidence:   normalizedEvidence(map[string][]string{"local": {"Compared local package spec, evaluation matrix, and closeout report."}}),
		ActionsTaken: []string{
			"Generated package spec report",
			"Generated package evaluation matrix",
			"Generated package closeout status",
		},
	}
	if spec.Status != "passed" {
		report.Diff = append(report.Diff, "desired package spec is incomplete or missing")
	}
	if evaluation.Status != "passed" {
		report.Diff = append(report.Diff, "package evaluation has missing required layers")
	}
	if closeout.CloseoutDecision != "ready-for-orchestrator-acceptance" {
		report.Diff = append(report.Diff, "package closeout is not ready for orchestrator acceptance: "+closeout.CloseoutDecision)
	}
	mergeEvidence(report.Evidence, spec.Evidence)
	mergeEvidence(report.Evidence, evaluation.Evidence)
	mergeEvidence(report.Evidence, closeout.Evidence)
	report.Evidence = normalizedEvidence(report.Evidence)
	if len(report.Diff) > 0 {
		report.Status = "warning"
		report.NeedsHuman = true
		report.DispatchAllowed = false
		report.DispatchReason = "Do not dispatch more package work until desired-vs-observed drift is resolved."
		report.NextSuggestedAction = "Fix package spec/evaluation/closeout drift, or record an explicit blocked/waiver decision."
		return report, nil
	}
	report.DispatchAllowed = true
	report.DispatchReason = "Spec, evaluation matrix, and closeout are locally aligned; orchestrator may choose the next bounded package task if roadmap policy allows it."
	report.NextSuggestedAction = "Make a separate orchestrator decision: accept package closeout, request external review, or dispatch the next bounded same-package task."
	return report, nil
}

func resolvePackageSpecPath(repoPath string, packageID string, specPath string) string {
	if strings.TrimSpace(specPath) != "" {
		return expandPath(specPath)
	}
	return filepath.Join(expandPath(repoPath), defaultStateDir, "packages", safePackageFileName(packageID), "spec.md")
}

func safePackageFileName(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		keep := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if keep {
			b.WriteRune(r)
			lastDash = r == '-'
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	result := strings.Trim(b.String(), "-")
	if result == "" {
		return "package"
	}
	return result
}

func packageSpecRequiredSections() []string {
	return []string{
		"Outcome",
		"Scope",
		"Non-goals",
		"Allowed paths",
		"Forbidden paths",
		"Gates",
		"Evidence boundaries",
		"Evaluation matrix",
		"Contract checklist",
		"Decision trace",
		"SOP feedback",
		"Restart policy",
		"Subjective rubric",
		"Exit condition",
		"Blocked condition",
		"Waivers",
	}
}

func missingPackageSpecSections(text string, required []string) []string {
	lower := strings.ToLower(text)
	missing := []string{}
	for _, section := range required {
		needle := strings.ToLower(section)
		if !strings.Contains(lower, "## "+needle) && !strings.Contains(lower, "### "+needle) {
			missing = append(missing, section)
		}
	}
	return missing
}

func packageSpecTemplate(packageID string) string {
	return fmt.Sprintf(`# Package Spec: %s

Evidence label: local/static until direct runtime proof is explicitly attached.

## Outcome

- User-visible or operator-visible capability:
- Package success statement:

## Scope

- In scope:
- Worker boundaries:

## Non-goals

- Out of scope:
- Deferred direct/live proof:

## Allowed paths

- TBD

## Forbidden paths

- production secrets / credentials
- direct device/provider/payment/pre/prod actions unless explicitly authorized

## Gates

| Gate | Required | Evidence label | Notes |
|---|---|---|---|
| TBD | yes | local/static | Fill before dispatch. |

## Evidence boundaries

- local/static:
- proxy:
- direct:
- blocked:

## Evaluation matrix

| Layer | Required | Current status | Evidence | Next action |
|---|---|---|---|---|
| task-commit-state | yes | TBD | local/static | Ensure every worker has a reviewable terminal state. |
| recorded-gates | yes | TBD | local/static | Record focused gates before closeout. |
| package-integration | yes | TBD | local/static/proxy/direct | Prove the package as a coherent feature, not just isolated slices. |

## Contract checklist

- [ ] The worker can explain the exact definition of done before editing.
- [ ] The evaluator can reject the work with objective evidence.
- [ ] The package has at least one verifier or an explicit blocked condition.

## Decision trace

- Why the package continues, stops, switches lane, or blocks:
- Latest verifier result and acceptance decision:

## SOP feedback

- Rule, checklist, eval fixture, or project doc to update after closeout:
- Repeated failure pattern to preserve:

## Restart policy

- Restart the worker from a clean branch/worktree when:
  - the same verifier fails repeatedly without a simpler path;
  - the diff becomes noisy archaeology instead of a small contract change;
  - the worker drifts from allowed paths, evidence boundaries, or the package outcome.
- Do not restart when the contract itself is wrong; revise the contract first.

## Subjective rubric

Use this only when taste, UI, workflow quality, or legacy parity matters.

| Axis | Weight | Score | Evidence |
|---|---:|---:|---|
| Functionality | 25 | TBD | Does the user/operator job complete? |
| Legacy/parity | 20 | TBD | Does it preserve the reference behavior that still matters? |
| Clarity | 20 | TBD | Are labels, states, and errors understandable? |
| Craft | 20 | TBD | Does it feel coherent and non-janky? |
| Evidence | 15 | TBD | Is the score backed by browser/device/runtime proof or clearly labeled proxy/local? |

## Exit condition

- Package is done when:

## Blocked condition

- Stop and record blocked when:

## Waivers

- Waiver owner:
- Waiver reason:
`, packageID)
}

func packageEvaluationMatrixTemplate(packageID string) string {
	return fmt.Sprintf(`# Evaluation Matrix: %s

Evidence label: local/static until direct proof is explicitly attached.

| Layer | Required | Status | Evidence label | Source | Next action |
|---|---|---|---|---|---|
| task-commit-state | yes | TBD | local/static | ledger | Confirm all package workers reached a reviewable terminal state. |
| recorded-gates | yes | TBD | local/static | ledger | Confirm focused gates were recorded and rerun by the orchestrator. |
| package-integration | yes | TBD | local/static/proxy/direct | gates/reviews | Confirm the feature package works as a coherent product/module lane. |
| external-review | optional | TBD | proxy | reviewer import | Import Pi/other review when package risk justifies it. |
`, packageID)
}

func buildEvaluationMatrixItems(tasks []Task) []EvaluationMatrixItem {
	items := []EvaluationMatrixItem{}
	if len(tasks) == 0 {
		return []EvaluationMatrixItem{{
			Layer:         "package-task-set",
			Status:        "blocked",
			EvidenceLabel: "blocked",
			Required:      true,
			Source:        "ledger",
			Details:       "No ledger tasks were selected for this package.",
			NextAction:    "Record package tasks before evaluating package readiness.",
		}}
	}
	if packageTasksTerminal(tasks) {
		items = append(items, EvaluationMatrixItem{
			Layer:         "task-commit-state",
			Status:        "passed",
			EvidenceLabel: "local/static",
			Required:      true,
			Source:        "ledger",
			Details:       fmt.Sprintf("%d selected task(s) are in a reviewable or terminal ledger state.", len(tasks)),
		})
	} else {
		items = append(items, EvaluationMatrixItem{
			Layer:         "task-commit-state",
			Status:        "warning",
			EvidenceLabel: "local/static",
			Required:      true,
			Source:        "ledger",
			Details:       "One or more selected tasks are still active, pending, blocked, or cleanup-needed.",
			NextAction:    "Finish, block, or cleanup package workers before package closeout.",
		})
	}
	gates := tasksRecordedGates(tasks)
	if len(gates) > 0 {
		items = append(items, EvaluationMatrixItem{
			Layer:         "recorded-gates",
			Status:        "passed",
			EvidenceLabel: "local/static",
			Required:      true,
			Source:        "ledger",
			Details:       strings.Join(gates, "; "),
		})
	} else {
		items = append(items, EvaluationMatrixItem{
			Layer:         "recorded-gates",
			Status:        "warning",
			EvidenceLabel: "local/static",
			Required:      true,
			Source:        "ledger",
			Details:       "No focused gates are recorded on selected package tasks.",
			NextAction:    "Record and rerun focused gates before package closeout.",
		})
	}
	if tasksHaveEvidenceBoundary(tasks) {
		items = append(items, EvaluationMatrixItem{
			Layer:         "evidence-boundary",
			Status:        "passed",
			EvidenceLabel: "local/static",
			Required:      true,
			Source:        "ledger",
			Details:       strings.Join(taskEvidenceBoundaries(tasks), "; "),
		})
	} else {
		items = append(items, EvaluationMatrixItem{
			Layer:         "evidence-boundary",
			Status:        "warning",
			EvidenceLabel: "local/static",
			Required:      true,
			Source:        "ledger",
			Details:       "No explicit evidence boundary was recorded for selected package tasks.",
			NextAction:    "Record local/proxy/direct/blocked boundaries before package closeout.",
		})
	}
	integrationRequired := len(tasks) > 1
	if tasksHaveIntegrationGate(tasks) {
		items = append(items, EvaluationMatrixItem{
			Layer:         "package-integration",
			Status:        "passed",
			EvidenceLabel: "local/static",
			Required:      integrationRequired,
			Source:        "ledger gates",
			Details:       "At least one recorded gate looks package/integration oriented.",
		})
	} else {
		status := "warning"
		if !integrationRequired {
			status = "not-recorded"
		}
		items = append(items, EvaluationMatrixItem{
			Layer:         "package-integration",
			Status:        status,
			EvidenceLabel: "local/static",
			Required:      integrationRequired,
			Source:        "ledger gates",
			Details:       "No package-level integration/browser/e2e/smoke/build gate was detected.",
			NextAction:    "Add a package-level proof gate when this package spans multiple workers or modules.",
		})
	}
	items = append(items, EvaluationMatrixItem{
		Layer:         "external-review",
		Status:        "not-recorded",
		EvidenceLabel: "proxy",
		Required:      false,
		Source:        "review imports",
		Details:       "External review is optional unless the package risk policy requires it.",
		NextAction:    "Use pack review / review run / review import when the package deserves another model or human reviewer.",
	})
	return items
}

func missingRequiredEvaluationLayers(items []EvaluationMatrixItem) []string {
	missing := []string{}
	for _, item := range items {
		if !item.Required {
			continue
		}
		switch item.Status {
		case "passed", "waived":
			continue
		default:
			missing = append(missing, item.Layer)
		}
	}
	return uniqueSortedStrings(missing)
}

func packageTasksTerminal(tasks []Task) bool {
	for _, task := range tasks {
		if !taskTerminalForEvaluation(task) {
			return false
		}
	}
	return true
}

func taskTerminalForEvaluation(task Task) bool {
	switch strings.TrimSpace(task.Status) {
	case "completed-unreviewed", "merged", "released", "cleaned":
		return true
	default:
		observation := inspectTask(task, 0)
		return observation.Status == "completed-unreviewed" || isTerminalStatus(observation.Status)
	}
}

func tasksRecordedGates(tasks []Task) []string {
	gates := []string{}
	for _, task := range tasks {
		gates = append(gates, task.Gates...)
		if task.ConstraintStack != nil {
			gates = append(gates, task.ConstraintStack.RequiredGates...)
		}
	}
	return uniqueSortedStrings(gates)
}

func taskEvidenceBoundaries(tasks []Task) []string {
	boundaries := []string{}
	for _, task := range tasks {
		if task.ConstraintStack != nil && strings.TrimSpace(task.ConstraintStack.EvidenceBoundary) != "" {
			boundaries = append(boundaries, task.ID+": "+strings.TrimSpace(task.ConstraintStack.EvidenceBoundary))
		}
		if task.Evidence != nil {
			if expected, ok := task.Evidence["expected"].(string); ok && strings.TrimSpace(expected) != "" {
				boundaries = append(boundaries, task.ID+": expected="+strings.TrimSpace(expected))
			}
		}
	}
	return uniqueSortedStrings(boundaries)
}

func tasksHaveEvidenceBoundary(tasks []Task) bool {
	return len(taskEvidenceBoundaries(tasks)) > 0
}

func tasksHaveIntegrationGate(tasks []Task) bool {
	for _, gate := range tasksRecordedGates(tasks) {
		normalized := strings.ToLower(gate)
		if containsAny(normalized, []string{"integration", "browser", "e2e", "smoke", "build", "test", "soak", "proof"}) {
			return true
		}
	}
	return false
}
