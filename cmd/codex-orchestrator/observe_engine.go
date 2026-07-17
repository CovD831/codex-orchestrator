package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func observe(ledgerPath string) (ObserveSummary, error) {
	return observeWithOptions(ledgerPath, 15*time.Minute)
}

func observeWithOptions(ledgerPath string, staleAfter time.Duration) (ObserveSummary, error) {
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return ObserveSummary{}, err
	}
	observedAt := time.Now()
	observations := make([]Observation, 0, len(ledger.Tasks))
	worktrees, _ := gitWorktreeEntries(ledger.ProjectRoot)
	for _, task := range ledger.Tasks {
		observations = append(observations, inspectTaskWithGitWorktrees(task, staleAfter, worktrees))
	}
	integration := inspectIntegration(ledger.ProjectRoot)
	counts := countObservationStatuses(observations)
	pressure := calculateReviewPressure(counts, ledger.MaxConcurrency)
	budget := summarizeTaskBudgets(ledger.Tasks)
	addRoutineBudgetSummary(&budget, filepath.Join(expandPath(ledger.ProjectRoot), "routines"))
	budgetPressure := calculateBudgetPressure(ledger.Tasks, observations, observedAt, budget.RoutineSpecsMissingBudget)
	runtimeStatus := buildRuntimeStatusReport(ledger.Tasks, observations, pressure, observedAt)
	jobSummary := buildJobSummary(ledger.Tasks, observations, counts)
	packageSummary := buildPackageSummary(ledger.Tasks, observations, ledger.RoutineRuns)
	laneGuard := buildPackageLaneGuard(packageSummary, jobSummary, pressure, normalizedDispatchMode(ledger.DispatchMode))
	dispatchRecommendation := buildDispatchRecommendation(normalizedDispatchMode(ledger.DispatchMode), integration, pressure, packageSummary, laneGuard, ledger.Campaign)
	campaignPause := campaignPauseDecision(ledger.Campaign)
	projectMap := inspectProjectMap(ledger.ProjectRoot)
	timeline := buildTimeline(ledger.Tasks, observations, ledger.RoutineRuns, 12)
	heartbeatStatus := loadRepoHeartbeatStatus(ledger.ProjectRoot)
	trustRisk := buildTrustRiskReport(ledger, observations, heartbeatStatus)
	threadMap := inspectThreadMap(ledger.ProjectRoot)
	concepts := inspectConcepts(ledger.ProjectRoot)
	inbox := inspectInbox(ledger.ProjectRoot)
	overall, actions := summarizeObservations(ledger, integration, counts, pressure, packageSummary)
	summary := ObserveSummary{
		Ledger:                 ledgerPath,
		Version:                ledger.Version,
		ProjectRoot:            ledger.ProjectRoot,
		DefaultBranch:          ledger.DefaultBranch,
		DispatchMode:           normalizedDispatchMode(ledger.DispatchMode),
		DispatchNote:           ledger.DispatchNote,
		Campaign:               ledger.Campaign,
		CampaignPause:          campaignPause,
		ObservedAt:             observedAt.Format(time.RFC3339),
		OverallStatus:          overall,
		RecommendedActions:     actions,
		Counts:                 counts,
		ReviewPressure:         pressure,
		BudgetSummary:          budget,
		BudgetPressure:         budgetPressure,
		Integration:            integration,
		RuntimeStatus:          runtimeStatus,
		TrustRisk:              trustRisk,
		JobSummary:             jobSummary,
		PackageSummary:         packageSummary,
		PackageLaneGuard:       laneGuard,
		DispatchRecommendation: dispatchRecommendation,
		ProjectMap:             projectMap,
		ThreadMap:              threadMap,
		Concepts:               concepts,
		Inbox:                  inbox,
		Timeline:               timeline,
		Observations:           observations,
		RecentRoutineRuns:      recentRoutineRuns(ledger.RoutineRuns, 5),
	}
	if heartbeatStatus != nil {
		summary.HeartbeatStatus = heartbeatStatus
	}
	return summary, nil
}

func buildPreflightReportFromSummary(ledgerPath string, eventsPath string, ledger Ledger, summary ObserveSummary, interval time.Duration, missedAfter time.Duration) *PreflightReport {
	report := &PreflightReport{
		SchemaVersion: 1,
		Command:       "preflight",
		GeneratedAt:   nowISO(),
		Status:        "ready",
		EvidenceLabel: "local/static",
		Boundary:      "Preflight is local/static readiness evidence only. It does not prove Codex App heartbeat delivery, OS wake behavior, remote CI, production, device, payment, or provider state.",
		RepoPath:      ledger.ProjectRoot,
		LedgerPath:    ledgerPath,
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		NextSuggestedAction: "If ready, leave the continuous Codex App heartbeat in place; if warning, fix or consciously accept the local/static risk before going hands-off.",
	}
	addPreflightCheck(report, preflightRepoCheck(summary))
	addPreflightCheck(report, preflightLedgerCheck(ledger))
	addPreflightCheck(report, preflightDispatchModeCheck(summary))
	addPreflightCheck(report, preflightCampaignContinuityCheck(summary))
	addPreflightCheck(report, preflightHeartbeatCheck(eventsPath, interval, missedAfter, summary.ObservedAt))
	addPreflightCheck(report, preflightWatchdogCheck(ledger.ProjectRoot))
	addPreflightCheck(report, preflightProjectMapCheck(summary.ProjectMap))
	addPreflightCheck(report, preflightThreadMapCheck(summary.ThreadMap))
	addPreflightCheck(report, preflightConceptsCheck(summary.Concepts))
	addPreflightCheck(report, preflightInboxCheck(summary.Inbox))
	addPreflightCheck(report, preflightPackageLaneCheck(summary.PackageLaneGuard))
	addPreflightCheck(report, preflightReviewPolicyCheck(summary.PackageSummary))
	report.Summary = preflightSummary(report)
	return report
}

