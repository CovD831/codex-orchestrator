package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
)

func cmdPack(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: codex-orchestrator pack merge-readiness|consultation|review|acceptance|status|spec|eval|reconcile")
	}
	switch args[0] {
	case "merge-readiness":
		return cmdPackMergeReadiness(args[1:])
	case "consultation":
		return cmdPackConsultation(args[1:])
	case "review":
		return cmdPackReview(args[1:])
	case "acceptance":
		return cmdPackAcceptance(args[1:])
	case "status":
		return cmdPackStatus(args[1:])
	case "spec":
		return cmdPackSpec(args[1:])
	case "eval":
		return cmdPackEval(args[1:])
	case "reconcile":
		return cmdPackReconcile(args[1:])
	case "help", "-h", "--help":
		fmt.Println("usage: codex-orchestrator pack merge-readiness|consultation|review|acceptance|status|spec|eval|reconcile [--package-id PKG] [--task-id TASK] [--repo PATH] [--ledger PATH] [--write-report PATH] [--json]")
		return nil
	default:
		return fmt.Errorf("unknown pack subcommand: %s", args[0])
	}
}

func cmdPackMergeReadiness(args []string) error {
	fs := flag.NewFlagSet("pack merge-readiness", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	taskID := fs.String("task-id", "", "task id to inspect")
	writeReport := fs.String("write-report", "", "write merge-readiness report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *taskID == "" {
		return errors.New("pack merge-readiness requires --task-id")
	}
	resolvedRepo := expandPath(*repo)
	if resolvedRepo == "" {
		resolvedRepo = "."
	}
	resolvedLedger := resolveDefaultLedgerPath(resolvedRepo, *ledgerPath, flagProvided(fs, "ledger"))
	report, err := buildMergeReadinessPack(resolvedRepo, resolvedLedger, *taskID)
	if err != nil {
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
	fmt.Printf("Wrote merge-readiness pack: %s\n", *writeReport)
	return nil
}

func cmdPackConsultation(args []string) error {
	fs := flag.NewFlagSet("pack consultation", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	taskID := fs.String("task-id", "", "task id to inspect")
	writeReport := fs.String("write-report", "", "write consultation request report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *taskID == "" {
		return errors.New("pack consultation requires --task-id")
	}
	resolvedRepo := expandPath(*repo)
	if resolvedRepo == "" {
		resolvedRepo = "."
	}
	resolvedLedger := resolveDefaultLedgerPath(resolvedRepo, *ledgerPath, flagProvided(fs, "ledger"))
	report, err := buildConsultationRequestPack(resolvedRepo, resolvedLedger, *taskID)
	if err != nil {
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
	fmt.Printf("Wrote consultation request pack: %s\n", *writeReport)
	return nil
}

func cmdPackReview(args []string) error {
	fs := flag.NewFlagSet("pack review", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	packageID := fs.String("package-id", "", "feature package id")
	outputDir := fs.String("output", "", "write portable review pack directory")
	writeReport := fs.String("write-report", "", "write review pack JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	var taskIDs stringList
	fs.Var(&taskIDs, "task-id", "task id to include; repeatable")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packageID == "" {
		return errors.New("pack review requires --package-id")
	}
	resolvedRepo := expandPath(*repo)
	if resolvedRepo == "" {
		resolvedRepo = "."
	}
	resolvedLedger := resolveDefaultLedgerPath(resolvedRepo, *ledgerPath, flagProvided(fs, "ledger"))
	selectedTaskIDs, err := selectPackageTaskIDs(resolvedLedger, *packageID, taskIDs)
	if err != nil {
		return err
	}
	report, err := buildReviewPack(resolvedRepo, resolvedLedger, *packageID, selectedTaskIDs, *outputDir)
	if err != nil {
		return err
	}
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut || (*writeReport == "" && *outputDir == "") {
		return printJSON(report)
	}
	if *outputDir != "" {
		fmt.Printf("Wrote review pack: %s\n", report.OutputDir)
	}
	if *writeReport != "" {
		fmt.Printf("Wrote review pack report: %s\n", *writeReport)
	}
	return nil
}

func cmdPackAcceptance(args []string) error {
	fs := flag.NewFlagSet("pack acceptance", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	packageID := fs.String("package-id", "", "feature package id")
	writeReport := fs.String("write-report", "", "write package acceptance report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	var taskIDs stringList
	fs.Var(&taskIDs, "task-id", "task id to include; repeatable. Defaults to all tasks in --package-id")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packageID == "" {
		return errors.New("pack acceptance requires --package-id")
	}
	resolvedRepo := expandPath(*repo)
	if resolvedRepo == "" {
		resolvedRepo = "."
	}
	resolvedLedger := resolveDefaultLedgerPath(resolvedRepo, *ledgerPath, flagProvided(fs, "ledger"))
	selectedTaskIDs, err := selectPackageTaskIDs(resolvedLedger, *packageID, taskIDs)
	if err != nil {
		return err
	}
	report, err := buildPackageAcceptanceReport(resolvedRepo, resolvedLedger, *packageID, selectedTaskIDs)
	if err != nil {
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
	fmt.Printf("Wrote package acceptance report: %s\n", *writeReport)
	return nil
}

func cmdPackStatus(args []string) error {
	fs := flag.NewFlagSet("pack status", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	packageID := fs.String("package-id", "", "feature package id")
	writeReport := fs.String("write-report", "", "write package closeout status JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	var taskIDs stringList
	fs.Var(&taskIDs, "task-id", "task id to include; repeatable. Defaults to all tasks in --package-id")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packageID == "" {
		return errors.New("pack status requires --package-id")
	}
	resolvedRepo := expandPath(*repo)
	if resolvedRepo == "" {
		resolvedRepo = "."
	}
	resolvedLedger := resolveDefaultLedgerPath(resolvedRepo, *ledgerPath, flagProvided(fs, "ledger"))
	selectedTaskIDs, err := selectPackageTaskIDs(resolvedLedger, *packageID, taskIDs)
	if err != nil {
		return err
	}
	report, err := buildPackageCloseoutReport(resolvedRepo, resolvedLedger, *packageID, selectedTaskIDs)
	if err != nil {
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
	fmt.Printf("Wrote package closeout status: %s\n", *writeReport)
	return nil
}

func cmdPackSpec(args []string) error {
	fs := flag.NewFlagSet("pack spec", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	packageID := fs.String("package-id", "", "feature package id")
	specPath := fs.String("spec", "", "existing package spec path to inspect")
	writeTemplate := fs.String("write-template", "", "write a package spec Markdown template")
	writeReport := fs.String("write-report", "", "write package spec report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packageID == "" {
		return errors.New("pack spec requires --package-id")
	}
	resolvedRepo := expandPath(*repo)
	if resolvedRepo == "" {
		resolvedRepo = "."
	}
	resolvedLedger := resolveDefaultLedgerPath(resolvedRepo, *ledgerPath, flagProvided(fs, "ledger"))
	resolvedSpec := resolvePackageSpecPath(resolvedRepo, *packageID, *specPath)
	report, err := buildPackageSpecReport(resolvedRepo, resolvedLedger, *packageID, resolvedSpec)
	if err != nil {
		return err
	}
	if *writeTemplate != "" {
		if err := writeText(*writeTemplate, report.Template); err != nil {
			return err
		}
		writeAction := "Wrote package spec template to " + *writeTemplate
		if expandPath(*writeTemplate) == resolvedSpec {
			report, err = buildPackageSpecReport(resolvedRepo, resolvedLedger, *packageID, resolvedSpec)
			if err != nil {
				return err
			}
		}
		report.ActionsTaken = append(report.ActionsTaken, writeAction)
	}
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut || (*writeReport == "" && *writeTemplate == "") {
		return printJSON(report)
	}
	if *writeTemplate != "" {
		fmt.Printf("Wrote package spec template: %s\n", *writeTemplate)
	}
	if *writeReport != "" {
		fmt.Printf("Wrote package spec report: %s\n", *writeReport)
	}
	return nil
}

func cmdPackEval(args []string) error {
	fs := flag.NewFlagSet("pack eval", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	packageID := fs.String("package-id", "", "feature package id")
	writeReport := fs.String("write-report", "", "write package evaluation matrix JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	var taskIDs stringList
	fs.Var(&taskIDs, "task-id", "task id to include; repeatable. Defaults to all tasks in --package-id")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packageID == "" {
		return errors.New("pack eval requires --package-id")
	}
	resolvedRepo := expandPath(*repo)
	if resolvedRepo == "" {
		resolvedRepo = "."
	}
	resolvedLedger := resolveDefaultLedgerPath(resolvedRepo, *ledgerPath, flagProvided(fs, "ledger"))
	selectedTaskIDs, err := selectPackageTaskIDs(resolvedLedger, *packageID, taskIDs)
	if err != nil {
		return err
	}
	report, err := buildPackageEvaluationReport(resolvedRepo, resolvedLedger, *packageID, selectedTaskIDs)
	if err != nil {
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
	fmt.Printf("Wrote package evaluation matrix: %s\n", *writeReport)
	return nil
}

func cmdPackReconcile(args []string) error {
	fs := flag.NewFlagSet("pack reconcile", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	packageID := fs.String("package-id", "", "feature package id")
	specPath := fs.String("spec", "", "existing package spec path to inspect")
	writeReport := fs.String("write-report", "", "write package reconcile report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	var taskIDs stringList
	fs.Var(&taskIDs, "task-id", "task id to include; repeatable. Defaults to all tasks in --package-id")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packageID == "" {
		return errors.New("pack reconcile requires --package-id")
	}
	resolvedRepo := expandPath(*repo)
	if resolvedRepo == "" {
		resolvedRepo = "."
	}
	resolvedLedger := resolveDefaultLedgerPath(resolvedRepo, *ledgerPath, flagProvided(fs, "ledger"))
	selectedTaskIDs, err := selectPackageTaskIDs(resolvedLedger, *packageID, taskIDs)
	if err != nil {
		return err
	}
	report, err := buildPackageReconcileReport(resolvedRepo, resolvedLedger, *packageID, selectedTaskIDs, resolvePackageSpecPath(resolvedRepo, *packageID, *specPath))
	if err != nil {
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
	fmt.Printf("Wrote package reconcile report: %s\n", *writeReport)
	return nil
}

func cmdReview(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: codex-orchestrator review run|import|policy")
	}
	switch args[0] {
	case "run":
		return cmdReviewRun(args[1:])
	case "import":
		return cmdReviewImport(args[1:])
	case "policy":
		return cmdReviewPolicy(args[1:])
	case "help", "-h", "--help":
		fmt.Println("usage: codex-orchestrator review run|import|policy")
		return nil
	default:
		return fmt.Errorf("unknown review subcommand: %s", args[0])
	}
}

func cmdReviewRun(args []string) error {
	fs := flag.NewFlagSet("review run", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	packageID := fs.String("package-id", "", "feature package id")
	reviewer := fs.String("reviewer", "", "reviewer runner: pi or claude")
	packDir := fs.String("pack", "", "review pack directory")
	writeReport := fs.String("write-report", "", "write external review report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	dryRun := fs.Bool("dry-run", false, "print planned runner command without invoking reviewer")
	timeoutMinutes := fs.Int("timeout-minutes", 20, "reviewer runner timeout in minutes")
	timeoutSeconds := fs.Int("timeout-seconds", 0, "reviewer runner timeout in seconds; overrides --timeout-minutes when set")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packageID == "" {
		return errors.New("review run requires --package-id")
	}
	if *reviewer == "" {
		return errors.New("review run requires --reviewer")
	}
	if *packDir == "" {
		return errors.New("review run requires --pack")
	}
	resolvedRepo := expandPath(*repo)
	if resolvedRepo == "" {
		resolvedRepo = "."
	}
	resolvedLedger := resolveDefaultLedgerPath(resolvedRepo, *ledgerPath, flagProvided(fs, "ledger"))
	report, err := runExternalReview(resolvedRepo, resolvedLedger, *packageID, *reviewer, *packDir, *timeoutMinutes, *timeoutSeconds, *dryRun)
	if err != nil {
		return err
	}
	if *writeReport != "" {
		report.ReportPath = *writeReport
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if report.OutputPath != "" && !*dryRun {
		if err := writeText(report.OutputPath, report.RunnerOutput); err != nil {
			return err
		}
	}
	if !*dryRun && (report.Status != "blocked" || externalReviewTimeoutBlocked(report)) {
		if err := recordExternalReviewRun(resolvedLedger, report); err != nil {
			return err
		}
	}
	if *jsonOut || *writeReport == "" {
		return printJSON(report)
	}
	fmt.Printf("Wrote external review report: %s\n", *writeReport)
	return nil
}

func cmdReviewImport(args []string) error {
	fs := flag.NewFlagSet("review import", flag.ExitOnError)
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	packageID := fs.String("package-id", "", "feature package id")
	reviewer := fs.String("reviewer", "", "reviewer name")
	filePath := fs.String("file", "", "review markdown/text file")
	status := fs.String("status", "passed", "review status: passed, failed, or blocked")
	p0 := fs.Int("p0", 0, "number of open P0 findings reported by the reviewer")
	p1 := fs.Int("p1", 0, "number of open P1 findings reported by the reviewer")
	p2 := fs.Int("p2", 0, "number of open P2 findings reported by the reviewer")
	p3 := fs.Int("p3", 0, "number of open P3 findings reported by the reviewer")
	otherFindings := fs.Int("other-findings", 0, "number of other open findings reported by the reviewer")
	jsonOut := fs.Bool("json", false, "print JSON report")
	var taskIDs stringList
	fs.Var(&taskIDs, "task-id", "task id covered by the review; repeatable")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *packageID == "" {
		return errors.New("review import requires --package-id")
	}
	if *reviewer == "" {
		return errors.New("review import requires --reviewer")
	}
	if *filePath == "" {
		return errors.New("review import requires --file")
	}
	if !containsString([]string{"passed", "failed", "blocked"}, *status) {
		return errors.New("review import --status must be passed, failed, or blocked")
	}
	findingCounts := ReviewFindingCounts{
		P0:    *p0,
		P1:    *p1,
		P2:    *p2,
		P3:    *p3,
		Other: *otherFindings,
	}
	if err := validateReviewFindingCounts(findingCounts); err != nil {
		return err
	}
	data, err := os.ReadFile(expandPath(*filePath))
	if err != nil {
		return err
	}
	report := ExternalReviewReport{
		SchemaVersion: 1,
		Command:       "review import",
		GeneratedAt:   nowISO(),
		Status:        *status,
		EvidenceLabel: "proxy/advisory",
		Boundary:      externalReviewBoundary(),
		PackageID:     *packageID,
		TaskIDs:       append([]string(nil), taskIDs...),
		Reviewer:      *reviewer,
		OutputPath:    expandPath(*filePath),
		RunnerOutput:  strings.TrimSpace(string(data)),
		FindingCounts: findingCounts,
		Evidence: normalizedEvidence(map[string][]string{
			"proxy": {"Imported external reviewer output from " + *filePath},
			"local": {"Review import updated only the local ledger/routine-run record."},
		}),
		ActionsTaken:        []string{"Imported external review text as proxy/advisory evidence"},
		NextSuggestedAction: "Have the Codex App orchestrator compare reviewer findings with the package acceptance report before deciding fix/accept/block.",
		AuthorizationMatrix: externalReviewAuthorizationMatrix(),
	}
	if *status == "blocked" {
		report.NeedsHuman = true
		report.BlockedReason = "external reviewer reported blocked"
		report.ResidualRisks = []string{"External reviewer did not produce a clean pass; orchestrator must inspect findings before merge."}
	}
	if reviewFindingsHasBlocking(findingCounts) {
		report.NeedsHuman = true
		report.ResidualRisks = append(report.ResidualRisks, "External reviewer reported open P0/P1 findings; package acceptance must not treat this as a clean pass until fixed or explicitly waived.")
		report.Evidence["blocked"] = append(report.Evidence["blocked"], reviewFindingSummary(findingCounts))
	} else if reviewFindingTotal(findingCounts) > 0 {
		report.ResidualRisks = append(report.ResidualRisks, "External reviewer reported non-blocking findings that need tracking through package closeout.")
		report.Evidence["local"] = append(report.Evidence["local"], reviewFindingSummary(findingCounts))
	}
	if err := recordExternalReviewRun(*ledgerPath, report); err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(report)
	}
	fmt.Printf("Imported external review: package=%s reviewer=%s status=%s\n", *packageID, *reviewer, *status)
	return nil
}

func cmdReviewPolicy(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: codex-orchestrator review policy show|check")
	}
	switch args[0] {
	case "show":
		return cmdReviewPolicyShow(args[1:])
	case "check":
		return cmdReviewPolicyCheck(args[1:])
	case "help", "-h", "--help":
		fmt.Println("usage: codex-orchestrator review policy show|check")
		return nil
	default:
		return fmt.Errorf("unknown review policy subcommand: %s", args[0])
	}
}

func cmdReviewPolicyShow(args []string) error {
	fs := flag.NewFlagSet("review policy show", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path")
	configPath := fs.String("config", "", "review policy config path")
	writeReport := fs.String("write-report", "", "write review policy report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := runReviewPolicy(expandPath(*repo), *configPath, "", "", 0)
	report.Command = "review policy show"
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut || *writeReport == "" {
		return printJSON(report)
	}
	fmt.Printf("Wrote review policy report: %s\n", *writeReport)
	return nil
}

func cmdReviewPolicyCheck(args []string) error {
	fs := flag.NewFlagSet("review policy check", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path")
	configPath := fs.String("config", "", "review policy config path")
	packageID := fs.String("package-id", "", "feature package id")
	risk := fs.String("risk", "medium", "package risk: low, medium, or high")
	taskCount := fs.Int("task-count", 0, "number of tasks in the feature package")
	writeReport := fs.String("write-report", "", "write review policy report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := runReviewPolicy(expandPath(*repo), *configPath, *packageID, *risk, *taskCount)
	report.Command = "review policy check"
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut || *writeReport == "" {
		return printJSON(report)
	}
	fmt.Printf("Wrote review policy report: %s\n", *writeReport)
	return nil
}
