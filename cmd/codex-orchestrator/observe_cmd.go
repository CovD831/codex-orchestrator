package main

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

var inspectLaunchAgentLoadedFn = inspectLaunchAgentLoaded

func cmdObserve(args []string) error {
	fs := flag.NewFlagSet("observe", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	jsonOut := fs.Bool("json", false, "print JSON")
	writeReport := fs.String("write-report", "", "write JSON report")
	writeSummary := fs.String("write-summary", "", "write Markdown summary")
	staleAfter := fs.Duration("stale-after", 15*time.Minute, "stale threshold")
	reconcile := fs.Bool("reconcile", false, "reconcile deterministic local git truth into the ledger")
	write := fs.Bool("write", false, "allow observe --reconcile to update ledger and events")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *write && !*reconcile {
		return errors.New("observe --write requires --reconcile")
	}
	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	summary, err := observeWithOptions(resolvedLedger, *staleAfter)
	if err != nil {
		return err
	}
	if *reconcile {
		if !*write {
			return errors.New("observe --reconcile requires --write to mutate ledger state")
		}
		resolvedEvents := eventsPathForLedger(resolvedLedger)
		reconciliation, err := reconcileObserveSummary(resolvedLedger, resolvedEvents, summary)
		if err != nil {
			return err
		}
		summary, err = observeWithOptions(resolvedLedger, *staleAfter)
		if err != nil {
			return err
		}
		summary.Reconciliation = reconciliation
	}
	if *writeReport != "" {
		if err := writeJSON(*writeReport, summary); err != nil {
			return err
		}
	}
	if *writeSummary != "" {
		if err := writeText(*writeSummary, renderSummary(summary)); err != nil {
			return err
		}
	}
	if *jsonOut {
		return printJSON(summary)
	}
	printObservations(summary)
	return nil
}

func reconcileObserveSummary(ledgerPath string, eventsPath string, summary ObserveSummary) (*ObserveReconciliationReport, error) {
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return nil, err
	}
	report := &ObserveReconciliationReport{
		EvidenceLabel: "local/static",
		Status:        "unchanged",
	}
	observationsByID := map[string]Observation{}
	for _, observation := range summary.Observations {
		if observation.ID != "" {
			observationsByID[observation.ID] = observation
		}
	}
	now := nowISO()
	events := make([]map[string]any, 0)
	for index := range ledger.Tasks {
		task := &ledger.Tasks[index]
		if isTerminalStatus(task.Status) || task.Status == "blocked" {
			continue
		}
		observation, ok := observationsByID[task.ID]
		if !ok {
			continue
		}
		changes := []string{}
		if task.Worktree == "" && observation.Worktree != "" {
			task.Worktree = observation.Worktree
			changes = append(changes, "recorded worktree")
		}
		if task.Branch == "" && observation.Branch != "" {
			task.Branch = observation.Branch
			changes = append(changes, "recorded branch")
		}
		nextStatus := ""
		switch observation.Status {
		case "completed-unreviewed":
			if task.Status != "completed-unreviewed" {
				nextStatus = "completed-unreviewed"
			}
		case "active":
			if task.Status == "" || task.Status == "pending-setup" {
				nextStatus = "active"
			}
		}
		if nextStatus != "" {
			task.Status = nextStatus
			changes = append(changes, "status="+nextStatus)
		}
		if len(changes) == 0 {
			continue
		}
		note := "Observe reconciled deterministic local git truth: " + strings.Join(changes, ", ") + "."
		task.LastObservation = map[string]string{
			"at":     now,
			"result": task.Status,
			"note":   note,
		}
		event := map[string]any{
			"at":       now,
			"type":     "observe-reconcile",
			"taskId":   task.ID,
			"status":   task.Status,
			"worktree": task.Worktree,
			"branch":   task.Branch,
			"note":     note,
		}
		if task.PendingWorktreeID != "" {
			event["pendingWorktreeId"] = task.PendingWorktreeID
		}
		task.History = append(task.History, compactEvent(event))
		events = append(events, event)
		report.Updated++
		report.Actions = append(report.Actions, fmt.Sprintf("%s: %s", task.ID, strings.Join(changes, ", ")))
	}
	if report.Updated > 0 {
		ledger.UpdatedAt = now
		if err := commitLedgerAndEvents(ledgerPath, eventsPath, &ledger, events); err != nil {
			return nil, err
		}
		report.Status = "updated"
	}
	if report.Updated == 0 {
		report.Actions = append(report.Actions, "No deterministic observe reconciliation was needed.")
	}
	return report, nil
}