func addPreflightCheck(report *PreflightReport, check PreflightCheck) {
	report.Checks = append(report.Checks, check)
	target := "local"
	if check.Status == "blocked" {
		target = "blocked"
		report.Status = "blocked"
		report.NeedsHuman = true
	} else if check.Status == "warning" && report.Status != "blocked" {
		report.Status = "warning"
	}
	if check.Action != "" {
		report.RecommendedActions = append(report.RecommendedActions, check.Action)
	}
	report.Evidence[target] = append(report.Evidence[target], fmt.Sprintf("%s: %s", check.Name, check.Detail))
}

func preflightRepoCheck(summary ObserveSummary) PreflightCheck {
	check := PreflightCheck{Name: "repo-git", Status: "passed", EvidenceLabel: "local/static", Detail: "git integration area is clean enough for local orchestration."}
	if summary.Integration.Error != "" {
		check.Status = "blocked"
		check.Detail = "git status could not be inspected: " + summary.Integration.Error
		check.Action = "Fix local git status inspection before dispatching or accepting workers."
		return check
	}
	if summary.Integration.Dirty {
		check.Status = "warning"
		check.Detail = "integration checkout has uncommitted changes."
		check.Action = "Classify dirty files before leaving the orchestrator unattended."
		return check
	}
	if summary.Integration.StateDirOnly {
		check.Detail = defaultStateDir + "/ has local orchestration state changes, but business files are clean."
	}
	return check
}

func preflightLedgerCheck(ledger Ledger) PreflightCheck {
	check := PreflightCheck{Name: "ledger", Status: "passed", EvidenceLabel: "local/static", Detail: fmt.Sprintf("ledger version=%d tasks=%d.", ledger.Version, len(ledger.Tasks))}
	if ledger.Version == 0 {
		check.Status = "blocked"
		check.Detail = "ledger is missing or has schemaVersion/version 0."
		check.Action = "Run codex-orchestrator init or repair the ledger before dispatching workers."
		return check
	}
	if len(ledger.Tasks) == 0 {
		check.Status = "warning"
		check.Detail = "ledger has no tasks yet; first dispatch must record package/task metadata immediately."
		check.Action = "Record package lane and dispatch metadata before relying on heartbeat recovery."
	}
	return check
}

func preflightDispatchModeCheck(summary ObserveSummary) PreflightCheck {
	mode := normalizedDispatchMode(summary.DispatchMode)
	check := PreflightCheck{Name: "dispatch-mode", Status: "passed", EvidenceLabel: "local/static", Detail: "dispatch mode is active."}
	switch mode {
	case "drain", "paused":
		check.Status = "warning"
		check.Detail = "dispatch mode is " + mode + "; the orchestrator should not start new workers."
		check.Action = "Switch run-mode to active only when you want unattended dispatch to continue."
	default:
		check.Detail = "dispatch mode is " + mode + "."
	}
	return check
}

func preflightCampaignContinuityCheck(summary ObserveSummary) PreflightCheck {
	check := PreflightCheck{
		Name:          "campaign-continuity",
		Status:        "passed",
		EvidenceLabel: "local/static",
		Detail:        "no multi-package campaign is recorded; package-level closeout rules apply.",
	}
	if summary.Campaign == nil {
		return check
	}
	if err := validateCampaignState(summary.Campaign); err != nil {
		check.Status = "blocked"
		check.Detail = "campaign contract is inconsistent: " + err.Error()
		check.Action = "Repair the durable campaign contract before dispatching, pausing, or changing run-mode."
		return check
	}
	check.Detail = fmt.Sprintf("campaign=%s status=%s remainingPackages=%d.", summary.Campaign.ID, summary.Campaign.Status, len(summary.Campaign.RemainingPackages))
	if summary.Campaign.Status == "active" && normalizedDispatchMode(summary.DispatchMode) == "paused" {
		check.Status = "blocked"
		check.Detail = fmt.Sprintf("campaign=%s is active while dispatch mode is paused; package completion did not satisfy the campaign exit.", summary.Campaign.ID)
		check.Action = "Restore campaign control or record an exact completed, blocked, or user-paused campaign decision before pausing the heartbeat."
		return check
	}
	if summary.Campaign.Status == "active" && summary.ReviewPressure.Active == 0 && summary.ReviewPressure.PendingSetup == 0 && summary.ReviewPressure.ReviewNeeded == 0 && summary.ReviewPressure.CleanupNeeded == 0 {
		if row, ok := currentPackageLane(summary.PackageSummary); ok && row.Status == "cleaned" {
			check.Status = "warning"
			check.Detail = fmt.Sprintf("package=%s is cleaned but campaign=%s remains active.", row.ID, summary.Campaign.ID)
			check.Action = "Select the next campaign package or record a campaign-level blocker; do not pause from package completion alone."
		}
	}
	return check
}

func preflightHeartbeatCheck(eventsPath string, interval time.Duration, missedAfter time.Duration, observedAt string) PreflightCheck {
	status := inspectHeartbeatGap(eventsPath, interval, missedAfter, observedAt)
	check := PreflightCheck{Name: "heartbeat-gap", Status: "passed", EvidenceLabel: "local/static", Detail: "recent heartbeat events are within the configured missed threshold."}
	if status.Status == "unknown" {
		check.Status = "warning"
		check.Detail = "no prior heartbeat event was found in the local events log."
		check.Action = "After creating an App heartbeat, let one cycle run or append one heartbeat event before depending on missed-wakeup detection."
		return check
	}
	if status.Status == "missed" {
		check.Status = "warning"
		check.Detail = fmt.Sprintf("heartbeat gap=%s estimatedMissedRuns=%d.", status.Gap, status.EstimatedMissedRuns)
		check.Action = "Surface missed heartbeat risk before normal dispatch/review work; inspect App automation and OS sleep state."
		return check
	}
	if status.Gap != "" {
		check.Detail = "heartbeat gap=" + status.Gap + "."
	}
	return check
}

func preflightWatchdogCheck(repoPath string) PreflightCheck {
	check := PreflightCheck{Name: "watchdog", Status: "passed", EvidenceLabel: "local/static", Detail: "macOS watchdog local/static status has no immediate warning."}
	watchdog, err := inspectWatchdogStatus(repoPath, "")
	if err != nil {
		check.Status = "warning"
		check.Detail = "watchdog status could not be inspected: " + err.Error()
		check.Action = "Inspect watchdog setup manually if missed wakeups matter."
		return check
	}
	if !watchdog.Installed {
		check.Status = "warning"
		check.Detail = "watchdog LaunchAgent is not installed for this repo."
		check.Action = "Install the local macOS watchdog if OS sleep or missed App heartbeat gaps matter."
		return check
	}
	if watchdog.LoadedStatus != "loaded" {
		check.Status = "warning"
		check.Detail = "watchdog plist exists but loaded status is " + watchdog.LoadedStatus + "."
		check.Action = "Load or reinstall the watchdog before relying on external missed-wakeup checks."
		return check
	}
	if !watchdog.ReportExists {
		check.Status = "warning"
		check.Detail = "watchdog is installed but no heartbeat report exists yet."
		check.Action = "Wait for launchd or run the watchdog once before relying on its status."
		return check
	}
	if watchdog.HeartbeatStatus != nil && watchdog.HeartbeatStatus.Status == "missed" {
		check.Status = "warning"
		check.Detail = "watchdog report indicates a missed heartbeat."
		check.Action = "Treat missed heartbeat as a local/static alert before dispatching more work."
		return check
	}
	return check
}

func preflightProjectMapCheck(status ProjectMapStatus) PreflightCheck {
	check := PreflightCheck{Name: "project-map", Status: "passed", EvidenceLabel: "local/static", Detail: "project map is present."}
	if status.Status == "missing" {
		check.Status = "warning"
		check.Detail = "project map is missing."
		check.Action = "Create or point to a project map before a long first orchestration run."
	} else if status.Path != "" {
		check.Detail = "project map path=" + status.Path + "."
	}
	return check
}

func preflightThreadMapCheck(status ThreadMapStatus) PreflightCheck {
	check := PreflightCheck{Name: "thread-map", Status: "passed", EvidenceLabel: "local/static", Detail: "thread map is present."}
	if status.Status == "missing" {
		check.Status = "warning"
		check.Detail = "thread map is missing."
		check.Action = "Create .codex-orchestrator/thread-map.md before relying on multiple long-lived Codex threads, routers, inboxes, or pulse monitors."
	} else if status.Path != "" {
		check.Detail = "thread map path=" + status.Path + "."
	}
	return check
}

func preflightConceptsCheck(status ConceptsStatus) PreflightCheck {
	check := PreflightCheck{Name: "concepts", Status: "passed", EvidenceLabel: "local/static", Detail: "concept library is present."}
	if status.Status == "missing" {
		check.Status = "warning"
		check.Detail = "concept library is missing."
		check.Action = "Create .codex-orchestrator/concepts.md before relying on a router or orchestrator to remember project-specific terms, decisions, rules, and historical pitfalls."
	} else if status.Path != "" {
		check.Detail = "concept library path=" + status.Path + "."
	}
	return check
}

func preflightInboxCheck(status InboxStatus) PreflightCheck {
	check := PreflightCheck{Name: "inbox", Status: "passed", EvidenceLabel: "local/static", Detail: "inbox is present."}
	if status.Status == "missing" {
		check.Status = "warning"
		check.Detail = "inbox is missing."
		check.Action = "Create .codex-orchestrator/inbox.md to collect issues, user feedback, external reviews, and run observations before routing them into tasks."
	} else if status.Path != "" {
		check.Detail = "inbox path=" + status.Path + "."
	}
	return check
}

func preflightPackageLaneCheck(guard PackageLaneGuard) PreflightCheck {
	check := PreflightCheck{Name: "package-lane", Status: "passed", EvidenceLabel: "local/static", Detail: "package lane guard is passed."}
	if guard.Status == "" {
		return check
	}
	check.Status = guard.Status
	check.Detail = guard.RecommendedAction
	if len(guard.Warnings) > 0 {
		check.Detail = strings.Join(guard.Warnings, " ")
	}
	if guard.Status == "warning" || guard.Status == "blocked" {
		check.Action = guard.RecommendedAction
	}
	return check
}

func preflightReviewPolicyCheck(summary PackageSummary) PreflightCheck {
	missing := []string{}
	for _, row := range summary.Rows {
		if row.ReviewRequired && packageExternalReviewMissing(row.ReviewStatus) {
			missing = append(missing, row.ID)
		}
	}
	check := PreflightCheck{Name: "external-review-policy", Status: "passed", EvidenceLabel: "local/static", Detail: "no package currently requires missing external review evidence."}
	if len(missing) > 0 {
		check.Status = "warning"
		check.Detail = "package(s) require external review evidence: " + strings.Join(missing, ", ")
		check.Action = "Generate review pack(s), run/import reviewer output, and keep proxy/advisory review status explicit before package closeout."
	}
	return check
}

func preflightSummary(report *PreflightReport) string {
	counts := map[string]int{}
	for _, check := range report.Checks {
		counts[check.Status]++
	}
	switch report.Status {
	case "blocked":
		return fmt.Sprintf("blocked: %d check(s) blocked, %d warning(s).", counts["blocked"], counts["warning"])
	case "warning":
		return fmt.Sprintf("warning: %d warning(s), no blocked checks.", counts["warning"])
	default:
		return "ready: all local/static preflight checks passed."
	}
}