func cmdHeartbeat(args []string) error {
	fs := flag.NewFlagSet("heartbeat", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	eventsPath := fs.String("events", "", "events path")
	jsonOut := fs.Bool("json", false, "print JSON")
	writeReport := fs.String("write-report", "", "write latest JSON report")
	writeSummary := fs.String("write-summary", "", "write latest Markdown summary")
	interval := fs.Duration("interval", 5*time.Minute, "heartbeat interval")
	missedAfter := fs.Duration("missed-after", 0, "missed heartbeat threshold; defaults to 3x interval")
	count := fs.Int("count", 1, "number of checks; 0 runs forever")
	staleAfter := fs.Duration("stale-after", 15*time.Minute, "stale threshold")
	checkOnly := fs.Bool("check-only", false, "inspect heartbeat gap and write reports without appending a heartbeat event")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *count < 0 {
		return errors.New("heartbeat --count cannot be negative")
	}
	if *interval < 0 {
		return errors.New("heartbeat --interval cannot be negative")
	}
	if *missedAfter < 0 {
		return errors.New("heartbeat --missed-after cannot be negative")
	}
	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	resolvedEvents := *eventsPath
	if resolvedEvents == "" {
		resolvedEvents = eventsPathForLedger(resolvedLedger)
	}
	iteration := 0
	for {
		iteration++
		summary, err := observeWithOptions(resolvedLedger, *staleAfter)
		if err != nil {
			return err
		}
		summary.HeartbeatStatus = inspectHeartbeatGap(resolvedEvents, *interval, *missedAfter, summary.ObservedAt)
		if *writeReport != "" {
			if err := writeJSON(*writeReport, summary); err != nil {
				return err
			}
		}
		if *writeSummary != "" {
			if err := writeText(*writeSummary, renderSummary(summary)); err != nil {
				return err
			}
		}
		if !*checkOnly {
			event := map[string]any{
				"at":     summary.ObservedAt,
				"type":   "heartbeat",
				"status": summary.OverallStatus,
				"note":   strings.Join(summary.RecommendedActions, " | "),
			}
			if summary.HeartbeatStatus != nil && summary.HeartbeatStatus.Status == "missed" {
				event["missedHeartbeat"] = summary.HeartbeatStatus
			}
			if err := appendEvent(resolvedEvents, event); err != nil {
				return err
			}
		}
		if *jsonOut {
			if err := printJSON(summary); err != nil {
				return err
			}
		} else {
			printObservations(summary)
		}
		if *count > 0 && iteration >= *count {
			return nil
		}
		if *interval == 0 {
			return nil
		}
		time.Sleep(*interval)
	}
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	jsonOut := fs.Bool("json", false, "print JSON")
	htmlOut := fs.Bool("html", false, "print local/static HTML status page")
	writeHTML := fs.String("write-html", "", "write local/static HTML status page")
	writeSummary := fs.String("write-summary", "", "write Markdown status summary")
	writeReport := fs.String("write-report", "", "write JSON status report; defaults to status.json next to --write-summary or --write-html")
	staleAfter := fs.Duration("stale-after", 15*time.Minute, "stale threshold")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *jsonOut && *htmlOut {
		return errors.New("status supports only one output format: choose --json or --html")
	}
	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	ledger, err := loadLedger(resolvedLedger)
	if err != nil {
		return err
	}
	ledgerCounts := map[string]int{}
	for _, task := range ledger.Tasks {
		status := task.Status
		if status == "" {
			status = "unknown"
		}
		ledgerCounts[status]++
	}
	summary, err := observeWithOptions(resolvedLedger, *staleAfter)
	if err != nil {
		return err
	}
	summary.Preflight = buildPreflightReportFromSummary(resolvedLedger, eventsPathForLedger(resolvedLedger), ledger, summary, 20*time.Minute, 45*time.Minute)
	result := map[string]any{
		"ledger":                 resolvedLedger,
		"projectRoot":            ledger.ProjectRoot,
		"defaultBranch":          ledger.DefaultBranch,
		"dispatchMode":           summary.DispatchMode,
		"dispatchModeLabel":      humanDispatchModeLabel(summary.DispatchMode),
		"dispatchNote":           emptyToNil(summary.DispatchNote),
		"campaign":               summary.Campaign,
		"campaignPause":          summary.CampaignPause,
		"taskCount":              len(ledger.Tasks),
		"routineRunCount":        len(ledger.RoutineRuns),
		"overallStatus":          summary.OverallStatus,
		"counts":                 summary.Counts,
		"ledgerCounts":           ledgerCounts,
		"reviewPressure":         summary.ReviewPressure,
		"budgetSummary":          summary.BudgetSummary,
		"budgetPressure":         summary.BudgetPressure,
		"integration":            summary.Integration,
		"runtimeStatus":          summary.RuntimeStatus,
		"jobSummary":             summary.JobSummary,
		"packageSummary":         summary.PackageSummary,
		"packageLaneGuard":       summary.PackageLaneGuard,
		"dispatchRecommendation": summary.DispatchRecommendation,
		"projectMap":             summary.ProjectMap,
		"threadMap":              summary.ThreadMap,
		"concepts":               summary.Concepts,
		"inbox":                  summary.Inbox,
		"preflight":              summary.Preflight,
		"timeline":               summary.Timeline,
		"tasks":                  ledger.Tasks,
		"observations":           summary.Observations,
		"recentRoutineRuns":      summary.RecentRoutineRuns,
	}
	if *writeHTML != "" {
		if err := writeText(*writeHTML, renderStatusHTML(summary, ledger, resolvedLedger)); err != nil {
			return err
		}
	}
	if *writeSummary != "" {
		if err := writeText(*writeSummary, renderSummary(summary)); err != nil {
			return err
		}
	}
	statusReportPath := strings.TrimSpace(*writeReport)
	if statusReportPath == "" {
		statusReportPath = defaultStatusReportPath(*writeSummary, *writeHTML)
	}
	if statusReportPath != "" {
		if err := writeJSON(statusReportPath, result); err != nil {
			return err
		}
	}
	if *jsonOut {
		return printJSON(result)
	}
	if *htmlOut {
		fmt.Print(renderStatusHTML(summary, ledger, resolvedLedger))
		return nil
	}
	fmt.Printf("Ledger: %s\n", resolvedLedger)
	fmt.Printf("Project: %s default=%s\n", ledger.ProjectRoot, ledger.DefaultBranch)
	fmt.Printf("Dispatch mode: %s", humanDispatchModeLabel(summary.DispatchMode))
	if summary.DispatchNote != "" {
		fmt.Printf(" note=%q", summary.DispatchNote)
	}
	fmt.Println()
	if summary.Campaign != nil {
		fmt.Printf("Campaign: %s status=%s remainingPackages=%d\n", summary.Campaign.ID, summary.Campaign.Status, len(summary.Campaign.RemainingPackages))
	}
	fmt.Printf("Campaign pause allowed (%s): %t reason=%q\n", summary.CampaignPause.EvidenceLabel, summary.CampaignPause.Allowed, summary.CampaignPause.Reason)
	fmt.Printf("Tasks: %d overall=%s\n", len(ledger.Tasks), summary.OverallStatus)
	fmt.Printf("Runtime status (%s): %s\n", summary.RuntimeStatus.EvidenceLabel, summary.RuntimeStatus.Summary)
	fmt.Printf("Dispatch recommended (%s): %t", summary.DispatchRecommendation.EvidenceLabel, summary.DispatchRecommendation.Recommended)
	if summary.DispatchRecommendation.Reason != "" {
		fmt.Printf(" reason=%q", summary.DispatchRecommendation.Reason)
	}
	fmt.Println()
	if summary.DispatchRecommendation.CapacityWarning != "" {
		fmt.Printf("Dispatch capacity warning: %s\n", summary.DispatchRecommendation.CapacityWarning)
	}
	fmt.Printf("Jobs: total=%d counts=%s\n", summary.JobSummary.Total, formatIntMap(summary.JobSummary.Counts))
	fmt.Printf("Acceptance (%s): accepted=%d rejected=%d abandoned=%d blocked=%d reviewable=%d inProgress=%d rate=%s\n",
		summary.JobSummary.Acceptance.EvidenceLabel,
		summary.JobSummary.Acceptance.Accepted,
		summary.JobSummary.Acceptance.Rejected,
		summary.JobSummary.Acceptance.Abandoned,
		summary.JobSummary.Acceptance.Blocked,
		summary.JobSummary.Acceptance.Reviewable,
		summary.JobSummary.Acceptance.InProgress,
		summary.JobSummary.Acceptance.AcceptedChangeRate,
	)
	fmt.Printf("Packages: total=%d\n", summary.PackageSummary.Total)
	fmt.Printf("Lane guard (%s): %s", summary.PackageLaneGuard.EvidenceLabel, summary.PackageLaneGuard.Status)
	if summary.PackageLaneGuard.CurrentPackageID != "" {
		fmt.Printf(" current=%s", summary.PackageLaneGuard.CurrentPackageID)
	}
	fmt.Println()
	if summary.Preflight != nil {
		fmt.Printf("Preflight (%s): %s - %s\n", summary.Preflight.EvidenceLabel, summary.Preflight.Status, summary.Preflight.Summary)
	}
	fmt.Printf("Project map (%s): %s", summary.ProjectMap.EvidenceLabel, summary.ProjectMap.Status)
	if summary.ProjectMap.Path != "" {
		fmt.Printf(" path=%s", summary.ProjectMap.Path)
	}
	fmt.Println()
	fmt.Printf("Thread map (%s): %s", summary.ThreadMap.EvidenceLabel, summary.ThreadMap.Status)
	if summary.ThreadMap.Path != "" {
		fmt.Printf(" path=%s", summary.ThreadMap.Path)
	}
	fmt.Println()
	fmt.Printf("Concepts (%s): %s", summary.Concepts.EvidenceLabel, summary.Concepts.Status)
	if summary.Concepts.Path != "" {
		fmt.Printf(" path=%s", summary.Concepts.Path)
	}
	fmt.Println()
	fmt.Printf("Inbox (%s): %s", summary.Inbox.EvidenceLabel, summary.Inbox.Status)
	if summary.Inbox.Path != "" {
		fmt.Printf(" path=%s", summary.Inbox.Path)
	}
	fmt.Println()
	fmt.Printf("Dispatch slots: used=%d/%d available=%d\n",
		summary.RuntimeStatus.UsedDispatchSlots,
		summary.RuntimeStatus.MaxConcurrency,
		summary.RuntimeStatus.AvailableDispatchSlots,
	)
	printRuntimeStatusReport(summary.RuntimeStatus)
	printPackageSummary(summary.PackageSummary)
	if *writeHTML != "" {
		fmt.Printf("Status HTML: %s\n", *writeHTML)
	}
	if *writeSummary != "" {
		fmt.Printf("Status summary: %s\n", *writeSummary)
	}
	if statusReportPath != "" {
		fmt.Printf("Status JSON: %s\n", statusReportPath)
	}
	return nil
}

func cmdContext(args []string) error {
	fs := flag.NewFlagSet("context", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	jsonOut := fs.Bool("json", false, "print JSON")
	writeFile := fs.String("write-file", "", "write Markdown resume/context pack")
	writeReport := fs.String("write-report", "", "write JSON context report")
	staleAfter := fs.Duration("stale-after", 15*time.Minute, "stale threshold")
	if err := fs.Parse(args); err != nil {
		return err
	}
	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	summary, err := observeWithOptions(resolvedLedger, *staleAfter)
	if err != nil {
		return err
	}
	report := buildContextPackReport(summary, resolvedLedger)
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *writeFile != "" {
		if err := writeText(*writeFile, renderContextPackMarkdown(report)); err != nil {
			return err
		}
	}
	if *jsonOut {
		return printJSON(report)
	}
	fmt.Print(renderContextPackMarkdown(report))
	if *writeFile != "" {
		fmt.Printf("\nContext pack: %s\n", *writeFile)
	}
	if *writeReport != "" {
		fmt.Printf("Context JSON: %s\n", *writeReport)
	}
	return nil
}

func buildContextPackReport(summary ObserveSummary, ledgerPath string) ContextPackReport {
	progress := buildHumanProgressSummary(summary)
	status := "passed"
	if summary.ReviewPressure.Blocked > 0 || summary.Integration.Error != "" {
		status = "blocked"
	} else if summary.HeartbeatStatus != nil && summary.HeartbeatStatus.Status == "missed" ||
		summary.ReviewPressure.ReviewNeeded > 0 ||
		summary.ReviewPressure.Stale > 0 ||
		summary.Integration.Dirty {
		status = "warning"
	}
	currentPackageID := summary.PackageLaneGuard.CurrentPackageID
	if currentPackageID == "" {
		if row, ok := currentPackageLane(summary.PackageSummary); ok {
			currentPackageID = row.ID
		}
	}
	readFirst := []string{
		ledgerPath,
		filepath.Join(summary.ProjectRoot, defaultStateDir, "status.md"),
		filepath.Join(summary.ProjectRoot, defaultStateDir, "context.md"),
		filepath.Join(summary.ProjectRoot, "AGENTS.md"),
		filepath.Join(summary.ProjectRoot, "CLAUDE.md"),
	}
	if currentPackageID != "" {
		readFirst = append(readFirst, resolvePackageSpecPath(summary.ProjectRoot, currentPackageID, ""))
	}
	if summary.ProjectMap.Path != "" {
		readFirst = append(readFirst, summary.ProjectMap.Path)
	}
	if summary.ThreadMap.Path != "" {
		readFirst = append(readFirst, summary.ThreadMap.Path)
	}
	report := ContextPackReport{
		SchemaVersion: 1,
		Command:       "context",
		GeneratedAt:   nowISO(),
		Status:        status,
		EvidenceLabel: "local/static",
		Boundary:      "Context packs are local/static resume aids. They summarize ledger/status truth for the next Codex turn, but do not dispatch, merge, push, cleanup, deploy, or prove runtime behavior.",
		RepoPath:      summary.ProjectRoot,
		LedgerPath:    ledgerPath,
		CurrentLane:   progress.CurrentLane,
		DispatchMode:  summary.DispatchMode,
		Campaign:      summary.Campaign,
		CampaignPause: summary.CampaignPause,
		Counts: map[string]int{
			"active":         summary.ReviewPressure.Active,
			"pendingSetup":   summary.ReviewPressure.PendingSetup,
			"reviewNeeded":   summary.ReviewPressure.ReviewNeeded,
			"stale":          summary.ReviewPressure.Stale,
			"blocked":        summary.ReviewPressure.Blocked,
			"cleanupNeeded":  summary.ReviewPressure.CleanupNeeded,
			"availableSlots": summary.ReviewPressure.AvailableSlots,
			"tasks":          summary.JobSummary.Total,
			"packages":       summary.PackageSummary.Total,
		},
		ReadFirst:      uniqueStringsPreserveOrder(readFirst),
		CurrentWork:    append([]string(nil), progress.CurrentWork...),
		Completed:      append([]string(nil), progress.Completed...),
		Risks:          append([]string(nil), progress.Risks...),
		NextAction:     progress.NextStep,
		RestartPolicy:  "If a worker keeps patching around the same failure, violates the contract, accumulates noisy archaeology, or cannot produce clean verifier evidence, abandon that worker branch/worktree and restart from the package contract. Do not restart when the contract itself is wrong; revise the contract first.",
		ContractPolicy: "Before dispatching a maker, write or refresh the package contract: outcome, testable checklist, allowed/forbidden paths, gates, evidence boundaries, subjective rubric when UI/taste is involved, exit condition, blocked condition, and restart policy.",
		SubjectiveRubric: []string{
			"functionality: does the flow complete the user/operator job?",
			"legacy/parity: does it preserve the reference product behavior that still matters?",
			"clarity: are labels, states, and errors understandable?",
			"craft: does the UI feel coherent and non-janky?",
			"evidence: is the score backed by browser/device/runtime proof or clearly labeled proxy/local?",
		},
		ActionsTaken:        []string{"Read local observe/status truth and projected a compact resume context."},
		NextSuggestedAction: "Write this pack to .codex-orchestrator/context.md before long runs, context compaction, or handoff to a fresh session.",
	}
	if summary.DispatchRecommendation.Reason != "" {
		report.Risks = append(report.Risks, "dispatch: "+summary.DispatchRecommendation.Reason)
	}
	if summary.HeartbeatStatus != nil && summary.HeartbeatStatus.Status == "missed" {
		report.Risks = append(report.Risks, "missed heartbeat: "+summary.HeartbeatStatus.Note)
	}
	return report
}

func renderContextPackMarkdown(report ContextPackReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# codex-orchestrator context\n\n")
	fmt.Fprintf(&b, "- generatedAt: `%s`\n", report.GeneratedAt)
	fmt.Fprintf(&b, "- status: `%s`\n", report.Status)
	fmt.Fprintf(&b, "- evidenceLabel: `%s`\n", report.EvidenceLabel)
	fmt.Fprintf(&b, "- repoPath: `%s`\n", report.RepoPath)
	fmt.Fprintf(&b, "- ledgerPath: `%s`\n", report.LedgerPath)
	fmt.Fprintf(&b, "- currentLane: %s\n", report.CurrentLane)
	fmt.Fprintf(&b, "- dispatchMode: `%s`\n", report.DispatchMode)
	if report.Campaign != nil {
		fmt.Fprintf(&b, "- campaign: `%s` status=`%s` remainingPackages=`%d`\n", report.Campaign.ID, report.Campaign.Status, len(report.Campaign.RemainingPackages))
	}
	fmt.Fprintf(&b, "- campaignPauseAllowed: `%t`\n", report.CampaignPause.Allowed)
	fmt.Fprintf(&b, "- campaignPauseReason: %s\n", report.CampaignPause.Reason)
	fmt.Fprintf(&b, "- nextAction: %s\n", report.NextAction)
	fmt.Fprintf(&b, "- boundary: %s\n", report.Boundary)
	fmt.Fprintf(&b, "\n## Counts\n\n")
	for _, key := range []string{"active", "pendingSetup", "reviewNeeded", "stale", "blocked", "cleanupNeeded", "availableSlots", "tasks", "packages"} {
		if value, ok := report.Counts[key]; ok {
			fmt.Fprintf(&b, "- %s: `%d`\n", key, value)
		}
	}
	fmt.Fprintf(&b, "\n## Read First\n\n")
	for _, path := range report.ReadFirst {
		fmt.Fprintf(&b, "- `%s`\n", path)
	}
	if len(report.CurrentWork) > 0 {
		fmt.Fprintf(&b, "\n## Current Work\n\n")
		for _, line := range report.CurrentWork {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	if len(report.Completed) > 0 {
		fmt.Fprintf(&b, "\n## Recent Completed\n\n")
		for _, line := range report.Completed {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	if len(report.Risks) > 0 {
		fmt.Fprintf(&b, "\n## Risks / Boundaries\n\n")
		for _, line := range report.Risks {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	fmt.Fprintf(&b, "\n## Contract Policy\n\n%s\n", report.ContractPolicy)
	fmt.Fprintf(&b, "\n## Restart Policy\n\n%s\n", report.RestartPolicy)
	if len(report.SubjectiveRubric) > 0 {
		fmt.Fprintf(&b, "\n## Subjective Rubric\n\n")
		for _, line := range report.SubjectiveRubric {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	fmt.Fprintf(&b, "\n## Next\n\n%s\n", report.NextSuggestedAction)
	return b.String()
}

func defaultStatusReportPath(writeSummary string, writeHTML string) string {
	if strings.TrimSpace(writeSummary) != "" {
		return filepath.Join(filepath.Dir(expandPath(writeSummary)), "status.json")
	}
	if strings.TrimSpace(writeHTML) != "" {
		return filepath.Join(filepath.Dir(expandPath(writeHTML)), "status.json")
	}
	return ""
}

func cmdPreflight(args []string) error {
	fs := flag.NewFlagSet("preflight", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	jsonOut := fs.Bool("json", false, "print JSON")
	writeReport := fs.String("write-report", "", "write JSON report")
	writeSummary := fs.String("write-summary", "", "write Markdown summary")
	interval := fs.Duration("interval", 20*time.Minute, "expected App heartbeat interval")
	missedAfter := fs.Duration("missed-after", 45*time.Minute, "missed heartbeat threshold")
	staleAfter := fs.Duration("stale-after", 15*time.Minute, "stale task threshold")
	failOnWarning := fs.Bool("fail-on-warning", false, "return an error when preflight status is warning")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *interval < 0 {
		return errors.New("preflight --interval cannot be negative")
	}
	if *missedAfter < 0 {
		return errors.New("preflight --missed-after cannot be negative")
	}
	if *staleAfter < 0 {
		return errors.New("preflight --stale-after cannot be negative")
	}
	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	ledger, err := loadLedger(resolvedLedger)
	if err != nil {
		return err
	}
	summary, err := observeWithOptions(resolvedLedger, *staleAfter)
	if err != nil {
		return err
	}
	report := buildPreflightReportFromSummary(resolvedLedger, eventsPathForLedger(resolvedLedger), ledger, summary, *interval, *missedAfter)
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *writeSummary != "" {
		if err := writeText(*writeSummary, renderPreflightMarkdown(*report)); err != nil {
			return err
		}
	}
	if *jsonOut {
		return printJSON(report)
	}
	printPreflightReport(report)
	if *writeReport != "" {
		fmt.Printf("Preflight JSON: %s\n", *writeReport)
	}
	if *writeSummary != "" {
		fmt.Printf("Preflight summary: %s\n", *writeSummary)
	}
	if report.Status == "blocked" {
		return errors.New("preflight blocked")
	}
	if report.Status == "warning" && *failOnWarning {
		return errors.New("preflight warning")
	}
	return nil
}

func cmdHealth(args []string) error {
	fs := flag.NewFlagSet("health", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	jsonOut := fs.Bool("json", false, "print JSON")
	writeReport := fs.String("write-report", "", "write JSON health report")
	writeSummary := fs.String("write-summary", "", "write Markdown health summary")
	interval := fs.Duration("interval", 20*time.Minute, "expected App heartbeat interval")
	missedAfter := fs.Duration("missed-after", 45*time.Minute, "missed heartbeat threshold")
	staleAfter := fs.Duration("stale-after", 15*time.Minute, "stale task threshold")
	failOnWarning := fs.Bool("fail-on-warning", false, "return an error when health status is warning")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *interval < 0 {
		return errors.New("health --interval cannot be negative")
	}
	if *missedAfter < 0 {
		return errors.New("health --missed-after cannot be negative")
	}
	if *staleAfter < 0 {
		return errors.New("health --stale-after cannot be negative")
	}
	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	report, err := buildHealthReport(*repo, resolvedLedger, *staleAfter, *interval, *missedAfter)
	if err != nil {
		return err
	}
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *writeSummary != "" {
		if err := writeText(*writeSummary, renderHealthMarkdown(*report)); err != nil {
			return err
		}
	}
	if *jsonOut {
		return printJSON(report)
	}
	printHealthReport(report)
	if *writeReport != "" {
		fmt.Printf("Health JSON: %s\n", *writeReport)
	}
	if *writeSummary != "" {
		fmt.Printf("Health summary: %s\n", *writeSummary)
	}
	if report.Status == "blocked" {
		return errors.New("health blocked")
	}
	if report.Status == "warning" && *failOnWarning {
		return errors.New("health warning")
	}
	return nil
}

func buildHealthReport(repo string, ledgerPath string, staleAfter time.Duration, interval time.Duration, missedAfter time.Duration) (*HealthReport, error) {
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return nil, err
	}
	summary, err := observeWithOptions(ledgerPath, staleAfter)
	if err != nil {
		return nil, err
	}
	eventsPath := eventsPathForLedger(ledgerPath)
	preflight := buildPreflightReportFromSummary(ledgerPath, eventsPath, ledger, summary, interval, missedAfter)
	watchdog, err := inspectWatchdogStatus(repo, "")
	if err != nil {
		return nil, err
	}
	checks := []PreflightCheck{
		healthIntegrationCheck(summary),
		healthRuntimeQueueCheck(summary),
		healthDispatchCheck(summary),
		healthWrappedCheck("preflight", preflight.Status, preflight.Summary, preflight.NextSuggestedAction),
		healthWatchdogCheck(watchdog),
		healthSurfaceCheck("project-map", summary.ProjectMap.Status, summary.ProjectMap.RecommendedAction),
		healthSurfaceCheck("thread-map", summary.ThreadMap.Status, summary.ThreadMap.RecommendedAction),
		healthSurfaceCheck("concepts", summary.Concepts.Status, summary.Concepts.RecommendedAction),
		healthSurfaceCheck("inbox", summary.Inbox.Status, summary.Inbox.RecommendedAction),
		healthTrustRiskCheck(summary.TrustRisk),
	}
	status := aggregateCheckStatus(checks)
	report := &HealthReport{
		SchemaVersion:       1,
		Command:             "health",
		GeneratedAt:         nowISO(),
		Status:              status,
		EvidenceLabel:       "local/static",
		Boundary:            "Local/static health only. This command does not dispatch sessions, mutate ledgers, merge, push, deploy, or prove Codex App wake delivery.",
		RepoPath:            summary.ProjectRoot,
		LedgerPath:          ledgerPath,
		Summary:             healthSummary(status, checks),
		Checks:              checks,
		RecommendedActions:  healthRecommendedActions(checks, preflight, watchdog, summary),
		NextSuggestedAction: healthNextSuggestedAction(status, summary),
		Preflight:           preflight,
		Watchdog:            &watchdog,
		Dispatch:            summary.DispatchRecommendation,
		PackageLaneGuard:    summary.PackageLaneGuard,
		TrustRisk:           summary.TrustRisk,
	}
	return report, nil
}

func healthIntegrationCheck(summary ObserveSummary) PreflightCheck {
	check := PreflightCheck{Name: "integration", Status: "passed", EvidenceLabel: "local/static", Detail: "integration checkout is clean for business code"}
	if summary.Integration.Error != "" {
		check.Status = "blocked"
		check.Detail = "git status failed: " + summary.Integration.Error
		check.Action = "Fix the local git inspection failure before dispatching, merging, or pushing."
		return check
	}
	if summary.Integration.Dirty {
		check.Status = "warning"
		check.Detail = "integration checkout has uncommitted changes"
		if summary.Integration.StateDirOnly {
			check.Detail = "only " + defaultStateDir + "/ local orchestration state appears dirty"
			check.Action = "Do not treat state-dir-only changes as business code dirty; keep them local or classify them before committing."
		} else {
			check.Action = "Classify local changes before dispatching new workers or merging task branches."
		}
	}
	return check
}

func healthRuntimeQueueCheck(summary ObserveSummary) PreflightCheck {
	check := PreflightCheck{Name: "runtime-queue", Status: "passed", EvidenceLabel: "local/static", Detail: "no active, pending, review, blocked, stale, or cleanup-needed workers"}
	pressure := summary.ReviewPressure
	if pressure.Blocked > 0 {
		check.Status = "blocked"
		check.Detail = fmt.Sprintf("%d blocked worker(s) need attention", pressure.Blocked)
		check.Action = "Resolve or record the blocker before dispatching unrelated work."
		return check
	}
	if pressure.ReviewNeeded > 0 || pressure.CleanupNeeded > 0 || pressure.Stale > 0 {
		check.Status = "warning"
		check.Detail = fmt.Sprintf("review=%d cleanup=%d stale=%d", pressure.ReviewNeeded, pressure.CleanupNeeded, pressure.Stale)
		check.Action = "Review/merge/cleanup or inspect stale workers before starting more work."
		return check
	}
	if pressure.Active > 0 || pressure.PendingSetup > 0 {
		check.Status = "warning"
		check.Detail = fmt.Sprintf("active=%d pendingSetup=%d", pressure.Active, pressure.PendingSetup)
		check.Action = "Wait for current package workers or reconcile setup truth; do not fill spare slots with unrelated work."
	}
	return check
}

func healthDispatchCheck(summary ObserveSummary) PreflightCheck {
	check := PreflightCheck{Name: "dispatch", Status: "passed", EvidenceLabel: "local/static", Detail: summary.DispatchRecommendation.Reason}
	mode := normalizedDispatchMode(summary.DispatchMode)
	if mode == "drain" || mode == "paused" {
		check.Status = "warning"
		check.Detail = "run-mode=" + mode + "; dispatch should not continue even if capacity exists"
		check.Action = "Switch run-mode to active only when the user explicitly resumes unattended dispatch."
		return check
	}
	if summary.DispatchRecommendation.CapacityOnly {
		check.Status = "warning"
		check.Detail = summary.DispatchRecommendation.CapacityWarning
		check.Action = "Treat availableSlots as capacity only; dispatch only inside the current package lane or after package closeout."
		return check
	}
	if !summary.DispatchRecommendation.Recommended {
		check.Status = "warning"
		check.Action = summary.DispatchRecommendation.NextAction
	}
	return check
}

func healthWrappedCheck(name string, status string, detail string, action string) PreflightCheck {
	check := PreflightCheck{Name: name, Status: healthCheckStatus(status), EvidenceLabel: "local/static", Detail: detail}
	if check.Detail == "" {
		check.Detail = status
	}
	check.Action = action
	return check
}

func healthWatchdogCheck(report WatchdogStatusReport) PreflightCheck {
	check := PreflightCheck{Name: "watchdog", Status: "passed", EvidenceLabel: report.EvidenceLabel, Detail: "external watchdog local/static status has no immediate warning"}
	if !report.Installed {
		check.Status = "warning"
		check.Detail = "macOS external watchdog is not installed for this repository"
		check.Action = "For hands-off runs where missed wakeups matter, install or document an external watchdog; this remains local/static evidence."
		return check
	}
	if report.HeartbeatStatus != nil && report.HeartbeatStatus.Status == "missed" {
		check.Status = "warning"
		check.Detail = "watchdog heartbeat report indicates a missed App heartbeat gap"
		check.Action = "Report the missed gap as local/static evidence and keep the root cause blocked unless App/OS evidence exists."
		return check
	}
	if report.LastErrorExists {
		check.Status = "warning"
		check.Detail = "watchdog last-error log exists"
		check.Action = "Inspect " + report.LastErrorPath + "."
	}
	return check
}

func healthSurfaceCheck(name string, status string, action string) PreflightCheck {
	check := PreflightCheck{Name: name, Status: "passed", EvidenceLabel: "local/static", Detail: status}
	switch status {
	case "present", "ready", "passed":
		check.Status = "passed"
	case "missing", "warning", "unknown":
		check.Status = "warning"
		if action == "" {
			action = "Add or refresh this local/static coordination surface when long-running orchestration needs it."
		}
	case "blocked", "error":
		check.Status = "blocked"
	default:
		if status == "" {
			check.Status = "warning"
			check.Detail = "status unknown"
		}
	}
	check.Action = action
	return check
}

func healthTrustRiskCheck(report TrustRiskReport) PreflightCheck {
	check := PreflightCheck{Name: "trust-risk", Status: healthCheckStatus(report.Status), EvidenceLabel: firstNonEmpty(report.EvidenceLabel, "local/static"), Detail: report.Summary}
	if check.Detail == "" {
		check.Detail = report.Status
	}
	if len(report.RecommendedActions) > 0 {
		check.Action = report.RecommendedActions[0]
	}
	return check
}

func healthCheckStatus(status string) string {
	switch status {
	case "ready", "passed", "ok", "clean":
		return "passed"
	case "blocked", "failed", "error":
		return "blocked"
	case "warning", "missed", "unknown", "not-installed", "missing":
		return "warning"
	default:
		if status == "" {
			return "warning"
		}
		return status
	}
}

func aggregateCheckStatus(checks []PreflightCheck) string {
	status := "ready"
	for _, check := range checks {
		switch check.Status {
		case "blocked":
			return "blocked"
		case "warning", "unknown":
			status = "warning"
		}
	}
	return status
}

func healthSummary(status string, checks []PreflightCheck) string {
	counts := map[string]int{}
	for _, check := range checks {
		counts[check.Status]++
	}
	switch status {
	case "blocked":
		return fmt.Sprintf("blocked: %d blocked check(s), %d warning(s).", counts["blocked"], counts["warning"])
	case "warning":
		return fmt.Sprintf("warning: %d warning(s), no blocked checks.", counts["warning"])
	default:
		return "ready: local/static orchestrator health checks passed."
	}
}

func healthRecommendedActions(checks []PreflightCheck, preflight *PreflightReport, watchdog WatchdogStatusReport, summary ObserveSummary) []string {
	actions := []string{}
	for _, check := range checks {
		if check.Status != "passed" && check.Action != "" {
			actions = append(actions, check.Name+": "+check.Action)
		}
	}
	actions = append(actions, preflight.RecommendedActions...)
	actions = append(actions, watchdog.RecommendedActions...)
	if summary.DispatchRecommendation.NextAction != "" && !summary.DispatchRecommendation.Recommended {
		actions = append(actions, "dispatch: "+summary.DispatchRecommendation.NextAction)
	}
	return uniqueSortedStrings(actions)
}

func healthNextSuggestedAction(status string, summary ObserveSummary) string {
	switch status {
	case "blocked":
		return "Resolve blocked health checks before dispatching, merging, pushing, or leaving the orchestrator unattended."
	case "warning":
		return "Review warnings, then proceed only if the remaining risk is acceptable and evidence remains labeled local/static."
	default:
		if summary.DispatchRecommendation.Recommended {
			return "Health is locally ready; use package-scoped roadmap selection before dispatching new workers."
		}
		return "Health is locally ready; continue with observe/status and package-scoped orchestration."
	}
}

func renderHealthMarkdown(report HealthReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# codex-orchestrator health\n\n")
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
		for _, action := range report.RecommendedActions {
			fmt.Fprintf(&b, "- %s\n", action)
		}
	}
	fmt.Fprintf(&b, "\n## Next\n\n%s\n", report.NextSuggestedAction)
	return b.String()
}

func printHealthReport(report *HealthReport) {
	fmt.Printf("Health: %s (%s)\n", report.Status, report.Summary)
	fmt.Printf("Evidence: %s\n", report.EvidenceLabel)
	fmt.Printf("Boundary: %s\n", report.Boundary)
	fmt.Printf("Repo: %s\n", report.RepoPath)
	fmt.Printf("Ledger: %s\n", report.LedgerPath)
	for _, check := range report.Checks {
		fmt.Printf("- %s: %s - %s\n", check.Name, check.Status, check.Detail)
		if check.Action != "" {
			fmt.Printf("  action: %s\n", check.Action)
		}
	}
	if len(report.RecommendedActions) > 0 {
		fmt.Println("Recommended actions:")
		for _, action := range report.RecommendedActions {
			fmt.Printf("- %s\n", action)
		}
	}
	fmt.Printf("Next: %s\n", report.NextSuggestedAction)
}

func cmdWatchdog(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: codex-orchestrator watchdog status [--repo PATH] [--label-suffix SUFFIX] [--json]")
	}
	switch args[0] {
	case "status":
		return cmdWatchdogStatus(args[1:])
	case "help", "-h", "--help":
		fmt.Println("usage: codex-orchestrator watchdog status [--repo PATH] [--label-suffix SUFFIX] [--json]")
		return nil
	default:
		return fmt.Errorf("unknown watchdog subcommand: %s", args[0])
	}
}

func cmdWatchdogStatus(args []string) error {
	fs := flag.NewFlagSet("watchdog status", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path")
	labelSuffix := fs.String("label-suffix", "", "LaunchAgent label suffix")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report, err := inspectWatchdogStatus(*repo, *labelSuffix)
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(report)
	}
	printWatchdogStatus(report)
	return nil
}

func inspectWatchdogStatus(repo string, labelSuffix string) (WatchdogStatusReport, error) {
	repoAbs, err := filepath.Abs(expandPath(repo))
	if err != nil {
		return WatchdogStatusReport{}, err
	}
	repoAbs = filepath.Clean(repoAbs)
	suffix := strings.TrimSpace(labelSuffix)
	if suffix == "" {
		suffix = defaultWatchdogLabelSuffix(repoAbs)
	}
	label := "com.indiekitai.codex-orchestrator.watchdog." + suffix
	plistPath := watchdogPlistPath(label)
	installed := fileExists(plistPath)
	if !installed && labelSuffix == "" {
		if found, ok := findWatchdogPlistForRepo(repoAbs); ok {
			plistPath = found
			installed = true
			label = strings.TrimSuffix(filepath.Base(found), ".plist")
			suffix = strings.TrimPrefix(label, "com.indiekitai.codex-orchestrator.watchdog.")
		}
	}
	stateDir := filepath.Join(repoAbs, defaultStateDir)
	report := WatchdogStatusReport{
		EvidenceLabel:  "local/static",
		Repo:           repoAbs,
		Label:          label,
		LabelSuffix:    suffix,
		PlistPath:      plistPath,
		Installed:      installed,
		LoadedStatus:   "unknown",
		StateDir:       stateDir,
		ReportPath:     filepath.Join(stateDir, "watchdog-heartbeat-report.json"),
		SummaryPath:    filepath.Join(stateDir, "watchdog-heartbeat-summary.md"),
		StdoutLogPath:  filepath.Join(stateDir, "launchd-watchdog.out.log"),
		StderrLogPath:  filepath.Join(stateDir, "launchd-watchdog.err.log"),
		LastStdoutPath: filepath.Join(stateDir, "watchdog-last-stdout.json"),
		LastErrorPath:  filepath.Join(stateDir, "watchdog-last-error.log"),
	}
	report.ReportExists = fileExists(report.ReportPath)
	report.SummaryExists = fileExists(report.SummaryPath)
	report.StdoutLogExists = fileExists(report.StdoutLogPath)
	report.StderrLogExists = fileExists(report.StderrLogPath)
	report.LastStdoutExists = fileExists(report.LastStdoutPath)
	report.LastErrorExists = fileExists(report.LastErrorPath)
	if report.LastErrorExists {
		report.LastErrorSnippet = readSmallSnippet(report.LastErrorPath, 600)
	}
	if installed {
		report.LoadedStatus, report.LoadedDetail = inspectLaunchAgentLoadedFn(label)
	} else {
		report.LoadedStatus = "not-installed"
	}
	if report.ReportExists {
		if observedAt, heartbeatStatus, err := readWatchdogHeartbeatReport(report.ReportPath); err == nil {
			report.LastReportObservedAt = observedAt
			report.HeartbeatStatus = heartbeatStatus
		} else {
			report.RecommendedActions = append(report.RecommendedActions, "watchdog report exists but could not be parsed; rerun the one-shot watchdog or inspect the report JSON.")
		}
	}
	report.RecommendedActions = append(report.RecommendedActions, watchdogRecommendedActions(report)...)
	return report, nil
}

func watchdogRecommendedActions(report WatchdogStatusReport) []string {
	var actions []string
	if !report.Installed {
		actions = append(actions, "No macOS LaunchAgent plist was found for this repo; install with REPO="+shellQuote(report.Repo)+" ./scripts/install-macos-watchdog.sh if hands-off missed-wakeup alerts matter. This remains local/static evidence.")
	}
	if report.Installed && report.LoadedStatus != "loaded" {
		actions = append(actions, "LaunchAgent plist exists but is not confirmed loaded; inspect launchctl status or reinstall the watchdog.")
	}
	if !report.ReportExists {
		actions = append(actions, "No watchdog heartbeat report exists yet; wait for launchd or run scripts/macos-watchdog-run.sh once for local/static evidence.")
	}
	if report.HeartbeatStatus != nil && report.HeartbeatStatus.Status == "missed" {
		actions = append(actions, "Watchdog report says heartbeat may have been missed; surface this before normal review/dispatch work.")
	}
	if report.LastErrorExists && strings.TrimSpace(report.LastErrorSnippet) != "" {
		actions = append(actions, "Last watchdog error log is non-empty; inspect "+report.LastErrorPath+".")
	}
	if len(actions) == 0 {
		actions = append(actions, "Watchdog local/static status has no immediate warning; Codex App heartbeat remains the primary orchestrator wakeup.")
	}
	return actions
}

func printWatchdogStatus(report WatchdogStatusReport) {
	fmt.Printf("Watchdog evidence: %s\n", report.EvidenceLabel)
	fmt.Printf("Repo: %s\n", report.Repo)
	fmt.Printf("Label: %s\n", report.Label)
	fmt.Printf("Installed: %t plist=%s\n", report.Installed, report.PlistPath)
	fmt.Printf("Loaded: %s\n", report.LoadedStatus)
	if report.LoadedDetail != "" {
		fmt.Printf("Loaded detail: %s\n", report.LoadedDetail)
	}
	fmt.Printf("Report: %s exists=%t\n", report.ReportPath, report.ReportExists)
	fmt.Printf("Summary: %s exists=%t\n", report.SummaryPath, report.SummaryExists)
	fmt.Printf("Logs: stdout=%t stderr=%t lastStdout=%t lastError=%t\n",
		report.StdoutLogExists,
		report.StderrLogExists,
		report.LastStdoutExists,
		report.LastErrorExists,
	)
	if report.LastReportObservedAt != "" {
		fmt.Printf("Last report observedAt: %s\n", report.LastReportObservedAt)
	}
	if report.HeartbeatStatus != nil {
		fmt.Printf("Heartbeat status (%s): %s", report.HeartbeatStatus.EvidenceLabel, report.HeartbeatStatus.Status)
		if report.HeartbeatStatus.Gap != "" {
			fmt.Printf(" gap=%s", report.HeartbeatStatus.Gap)
		}
		if report.HeartbeatStatus.EstimatedMissedRuns > 0 {
			fmt.Printf(" estimatedMissedRuns=%d", report.HeartbeatStatus.EstimatedMissedRuns)
		}
		fmt.Println()
	}
	if report.LastErrorSnippet != "" {
		fmt.Printf("Last error snippet: %s\n", report.LastErrorSnippet)
	}
	if len(report.RecommendedActions) > 0 {
		fmt.Println("Recommended actions:")
		for _, action := range report.RecommendedActions {
			fmt.Printf("- %s\n", action)
		}
	}
}