func renderPreflightMarkdown(report PreflightReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# codex-orchestrator preflight\n\n")
	fmt.Fprintf(&b, "- generatedAt: `%s`\n", report.GeneratedAt)
	fmt.Fprintf(&b, "- status: `%s`\n", report.Status)
	fmt.Fprintf(&b, "- evidenceLabel: `%s`\n", report.EvidenceLabel)
	fmt.Fprintf(&b, "- repoPath: `%s`\n", report.RepoPath)
	fmt.Fprintf(&b, "- ledgerPath: `%s`\n", report.LedgerPath)
	fmt.Fprintf(&b, "- summary: %s\n", report.Summary)
	fmt.Fprintf(&b, "- boundary: %s\n", report.Boundary)
	fmt.Fprintf(&b, "\n## Checks\n\n")
	for _, check := range report.Checks {
		fmt.Fprintf(&b, "- `%s`: `%s` (%s) - %s\n", check.Name, check.Status, check.EvidenceLabel, check.Detail)
		if check.Action != "" {
			fmt.Fprintf(&b, "  - action: %s\n", check.Action)
		}
	}
	if len(report.RecommendedActions) > 0 {
		fmt.Fprintf(&b, "\n## Recommended Actions\n\n")
		for _, action := range uniqueSortedStrings(report.RecommendedActions) {
			fmt.Fprintf(&b, "- %s\n", action)
		}
	}
	fmt.Fprintf(&b, "\n## Next\n\n%s\n", report.NextSuggestedAction)
	return b.String()
}

func printPreflightReport(report *PreflightReport) {
	fmt.Printf("Preflight: %s (%s)\n", report.Status, report.Summary)
	fmt.Printf("Evidence: %s\n", report.EvidenceLabel)
	fmt.Printf("Boundary: %s\n", report.Boundary)
	for _, check := range report.Checks {
		fmt.Printf("- %s: %s - %s\n", check.Name, check.Status, check.Detail)
		if check.Action != "" {
			fmt.Printf("  action: %s\n", check.Action)
		}
	}
	fmt.Printf("Next: %s\n", report.NextSuggestedAction)
}

func buildPackageLaneGuard(summary PackageSummary, jobs JobSummary, pressure ReviewPressure, dispatchMode string) PackageLaneGuard {
	guard := PackageLaneGuard{
		EvidenceLabel:     "local/static",
		Status:            "passed",
		RecommendedAction: "Continue the current package lane; do not dispatch unrelated filler work.",
	}
	mode := normalizedDispatchMode(dispatchMode)
	if mode == "drain" || mode == "paused" {
		guard.DoNotDispatchReason = "run-mode=" + mode
		guard.RecommendedAction = "Do not dispatch new workers while run-mode is " + mode + "."
	}
	for _, row := range summary.Rows {
		if packageLaneActive(row.Status) {
			guard.ActivePackageIDs = append(guard.ActivePackageIDs, row.ID)
		}
	}
	sort.Strings(guard.ActivePackageIDs)
	if len(guard.ActivePackageIDs) > 0 {
		guard.CurrentPackageID = guard.ActivePackageIDs[0]
	}
	if jobs.UngroupedNonTerminal > 0 {
		guard.Status = "warning"
		guard.Warnings = append(guard.Warnings, fmt.Sprintf("%d non-terminal worker(s) have no packageId, so progress will look scattered.", jobs.UngroupedNonTerminal))
		guard.RecommendedAction = "Assign related worker tasks to a packageId before continuing unattended orchestration."
		return guard
	}
	if jobs.Total > 0 && summary.Total == 0 && jobs.LegacyTerminalUngrouped == jobs.Total {
		guard.RecommendedAction = "No active package lane is recorded; legacy terminal ungrouped tasks are ignored for dispatch decisions."
		return guard
	}
	if len(guard.ActivePackageIDs) > 1 {
		guard.Status = "warning"
		guard.Warnings = append(guard.Warnings, "multiple active package lanes: "+strings.Join(guard.ActivePackageIDs, ", "))
		guard.RecommendedAction = "Finish or explicitly block one package lane before dispatching across another lane."
		return guard
	}
	if mode == "active" && pressure.AvailableSlots > 0 && guard.CurrentPackageID != "" {
		guard.Status = "warning"
		guard.Warnings = append(guard.Warnings, "available dispatch slots exist, but a package lane is already active.")
		guard.RecommendedAction = "Only fill an available slot with work that belongs to package `" + guard.CurrentPackageID + "`."
	}
	if mode == "drain" || mode == "paused" {
		guard.Status = "passed"
	}
	return guard
}

func buildDispatchRecommendation(dispatchMode string, integration IntegrationState, pressure ReviewPressure, summary PackageSummary, laneGuard PackageLaneGuard, campaign *CampaignState) DispatchRecommendation {
	rec := DispatchRecommendation{
		EvidenceLabel:    "local/static",
		Recommended:      false,
		Reason:           "not evaluated",
		NextAction:       "Inspect repo, ledger, package lane, and worker state before dispatch.",
		AvailableSlots:   pressure.AvailableSlots,
		CapacityOnly:     true,
		CapacityWarning:  "availableSlots is local/static capacity only; dispatch only when dispatchRecommended is true and the next worker belongs to the current or selected package lane.",
		CurrentPackageID: laneGuard.CurrentPackageID,
	}
	mode := normalizedDispatchMode(dispatchMode)
	switch mode {
	case "drain", "paused":
		rec.Reason = "dispatch mode is " + mode
		rec.NextAction = "Do not dispatch new workers until run-mode is active."
		return rec
	}
	if integration.Dirty && !integration.StateDirOnly {
		rec.Reason = "integration workspace has business-file changes"
		rec.NextAction = "Classify or clean integration workspace changes before dispatch."
		return rec
	}
	if pressure.CleanupNeeded > 0 {
		rec.Reason = "cleanup-needed tasks exist"
		rec.NextAction = "Clean accepted workers before dispatching more work."
		return rec
	}
	if pressure.ReviewNeeded > 0 {
		rec.Reason = "completed-unreviewed tasks exist"
		rec.NextAction = "Review completed commits and merge or reject them before dispatching more work."
		return rec
	}
	if pressure.Blocked > 0 {
		rec.Reason = "blocked tasks exist"
		rec.NextAction = "Record or resolve blockers before dispatching more work."
		return rec
	}
	if pressure.Stale > 0 {
		rec.Reason = "stale tasks need inspection"
		rec.NextAction = "Inspect stale workers before dispatching more work."
		return rec
	}
	if pressure.Active > 0 || pressure.PendingSetup > 0 {
		rec.Reason = "active or pending worker exists"
		rec.NextAction = "Wait for the current package worker, or run dispatch reconcile if setup truth is out of sync."
		return rec
	}
	if laneGuard.Status == "warning" && laneGuard.DoNotDispatchReason != "" {
		rec.Reason = laneGuard.DoNotDispatchReason
		rec.NextAction = laneGuard.RecommendedAction
		return rec
	}
	if laneGuard.Status == "warning" && len(laneGuard.ActivePackageIDs) > 1 {
		rec.Reason = "multiple package lanes need attention"
		rec.NextAction = laneGuard.RecommendedAction
		return rec
	}
	if current, ok := currentPackageLane(summary); ok && current.Status == "review-needed" {
		rec.CurrentPackageID = current.ID
		rec.Reason = "current package has historical review debt"
		rec.NextAction = "Treat this as review debt, not a reason to switch active product lanes."
		return rec
	}
	if pressure.AvailableSlots <= 0 {
		rec.Reason = "no dispatch slots available"
		rec.NextAction = "Wait for current worker progress."
		return rec
	}
	if campaign != nil {
		if err := validateCampaignState(campaign); err != nil {
			rec.Reason = "campaign contract is inconsistent"
			rec.NextAction = "Repair the durable campaign contract before dispatching: " + err.Error()
			return rec
		}
		if campaign.Status != "active" {
			rec.Reason = "campaign is " + campaign.Status
			rec.NextAction = "Do not dispatch another package unless the user authorizes a new or resumed campaign."
			return rec
		}
		nextPackage, ok := campaignDispatchPackage(campaign, summary)
		if !ok {
			rec.Reason = "active campaign has no dispatchable named package"
			rec.NextAction = "Record the next campaign package, or mark the campaign completed, blocked, or user-paused."
			return rec
		}
		rec.Recommended = true
		rec.CurrentPackageID = nextPackage
		rec.Reason = "active campaign has a named package and local capacity is available"
		rec.NextAction = "Dispatch only campaign package `" + nextPackage + "` under the recorded campaign authority."
		return rec
	}
	rec.Recommended = true
	rec.Reason = "capacity available and no local blocker is visible"
	rec.NextAction = "Dispatch only the next coherent worker from the current or selected feature package; do not fill slots with unrelated safe work."
	return rec
}

func campaignDispatchPackage(campaign *CampaignState, summary PackageSummary) (string, bool) {
	if campaign == nil || campaign.Status != "active" {
		return "", false
	}
	candidates := []string{}
	if strings.TrimSpace(campaign.CurrentPackageID) != "" {
		candidates = append(candidates, strings.TrimSpace(campaign.CurrentPackageID))
	}
	candidates = append(candidates, campaign.RemainingPackages...)
	for _, candidate := range uniqueStringsPreserveOrder(candidates) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		terminal := false
		for _, row := range summary.Rows {
			if row.ID == candidate && row.Status == "cleaned" {
				terminal = true
				break
			}
		}
		if !terminal {
			return candidate, true
		}
	}
	return "", false
}

func packageLaneActive(status string) bool {
	switch status {
	case "blocked", "review-needed", "cleanup-needed", "attention-needed", "active":
		return true
	default:
		return false
	}
}

func buildTimeline(tasks []Task, observations []Observation, routineRuns []RoutineRun, limit int) []TimelineItem {
	items := []TimelineItem{}
	for index, observation := range observations {
		task := tasks[index]
		title := task.Title
		if title == task.ID {
			title = ""
		}
		items = append(items, TimelineItem{
			At:        observation.LastUpdatedAt,
			Kind:      "task",
			ID:        task.ID,
			PackageID: task.PackageID,
			Status:    observation.Status,
			Title:     title,
			Note:      firstNonEmpty(observation.Action, observation.Note),
		})
	}
	for _, run := range routineRuns {
		items = append(items, TimelineItem{
			At:        run.At,
			Kind:      "routine",
			ID:        run.RoutineID,
			PackageID: run.PackageID,
			Status:    run.Status,
			Note:      firstNonEmpty(run.NextSuggestedAction, run.BlockedReason),
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].At == "" && items[j].At != "" {
			return false
		}
		if items[i].At != "" && items[j].At == "" {
			return true
		}
		if items[i].At != items[j].At {
			return items[i].At > items[j].At
		}
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].ID < items[j].ID
	})
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items
}

func taskBudgetFromFlags(maxRuntimeMinutes int, reviewBudgetMinutes int, note string) *BudgetMetadata {
	note = strings.TrimSpace(note)
	if maxRuntimeMinutes == 0 && reviewBudgetMinutes == 0 && note == "" {
		return nil
	}
	return &BudgetMetadata{
		MaxRuntimeMinutes:   maxRuntimeMinutes,
		ReviewBudgetMinutes: reviewBudgetMinutes,
		Note:                note,
	}
}

func summarizeTaskBudgets(tasks []Task) BudgetSummary {
	var summary BudgetSummary
	for _, task := range tasks {
		if task.Budget == nil {
			summary.TasksMissingBudget++
			continue
		}
		summary.TasksWithBudget++
		summary.TotalMaxRuntimeMinutes += task.Budget.MaxRuntimeMinutes
		summary.TotalReviewBudgetMinutes += task.Budget.ReviewBudgetMinutes
	}
	return summary
}

func addRoutineBudgetSummary(summary *BudgetSummary, dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		var spec RoutineSpec
		if err := json.Unmarshal(data, &spec); err != nil {
			continue
		}
		if spec.MaxRuntimeMinutes > 0 || spec.ReviewBudgetMinutes > 0 {
			summary.RoutineSpecsWithBudget++
		} else {
			summary.RoutineSpecsMissingBudget++
		}
	}
}

func calculateBudgetPressure(tasks []Task, observations []Observation, observedAt time.Time, routineSpecsMissingBudget int) BudgetPressureSummary {
	summary := BudgetPressureSummary{EvidenceLabel: "local/static"}
	for index := range tasks {
		pressure := taskBudgetPressure(tasks[index], observations[index].Status, observedAt)
		observations[index].BudgetPressure = pressure
		if pressure == nil {
			continue
		}
		switch pressure.Status {
		case "missing":
			summary.TasksMissingBudget++
		case "near-limit":
			summary.TasksNearLimit++
		case "exceeded":
			summary.TasksExceeded++
		case "unknown":
			if pressure.ReviewTimestampMissing {
				summary.TasksWithUnknownReviewTime++
			}
		}
		summary.Warnings = append(summary.Warnings, pressure.Warnings...)
	}
	if routineSpecsMissingBudget > 0 {
		summary.RoutineSpecsMissingBudget = routineSpecsMissingBudget
		summary.Warnings = append(summary.Warnings, fmt.Sprintf("%d routine spec(s) are missing local budget metadata.", routineSpecsMissingBudget))
	}
	return summary
}

func buildRuntimeStatusReport(tasks []Task, observations []Observation, pressure ReviewPressure, observedAt time.Time) RuntimeStatusReport {
	const recentWindowHours = 24
	recentAfter := observedAt.Add(-recentWindowHours * time.Hour)
	report := RuntimeStatusReport{
		EvidenceLabel:          "local/static",
		RecentWindowHours:      recentWindowHours,
		MaxConcurrency:         pressure.MaxConcurrency,
		UsedDispatchSlots:      pressure.MaxConcurrency - pressure.AvailableSlots,
		AvailableDispatchSlots: pressure.AvailableSlots,
	}
	for index, observation := range observations {
		task := tasks[index]
		item := runtimeStatusItem(task, observation)
		switch observation.Status {
		case "active":
			report.ActiveWorkers = append(report.ActiveWorkers, item)
		case "pending-setup":
			report.PendingSetup = append(report.PendingSetup, item)
		case "completed-unreviewed":
			report.CompletedUnreviewed = append(report.CompletedUnreviewed, item)
		case "blocked":
			report.Blockers = append(report.Blockers, item)
		case "cleanup-needed":
			report.CleanupNeeded = append(report.CleanupNeeded, item)
		case "stale-needs-inspection":
			if observation.Signal == "dirty-uncommitted" {
				report.DirtyUncommitted = append(report.DirtyUncommitted, item)
			} else {
				report.StaleNeedsInspection = append(report.StaleNeedsInspection, item)
			}
		}
		if recent, ok := recentMergedOrCleanedItem(task, observation, recentAfter); ok {
			report.RecentMergedOrCleaned = append(report.RecentMergedOrCleaned, recent)
		}
	}
	sortRuntimeStatusItems(report.ActiveWorkers)
	sortRuntimeStatusItems(report.PendingSetup)
	sortRuntimeStatusItems(report.DirtyUncommitted)
	sortRuntimeStatusItems(report.CompletedUnreviewed)
	sortRuntimeStatusItems(report.StaleNeedsInspection)
	sortRuntimeStatusItems(report.Blockers)
	sortRuntimeStatusItems(report.CleanupNeeded)
	sortRuntimeStatusItemsByLatest(report.RecentMergedOrCleaned)
	report.Summary = runtimeStatusSummary(report)
	return report
}

func buildJobSummary(tasks []Task, observations []Observation, counts map[string]int) JobSummary {
	rows := make([]JobStatusItem, 0, len(observations))
	visibleRows := []JobStatusItem{}
	legacyRows := []JobStatusItem{}
	ungroupedNonTerminal := 0
	for index, observation := range observations {
		task := tasks[index]
		title := task.Title
		if title == task.ID {
			title = ""
		}
		row := JobStatusItem{
			ID:                task.ID,
			Status:            observation.Status,
			Signal:            observation.Signal,
			Title:             title,
			PackageID:         task.PackageID,
			Branch:            firstNonEmpty(observation.Branch, task.Branch),
			Worktree:          firstNonEmpty(observation.Worktree, task.Worktree),
			PendingWorktreeID: task.PendingWorktreeID,
			LastUpdatedAt:     observation.LastUpdatedAt,
			Action:            observation.Action,
		}
		rows = append(rows, row)
		if row.PackageID == "" && isTerminalStatus(row.Status) {
			legacyRows = append(legacyRows, row)
			continue
		}
		if row.PackageID == "" && !isTerminalStatus(row.Status) {
			ungroupedNonTerminal++
		}
		visibleRows = append(visibleRows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Status == rows[j].Status {
			return rows[i].ID < rows[j].ID
		}
		return jobStatusRank(rows[i].Status) < jobStatusRank(rows[j].Status)
	})
	sort.Slice(visibleRows, func(i, j int) bool {
		if visibleRows[i].Status == visibleRows[j].Status {
			return visibleRows[i].ID < visibleRows[j].ID
		}
		return jobStatusRank(visibleRows[i].Status) < jobStatusRank(visibleRows[j].Status)
	})
	sort.Slice(legacyRows, func(i, j int) bool {
		if legacyRows[i].Status == legacyRows[j].Status {
			return legacyRows[i].ID < legacyRows[j].ID
		}
		return jobStatusRank(legacyRows[i].Status) < jobStatusRank(legacyRows[j].Status)
	})
	return JobSummary{
		EvidenceLabel:            "local/static",
		Total:                    len(observations),
		Counts:                   copyStringIntMap(counts),
		Acceptance:               buildAcceptanceSummary(counts),
		LegacyTerminalUngrouped:  len(legacyRows),
		UngroupedNonTerminal:     ungroupedNonTerminal,
		Rows:                     rows,
		VisibleRows:              visibleRows,
		LegacyTerminalHiddenRows: legacyRows,
	}
}

func buildAcceptanceSummary(counts map[string]int) AcceptanceSummary {
	accepted := counts["merged"] + counts["released"] + counts["cleaned"]
	rejected := counts["rejected"]
	abandoned := counts["abandoned"]
	terminalDecisions := accepted + rejected + abandoned
	summary := AcceptanceSummary{
		EvidenceLabel:      "local/static",
		Accepted:           accepted,
		Rejected:           rejected,
		Abandoned:          abandoned,
		Blocked:            counts["blocked"],
		Reviewable:         counts["completed-unreviewed"],
		InProgress:         counts["active"] + counts["pending-setup"] + counts["stale-needs-inspection"],
		CleanupNeeded:      counts["cleanup-needed"],
		TerminalDecisions:  terminalDecisions,
		AcceptedChangeRate: "n/a",
		Interpretation:     "acceptedChangeRate is accepted / (accepted + rejected + abandoned), excluding active, reviewable, cleanup-needed, and blocked tasks.",
	}
	if terminalDecisions > 0 {
		summary.AcceptedChangeRate = fmt.Sprintf("%d%%", accepted*100/terminalDecisions)
	}
	return summary
}

func buildPackageSummary(tasks []Task, observations []Observation, routineRuns []RoutineRun) PackageSummary {
	rowsByID := map[string]*PackageStatusItem{}
	for index, task := range tasks {
		packageID := strings.TrimSpace(task.PackageID)
		if packageID == "" {
			continue
		}
		row := rowsByID[packageID]
		if row == nil {
			row = &PackageStatusItem{
				ID:     packageID,
				Counts: map[string]int{},
			}
			rowsByID[packageID] = row
		}
		observation := observations[index]
		status := observation.Status
		if status == "" {
			status = emptyDefault(task.Status, "unknown")
		}
		row.TaskCount++
		row.Counts[status]++
		switch status {
		case "active", "pending-setup", "stale-needs-inspection":
			row.ActiveTaskIDs = append(row.ActiveTaskIDs, task.ID)
		case "completed-unreviewed":
			row.ReviewTaskIDs = append(row.ReviewTaskIDs, task.ID)
		case "blocked":
			row.BlockedTaskIDs = append(row.BlockedTaskIDs, task.ID)
		case "cleanup-needed":
			row.CleanupTaskIDs = append(row.CleanupTaskIDs, task.ID)
		case "merged", "released", "cleaned":
			row.RecentTaskIDs = append(row.RecentTaskIDs, task.ID)
		default:
			row.OtherTaskIDs = append(row.OtherTaskIDs, task.ID)
		}
		if observation.LastUpdatedAt > row.LatestUpdatedAt {
			row.LatestUpdatedAt = observation.LastUpdatedAt
		}
	}
	sortedRuns := append([]RoutineRun(nil), routineRuns...)
	sort.SliceStable(sortedRuns, func(i, j int) bool {
		if sortedRuns[i].At != sortedRuns[j].At {
			return sortedRuns[i].At < sortedRuns[j].At
		}
		if sortedRuns[i].PackageID != sortedRuns[j].PackageID {
			return sortedRuns[i].PackageID < sortedRuns[j].PackageID
		}
		return sortedRuns[i].Reviewer < sortedRuns[j].Reviewer
	})
	for _, run := range sortedRuns {
		packageID := strings.TrimSpace(run.PackageID)
		if packageID == "" {
			continue
		}
		row := rowsByID[packageID]
		if row == nil {
			row = &PackageStatusItem{
				ID:     packageID,
				Counts: map[string]int{},
			}
			rowsByID[packageID] = row
		}
		if run.At > row.LatestUpdatedAt {
			row.LatestUpdatedAt = run.At
		}
		if run.RoutineID == "external-reviewer" {
			row.ReviewStatus = packageReviewStatus(row.ReviewStatus, run)
		}
	}
	rows := make([]PackageStatusItem, 0, len(rowsByID))
	for _, row := range rowsByID {
		sort.Strings(row.ActiveTaskIDs)
		sort.Strings(row.ReviewTaskIDs)
		sort.Strings(row.BlockedTaskIDs)
		sort.Strings(row.CleanupTaskIDs)
		sort.Strings(row.RecentTaskIDs)
		sort.Strings(row.OtherTaskIDs)
		row.Status, row.NextSuggestedAction = packageStatusAndAction(*row)
		row.ProgressLabel = packageProgressLabel(*row)
		row.HumanSummary = packageHumanSummary(*row)
		if row.ReviewStatus == "" {
			row.ReviewStatus = "external-review-not-recorded"
		}
		applyPackageReviewPolicy(row)
		applyPackageCloseoutHint(row)
		row.HumanSummary = packageHumanSummary(*row)
		rows = append(rows, *row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Status != rows[j].Status {
			return packageStatusRank(rows[i].Status) < packageStatusRank(rows[j].Status)
		}
		if rows[i].LatestUpdatedAt != rows[j].LatestUpdatedAt {
			return rows[i].LatestUpdatedAt > rows[j].LatestUpdatedAt
		}
		return rows[i].ID < rows[j].ID
	})
	currentLane, currentLaneOK := selectCurrentPackageLane(rows)
	currentLaneID := ""
	if currentLaneOK {
		currentLaneID = currentLane.ID
	}
	historicalReviewDebt := packageRowsWithStatusExcept(rows, "review-needed", currentLaneID)
	cleanedPackageHistory := packageRowsWithStatusExcept(rows, "cleaned", currentLaneID)
	return PackageSummary{
		EvidenceLabel:         "local/static",
		Total:                 len(rows),
		CurrentLane:           optionalPackageStatusItem(currentLane, currentLaneOK),
		HistoricalReviewDebt:  historicalReviewDebt,
		CleanedPackageHistory: cleanedPackageHistory,
		Rows:                  rows,
	}
}

func optionalPackageStatusItem(row PackageStatusItem, ok bool) *PackageStatusItem {
	if !ok {
		return nil
	}
	return &row
}

func packageRowsWithStatusExcept(rows []PackageStatusItem, status string, exceptID string) []PackageStatusItem {
	var out []PackageStatusItem
	for _, row := range rows {
		if row.Status == status && row.ID != exceptID {
			out = append(out, row)
		}
	}
	return out
}

func runtimeStatusItem(task Task, observation Observation) RuntimeStatusItem {
	item := RuntimeStatusItem{
		ID:                task.ID,
		Title:             task.Title,
		PackageID:         task.PackageID,
		LedgerStatus:      task.Status,
		ObservedStatus:    observation.Status,
		Signal:            observation.Signal,
		Branch:            firstNonEmpty(observation.Branch, task.Branch),
		Worktree:          firstNonEmpty(observation.Worktree, task.Worktree),
		PendingWorktreeID: task.PendingWorktreeID,
		LastUpdatedAt:     observation.LastUpdatedAt,
		Action:            observation.Action,
		Note:              observation.Note,
		State:             observation.State,
	}
	if item.Title == item.ID {
		item.Title = ""
	}
	return item
}

func recentMergedOrCleanedItem(task Task, observation Observation, recentAfter time.Time) (RuntimeStatusItem, bool) {
	if observation.Status == "cleanup-needed" {
		return RuntimeStatusItem{}, false
	}
	event, ok := latestTaskEvent(task, func(event map[string]string) bool {
		status := event["status"]
		if status == "" {
			status = event["result"]
		}
		switch status {
		case "merged", "released", "cleaned":
			return true
		default:
			return false
		}
	})
	if !ok {
		return RuntimeStatusItem{}, false
	}
	at, err := time.Parse(time.RFC3339, event["at"])
	if err != nil || at.Before(recentAfter) {
		return RuntimeStatusItem{}, false
	}
	item := runtimeStatusItem(task, observation)
	item.ObservedStatus = event["status"]
	if item.ObservedStatus == "" {
		item.ObservedStatus = event["result"]
	}
	item.LastUpdatedAt = event["at"]
	if note := strings.TrimSpace(event["note"]); note != "" {
		item.Note = note
	}
	return item, true
}

func sortRuntimeStatusItems(items []RuntimeStatusItem) {
	sort.Slice(items, func(i, j int) bool {
		return items[i].ID < items[j].ID
	})
}

func sortRuntimeStatusItemsByLatest(items []RuntimeStatusItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].LastUpdatedAt == items[j].LastUpdatedAt {
			return items[i].ID < items[j].ID
		}
		return items[i].LastUpdatedAt > items[j].LastUpdatedAt
	})
}

func runtimeStatusSummary(report RuntimeStatusReport) string {
	parts := []string{
		fmt.Sprintf("active=%d", len(report.ActiveWorkers)),
		fmt.Sprintf("pending=%d", len(report.PendingSetup)),
		fmt.Sprintf("dirty=%d", len(report.DirtyUncommitted)),
		fmt.Sprintf("review=%d", len(report.CompletedUnreviewed)),
		fmt.Sprintf("blocked=%d", len(report.Blockers)),
		fmt.Sprintf("cleanup=%d", len(report.CleanupNeeded)),
		fmt.Sprintf("recentMergedOrCleaned=%d", len(report.RecentMergedOrCleaned)),
		fmt.Sprintf("availableSlots=%d", report.AvailableDispatchSlots),
	}
	if len(report.StaleNeedsInspection) > 0 {
		parts = append(parts, fmt.Sprintf("stale=%d", len(report.StaleNeedsInspection)))
	}
	return strings.Join(parts, " ")
}

func taskBudgetPressure(task Task, observedStatus string, observedAt time.Time) *BudgetPressure {
	if isTerminalStatus(observedStatus) {
		return nil
	}
	if task.Budget == nil {
		return &BudgetPressure{
			Status:        "missing",
			EvidenceLabel: "local/static",
			Warnings:      []string{fmt.Sprintf("Task %s is missing runtime/review budget metadata.", task.ID)},
		}
	}
	pressure := &BudgetPressure{
		Status:        "ok",
		EvidenceLabel: "local/static",
	}
	if task.Budget.MaxRuntimeMinutes > 0 {
		if startedAt, ok := taskRecordedAt(task); ok {
			elapsed := elapsedMinutes(startedAt, observedAt)
			pressure.RuntimeElapsedMinutes = elapsed
			pressure.RuntimeBudgetMinutes = task.Budget.MaxRuntimeMinutes
			addBudgetLimitWarning(pressure, task.ID, "runtime", elapsed, task.Budget.MaxRuntimeMinutes)
		}
	}
	if task.Budget.ReviewBudgetMinutes > 0 && observedStatus == "completed-unreviewed" {
		pressure.ReviewBudgetMinutes = task.Budget.ReviewBudgetMinutes
		if reviewAt, ok := taskReviewReadyAt(task); ok {
			elapsed := elapsedMinutes(reviewAt, observedAt)
			pressure.ReviewElapsedMinutes = elapsed
			addBudgetLimitWarning(pressure, task.ID, "review", elapsed, task.Budget.ReviewBudgetMinutes)
		} else {
			pressure.Status = worstBudgetStatus(pressure.Status, "unknown")
			pressure.ReviewTimestampMissing = true
			pressure.Warnings = append(pressure.Warnings, fmt.Sprintf("Task %s is review-ready but has no recorded review-ready timestamp; review budget elapsed time is unknown.", task.ID))
		}
	}
	if len(pressure.Warnings) == 0 {
		return nil
	}
	return pressure
}

func addBudgetLimitWarning(pressure *BudgetPressure, taskID string, kind string, elapsed int, limit int) {
	if limit <= 0 {
		return
	}
	switch {
	case elapsed >= limit:
		pressure.Status = worstBudgetStatus(pressure.Status, "exceeded")
		pressure.Warnings = append(pressure.Warnings, fmt.Sprintf("Task %s %s budget exceeded: %dm elapsed of %dm.", taskID, kind, elapsed, limit))
	case elapsed*100 >= limit*80:
		pressure.Status = worstBudgetStatus(pressure.Status, "near-limit")
		pressure.Warnings = append(pressure.Warnings, fmt.Sprintf("Task %s %s budget near limit: %dm elapsed of %dm.", taskID, kind, elapsed, limit))
	}
}

func worstBudgetStatus(current string, next string) string {
	rank := map[string]int{"ok": 0, "unknown": 1, "missing": 2, "near-limit": 3, "exceeded": 4}
	if rank[next] > rank[current] {
		return next
	}
	return current
}
