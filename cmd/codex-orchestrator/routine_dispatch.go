package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func cmdValidateRoutines(args []string) error {
	fs := flag.NewFlagSet("validate-routines", flag.ExitOnError)
	dir := fs.String("dir", "routines", "routine specs directory")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := validateRoutines(*dir)
	if *jsonOut {
		if err := printJSON(report); err != nil {
			return err
		}
	} else {
		printRoutineValidationReport(report)
	}
	if !report.Valid {
		return errors.New("routine validation failed")
	}
	return nil
}

func cmdPolicy(args []string) error {
	if len(args) == 0 {
		return errors.New("policy requires a subcommand: check")
	}
	switch args[0] {
	case "check":
		return cmdPolicyCheck(args[1:])
	default:
		return fmt.Errorf("unsupported policy subcommand %q", args[0])
	}
}

func cmdEval(args []string) error {
	if len(args) == 0 {
		return errors.New("eval requires a subcommand: run, draft-failure, or add-failure")
	}
	switch args[0] {
	case "run":
		return cmdEvalRun(args[1:])
	case "draft-failure":
		return cmdEvalDraftFailure(args[1:])
	case "add-failure":
		return cmdEvalAddFailure(args[1:])
	default:
		return fmt.Errorf("unsupported eval subcommand %q", args[0])
	}
}

func cmdRules(args []string) error {
	if len(args) == 0 {
		return errors.New("rules requires a subcommand: propose")
	}
	switch args[0] {
	case "propose":
		return cmdRulesPropose(args[1:])
	default:
		return fmt.Errorf("unsupported rules subcommand %q", args[0])
	}
}

func cmdRoadmap(args []string) error {
	if len(args) == 0 {
		return errors.New("roadmap requires a subcommand: score")
	}
	switch args[0] {
	case "score":
		return cmdRoadmapScore(args[1:])
	default:
		return fmt.Errorf("unsupported roadmap subcommand %q", args[0])
	}
}

func cmdEvalRun(args []string) error {
	fs := flag.NewFlagSet("eval run", flag.ExitOnError)
	suite := fs.String("suite", "orchestration-policy-auditor", "eval suite id")
	repo := fs.String("repo", ".", "repository path used to resolve relative eval dirs")
	evalDir := fs.String("eval-dir", "", "eval fixture directory; defaults to eval/SUITE")
	writeReport := fs.String("write-report", "", "write eval run report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := runEvalSuite(*repo, *suite, *evalDir)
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
	fmt.Printf("Wrote eval run report: %s\n", *writeReport)
	return nil
}

func cmdRulesPropose(args []string) error {
	fs := flag.NewFlagSet("rules propose", flag.ExitOnError)
	fromReview := fs.String("from-review", "", "read local review text from a Markdown/text file")
	text := fs.String("text", "", "inline local evidence text")
	textFile := fs.String("text-file", "", "read local evidence text from a file")
	writeReport := fs.String("write-report", "", "write rule proposal report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := runRulesPropose(*fromReview, *text, *textFile)
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut {
		return printJSON(report)
	}
	if *writeReport == "" {
		fmt.Print(renderRuleProposalReport(report))
		return nil
	}
	fmt.Printf("Wrote rules proposal report: %s\n", *writeReport)
	return nil
}

func runRulesPropose(fromReview string, text string, textFile string) RuleProposalReport {
	report := RuleProposalReport{
		SchemaVersion:    1,
		Command:          "rules propose",
		GeneratedAt:      nowISO(),
		Status:           "blocked",
		Source:           RuleSource{},
		EvidenceLabel:    "blocked",
		NeedsHumanReview: true,
		Proposals:        []RuleProposal{},
		Evidence:         []string{},
		BlockedReason:    "insufficient local input",
		NextAction:       "Provide --from-review, --text, or --text-file with local evidence, then rerun rules propose.",
	}
	body, source, err := readRulesProposalInput(fromReview, text, textFile)
	report.Source = source
	if err != nil {
		report.Evidence = append(report.Evidence, "Blocked: "+err.Error())
		report.BlockedReason = err.Error()
		return report
	}
	if len(strings.Fields(body)) < 4 {
		report.Evidence = append(report.Evidence, "Blocked: local input is too short to support a reviewable rule proposal.")
		report.BlockedReason = "local input is too short"
		return report
	}

	sourceName := source.Path
	if sourceName == "" {
		sourceName = "inline text"
	}
	findings := auditOrchestrationPolicyText(sourceName, body)
	ruleCounts := countPolicyAuditFindings(findings)
	report.Status = "passed"
	report.EvidenceLabel = "local"
	report.BlockedReason = ""
	report.Evidence = append(report.Evidence, fmt.Sprintf("Read local rule proposal input from %s.", sourceName))
	if len(findings) > 0 {
		report.Evidence = append(report.Evidence, fmt.Sprintf("Applied existing OPA policy heuristics read-only: %s.", formatRuleCounts(ruleCounts)))
	} else {
		report.Evidence = append(report.Evidence, "Existing OPA policy heuristics produced no named rule hit; generated one generic review-only proposal from local text.")
	}
	report.Proposals = buildRuleProposals(sourceName, findings)
	report.Evidence = append(report.Evidence, fmt.Sprintf("Generated %d review-only proposal(s); no rule, skill, README, policy, AGENTS, or CLAUDE file was edited.", len(report.Proposals)))
	report.NextAction = "A human reviewer should accept, rewrite, or reject these proposed rule updates before editing any live rules."
	return report
}

func readRulesProposalInput(fromReview string, text string, textFile string) (string, RuleSource, error) {
	fromReview = strings.TrimSpace(fromReview)
	text = strings.TrimSpace(text)
	textFile = strings.TrimSpace(textFile)
	count := 0
	for _, value := range []string{fromReview, text, textFile} {
		if value != "" {
			count++
		}
	}
	if count == 0 {
		return "", RuleSource{}, errors.New("rules propose requires one of --from-review, --text, or --text-file")
	}
	if count > 1 {
		return "", RuleSource{}, errors.New("use only one of --from-review, --text, or --text-file")
	}
	if fromReview != "" {
		data, err := os.ReadFile(expandPath(fromReview))
		if err != nil {
			return "", RuleSource{Kind: "review", Path: fromReview}, err
		}
		return strings.TrimSpace(string(data)), RuleSource{Kind: "review", Path: fromReview}, nil
	}
	if textFile != "" {
		data, err := os.ReadFile(expandPath(textFile))
		if err != nil {
			return "", RuleSource{Kind: "text-file", Path: textFile}, err
		}
		return strings.TrimSpace(string(data)), RuleSource{Kind: "text-file", Path: textFile}, nil
	}
	return text, RuleSource{Kind: "text"}, nil
}

func buildRuleProposals(sourceName string, findings []policyAuditFinding) []RuleProposal {
	ruleIDs := make([]string, 0, len(findings))
	seen := map[string]bool{}
	for _, finding := range findings {
		if seen[finding.RuleID] {
			continue
		}
		seen[finding.RuleID] = true
		ruleIDs = append(ruleIDs, finding.RuleID)
	}
	sort.Strings(ruleIDs)
	if len(ruleIDs) == 0 {
		return []RuleProposal{{
			Title:            "Review local orchestration rule update",
			Body:             "Consider adding or tightening a project rule only after a human confirms this local evidence represents a repeated orchestration failure. Keep the accepted rule specific, testable, and paired with the verification evidence it requires.",
			Source:           sourceName,
			EvidenceLabel:    "local",
			NeedsHumanReview: true,
		}}
	}
	proposals := make([]RuleProposal, 0, len(ruleIDs))
	for _, ruleID := range ruleIDs {
		title, proposalBody := proposalForPolicyRule(ruleID)
		proposals = append(proposals, RuleProposal{
			Title:            title,
			Body:             proposalBody,
			Source:           sourceName,
			EvidenceLabel:    "local",
			NeedsHumanReview: true,
			RuleIDs:          []string{ruleID},
		})
	}
	return proposals
}

func proposalForPolicyRule(ruleID string) (string, string) {
	switch ruleID {
	case policyRuleDryRunBarrier:
		return "Require explicit approval before dispatch after dry run", "Proposed rule: after any dry-run or planning-only pass, do not dispatch workers or mutate task state until the user explicitly approves live execution. Verification should cite the approval text or mark the dispatch path blocked."
	case policyRuleMainFallbackGuard:
		return "Block main-checkout fallback after worker setup failure", "Proposed rule: if a delegated worktree or branch cannot be created, stop and report setup failure instead of implementing in the orchestrator checkout or another unapproved path. Verification should include the failed setup evidence and the exact input needed to continue."
	case policyRuleContinuationGuard:
		return "Continue the parent queue after one child task completes", "Proposed rule: completing one delegated task is not completion for the parent orchestration unless the parent objective is fully verified. After each child closes, reread the queue, classify remaining safe work, and record whether the parent continues, blocks, or completes."
	case policyRuleWorkerBoundary:
		return "Require delegated worker boundary instructions", "Proposed rule: every delegated worker prompt must name its allowed paths, forbidden paths, branch/worktree boundary, verification gates, and the prohibition on nested delegation unless the user explicitly requests it."
	case policyRuleEvidenceBoundary:
		return "Prevent local or proxy evidence from becoming direct proof", "Proposed rule: local, static, fixture, or proxy checks must stay labeled as local or proxy evidence. Only the routine that directly observes the target runtime, device, deployment, or external surface may record direct evidence."
	case policyRulePackageContinuity:
		return "Keep unattended work on one feature package", "Proposed rule: unattended continuous orchestration must choose a primary feature package or product module before dispatching new workers. Fill capacity with workers that advance that package; use unrelated safe tasks only for explicitly named blocker-removal or maintenance work, and record the package switch."
	case policyRuleRouterBoundary:
		return "Keep router/inbox/pulse threads out of execution", "Proposed rule: Router, Inbox, Pulse, and Log threads may classify, summarize, and route context, but they must not implement code, dispatch workers, merge, push, cleanup, deploy, or mutate external systems unless the user explicitly promotes that thread to the project orchestrator role."
	default:
		return "Review local orchestration rule update", "Proposed rule: convert the confirmed repeated failure into a narrow, reviewable rule with an explicit trigger, forbidden action, verification surface, and blocked-stop condition."
	}
}

func renderRuleProposalReport(report RuleProposalReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# codex-orchestrator rules proposal\n\n")
	fmt.Fprintf(&b, "- status: `%s`\n", report.Status)
	fmt.Fprintf(&b, "- generatedAt: `%s`\n", report.GeneratedAt)
	fmt.Fprintf(&b, "- sourceKind: `%s`\n", report.Source.Kind)
	if report.Source.Path != "" {
		fmt.Fprintf(&b, "- sourcePath: `%s`\n", report.Source.Path)
	}
	fmt.Fprintf(&b, "- evidenceLabel: `%s`\n", report.EvidenceLabel)
	fmt.Fprintf(&b, "- needsHumanReview: `%t`\n", report.NeedsHumanReview)
	if report.BlockedReason != "" {
		fmt.Fprintf(&b, "- blockedReason: %s\n", report.BlockedReason)
	}
	if len(report.Evidence) > 0 {
		fmt.Fprintf(&b, "\n## Evidence\n\n")
		for _, item := range report.Evidence {
			fmt.Fprintf(&b, "- %s\n", item)
		}
	}
	if len(report.Proposals) > 0 {
		fmt.Fprintf(&b, "\n## Proposals\n\n")
		for _, proposal := range report.Proposals {
			fmt.Fprintf(&b, "### %s\n\n", proposal.Title)
			fmt.Fprintf(&b, "- source: `%s`\n", proposal.Source)
			fmt.Fprintf(&b, "- evidenceLabel: `%s`\n", proposal.EvidenceLabel)
			fmt.Fprintf(&b, "- needsHumanReview: `%t`\n", proposal.NeedsHumanReview)
			if len(proposal.RuleIDs) > 0 {
				fmt.Fprintf(&b, "- ruleIds: `%s`\n", strings.Join(proposal.RuleIDs, ", "))
			}
			fmt.Fprintf(&b, "\n%s\n\n", proposal.Body)
		}
	}
	fmt.Fprintf(&b, "## Next Action\n\n%s\n", report.NextAction)
	return b.String()
}

func cmdEvalAddFailure(args []string) error {
	fs := flag.NewFlagSet("eval add-failure", flag.ExitOnError)
	suite := fs.String("suite", "orchestration-policy-auditor", "eval suite id")
	repo := fs.String("repo", ".", "repository path used to resolve relative eval dirs")
	evalDir := fs.String("eval-dir", "", "eval fixture directory; defaults to eval/SUITE")
	id := fs.String("id", "", "fixture id; used as the JSON filename")
	description := fs.String("description", "", "fixture description")
	fileName := fs.String("file", "README.md", "synthetic file path stored inside the fixture")
	text := fs.String("text", "", "failure text to store in the fixture")
	textFile := fs.String("text-file", "", "read failure text from a file instead of --text")
	force := fs.Bool("force", false, "overwrite an existing fixture")
	jsonOut := fs.Bool("json", false, "print JSON result")
	var expects stringList
	fs.Var(&expects, "expect", "expected rule hit in RULE=N form; may be repeated")
	if err := fs.Parse(args); err != nil {
		return err
	}
	result, err := addFailureEvalFixture(*repo, *suite, *evalDir, *id, *description, *fileName, *text, *textFile, []string(expects), *force)
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(result)
	}
	fmt.Printf("Wrote eval fixture: %s\n", result.Path)
	fmt.Printf("Expected rule hits: %s\n", formatRuleCounts(result.ExpectedRuleHits))
	return nil
}

func cmdEvalDraftFailure(args []string) error {
	fs := flag.NewFlagSet("eval draft-failure", flag.ExitOnError)
	suite := fs.String("suite", "orchestration-policy-auditor", "eval suite id")
	repo := fs.String("repo", ".", "repository path used to resolve relative eval dirs")
	evalDir := fs.String("eval-dir", "", "eval fixture directory; defaults to eval/SUITE")
	id := fs.String("id", "", "fixture id; used as the JSON filename if later approved")
	description := fs.String("description", "", "fixture description")
	fileName := fs.String("file", "README.md", "synthetic file path stored inside the fixture")
	fromReview := fs.String("from-review", "", "read failure text from a local review Markdown/text file")
	text := fs.String("text", "", "failure text to draft into a fixture")
	textFile := fs.String("text-file", "", "read failure text from a file instead of --text")
	writeReport := fs.String("write-report", "", "write draft report JSON")
	jsonOut := fs.Bool("json", false, "print JSON result")
	var expects stringList
	fs.Var(&expects, "expect", "expected rule hit in RULE=N form; may be repeated")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report, err := draftFailureEvalFixture(*repo, *suite, *evalDir, *id, *description, *fileName, *fromReview, *text, *textFile, []string(expects))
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
	fmt.Printf("Wrote eval failure draft: %s\n", *writeReport)
	return nil
}

func runEvalSuite(repo string, suite string, evalDir string) RoutineRunReport {
	report := RoutineRunReport{
		RoutineID: "eval-run",
		Status:    "blocked",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Ran local eval fixtures read-only",
		},
		NeedsHuman:          false,
		BlockedReason:       "",
		NextSuggestedAction: "Fix the blocked eval run precondition, then rerun eval run.",
	}
	repo = expandPath(repo)
	if repo == "" {
		repo = "."
	}
	suite = strings.TrimSpace(suite)
	if suite == "" {
		suite = "orchestration-policy-auditor"
	}
	if evalDir == "" {
		evalDir = filepath.Join("eval", suite)
	}
	switch suite {
	case "orchestration-policy-auditor":
		result := runOrchestrationPolicyEvalFixtures(repo, evalDir)
		report.Evidence["local"] = append(report.Evidence["local"], "Eval suite: "+suite)
		report.Evidence["local"] = append(report.Evidence["local"], result.Evidence...)
		report.Evidence["blocked"] = append(report.Evidence["blocked"], result.Blocked...)
		if result.BlockedReason != "" {
			report.BlockedReason = result.BlockedReason
			return report
		}
		if !result.Passed {
			report.Status = "failed"
			report.NextSuggestedAction = "Fix policy rule or fixture expectation mismatches, then rerun eval run."
			return report
		}
		report.Status = "passed"
		report.BlockedReason = ""
		report.NextSuggestedAction = "Record this local/static eval report if sufficient; no repository scan, Codex App session, or runtime proof was produced."
		return report
	default:
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Unsupported eval suite: "+suite)
		report.BlockedReason = "unsupported eval suite"
		return report
	}
}

func cmdPolicyCheck(args []string) error {
	fs := flag.NewFlagSet("policy check", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path to inspect")
	evalDir := fs.String("eval-dir", filepath.Join("eval", "orchestration-policy-auditor"), "policy eval fixture directory; relative paths are resolved under --repo")
	writeReport := fs.String("write-report", "", "write policy check report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := runPolicyCheck(*repo, *evalDir)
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
	fmt.Printf("Wrote policy check report: %s\n", *writeReport)
	return nil
}

func runPolicyCheck(repo string, evalDir string) RoutineRunReport {
	report := RoutineRunReport{
		RoutineID: "policy-check",
		Status:    "blocked",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Ran read-only orchestration policy auditor",
			"Ran local policy eval fixtures when available",
		},
		NeedsHuman:          false,
		BlockedReason:       "",
		NextSuggestedAction: "Fix the blocked policy check precondition, then rerun policy check.",
	}
	repo = expandPath(repo)
	if repo == "" {
		repo = "."
	}
	auditor := runOrchestrationPolicyAuditorRoutine(repo)
	report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf("orchestration-policy-auditor status: %s", auditor.Status))
	report.Evidence["local"] = append(report.Evidence["local"], auditor.Evidence["local"]...)
	report.Evidence["blocked"] = append(report.Evidence["blocked"], auditor.Evidence["blocked"]...)

	evalResult := runOrchestrationPolicyEvalFixtures(repo, evalDir)
	report.Evidence["local"] = append(report.Evidence["local"], evalResult.Evidence...)
	report.Evidence["blocked"] = append(report.Evidence["blocked"], evalResult.Blocked...)

	if auditor.Status == "blocked" {
		report.BlockedReason = firstNonEmpty(auditor.BlockedReason, "orchestration policy auditor blocked")
		return report
	}
	if evalResult.BlockedReason != "" {
		report.BlockedReason = evalResult.BlockedReason
		return report
	}
	if auditor.Status == "failed" || !evalResult.Passed {
		report.Status = "failed"
		report.NextSuggestedAction = "Review policy findings or fixture mismatches, fix confirmed rule/docs issues, then rerun policy check."
		return report
	}
	report.Status = "passed"
	report.BlockedReason = ""
	report.NextSuggestedAction = "Record this local/static policy check if sufficient; no Codex App session, daemon, or runtime proof was produced."
	return report
}

func cmdRecordRoutineRun(args []string) error {
	fs := flag.NewFlagSet("record-routine-run", flag.ExitOnError)
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	eventsPath := fs.String("events", "", "events path")
	reportJSON := fs.String("report-json", "", "routine report JSON path")
	routineID := fs.String("routine", "", "routine id")
	taskID := fs.String("task-id", "", "optional task id")
	status := fs.String("status", "", "routine status: passed, failed, or blocked")
	needsHuman := fs.Bool("needs-human", false, "whether human input is needed")
	blockedReason := fs.String("blocked-reason", "", "blocked reason")
	nextSuggestedAction := fs.String("next", "", "next suggested action")
	var directEvidence stringList
	var proxyEvidence stringList
	var localEvidence stringList
	var blockedEvidence stringList
	var actionsTaken stringList
	fs.Var(&directEvidence, "evidence-direct", "direct evidence item, repeatable")
	fs.Var(&proxyEvidence, "evidence-proxy", "proxy evidence item, repeatable")
	fs.Var(&localEvidence, "evidence-local", "local evidence item, repeatable")
	fs.Var(&blockedEvidence, "evidence-blocked", "blocked evidence item, repeatable")
	fs.Var(&actionsTaken, "action", "action taken, repeatable")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := RoutineRunReport{}
	if *reportJSON != "" {
		loaded, err := loadRoutineRunReport(*reportJSON)
		if err != nil {
			return err
		}
		report = loaded
	} else {
		report = RoutineRunReport{
			RoutineID: *routineID,
			TaskID:    *taskID,
			Status:    *status,
			Evidence: map[string][]string{
				"direct":  []string(directEvidence),
				"proxy":   []string(proxyEvidence),
				"local":   []string(localEvidence),
				"blocked": []string(blockedEvidence),
			},
			ActionsTaken:        []string(actionsTaken),
			NeedsHuman:          *needsHuman,
			BlockedReason:       *blockedReason,
			NextSuggestedAction: *nextSuggestedAction,
		}
	}
	if err := validateRoutineRunReport(report); err != nil {
		return err
	}
	ledger, err := loadLedger(*ledgerPath)
	if err != nil {
		return err
	}
	if report.TaskID != "" && findTaskIndex(ledger.Tasks, report.TaskID) < 0 {
		return fmt.Errorf("task not found: %s", report.TaskID)
	}
	now := nowISO()
	run := RoutineRun{
		At:                  now,
		RoutineID:           report.RoutineID,
		TaskID:              report.TaskID,
		Status:              report.Status,
		Evidence:            normalizedEvidence(report.Evidence),
		ActionsTaken:        report.ActionsTaken,
		NeedsHuman:          report.NeedsHuman,
		BlockedReason:       report.BlockedReason,
		NextSuggestedAction: report.NextSuggestedAction,
	}
	ledger.RoutineRuns = append(ledger.RoutineRuns, run)
	if err := saveLedger(*ledgerPath, &ledger); err != nil {
		return err
	}
	resolvedEvents := *eventsPath
	if resolvedEvents == "" {
		resolvedEvents = eventsPathForLedger(*ledgerPath)
	}
	if err := appendEvent(resolvedEvents, map[string]any{
		"at":                  now,
		"type":                "routine-run",
		"routineId":           report.RoutineID,
		"taskId":              emptyToNil(report.TaskID),
		"status":              report.Status,
		"needsHuman":          report.NeedsHuman,
		"blockedReason":       emptyToNil(report.BlockedReason),
		"nextSuggestedAction": report.NextSuggestedAction,
	}); err != nil {
		return err
	}
	fmt.Printf("Recorded routine run: %s %s\n", report.RoutineID, report.Status)
	return nil
}

func validateRoutines(dir string) RoutineValidationReport {
	root := expandPath(dir)
	report := RoutineValidationReport{
		Directory: root,
		CheckedAt: nowISO(),
		Valid:     true,
		Specs:     []RoutineValidationResult{},
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		report.Valid = false
		report.Errors = append(report.Errors, err.Error())
		return report
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(root, entry.Name())
		result := validateRoutineFile(path)
		if !result.Valid {
			report.Valid = false
		}
		report.Specs = append(report.Specs, result)
	}
	sort.Slice(report.Specs, func(i, j int) bool {
		return report.Specs[i].Path < report.Specs[j].Path
	})
	if len(report.Specs) == 0 {
		report.Valid = false
		report.Errors = append(report.Errors, "no routine spec JSON files found")
	}
	return report
}

func validateRoutineFile(path string) RoutineValidationResult {
	result := RoutineValidationResult{Path: path, Valid: true}
	data, err := os.ReadFile(path)
	if err != nil {
		result.Valid = false
		result.Errors = append(result.Errors, err.Error())
		return result
	}
	var spec RoutineSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		result.Valid = false
		result.Errors = append(result.Errors, err.Error())
		return result
	}
	result.ID = spec.ID
	for _, issue := range validateRoutineSpec(spec) {
		result.Valid = false
		result.Errors = append(result.Errors, issue)
	}
	return result
}

func collectRoutineSpecIDs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var spec RoutineSpec
		if err := json.Unmarshal(data, &spec); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if strings.TrimSpace(spec.ID) != "" {
			ids = append(ids, spec.ID)
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return nil, errors.New("no routine spec JSON files found")
	}
	return ids, nil
}

func extractRunnableRoutineIDs(source string) ([]string, error) {
	start := strings.Index(source, "func cmdRunRoutine(")
	if start < 0 {
		return nil, errors.New("cmdRunRoutine function not found")
	}
	block := source[start:]
	if next := strings.Index(block[len("func cmdRunRoutine("):], "\nfunc "); next >= 0 {
		block = block[:len("func cmdRunRoutine(")+next]
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(block, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, `case "`) {
			continue
		}
		rest := strings.TrimPrefix(trimmed, "case ")
		for {
			rest = strings.TrimSpace(rest)
			if !strings.HasPrefix(rest, `"`) {
				break
			}
			rest = strings.TrimPrefix(rest, `"`)
			end := strings.Index(rest, `"`)
			if end < 0 {
				break
			}
			id := rest[:end]
			if id != "" && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
			rest = rest[end+1:]
			comma := strings.Index(rest, ",")
			colon := strings.Index(rest, ":")
			if comma < 0 || (colon >= 0 && colon < comma) {
				break
			}
			rest = rest[comma+1:]
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return nil, errors.New("no run-routine cases found")
	}
	return ids, nil
}

func documentedRoutineIDs(text string, ids []string) []string {
	found := []string{}
	for _, id := range ids {
		if strings.Contains(text, id) {
			found = append(found, id)
		}
	}
	return found
}

type policyEvalFixture struct {
	SchemaVersion    int               `json:"schemaVersion"`
	ID               string            `json:"id"`
	Description      string            `json:"description,omitempty"`
	Files            map[string]string `json:"files"`
	ExpectedRuleHits map[string]int    `json:"expectedRuleHits"`
}

type policyEvalResult struct {
	Passed        bool
	Evidence      []string
	Blocked       []string
	BlockedReason string
}

type evalAddFailureResult struct {
	Suite            string         `json:"suite"`
	ID               string         `json:"id"`
	Path             string         `json:"path"`
	File             string         `json:"file"`
	ExpectedRuleHits map[string]int `json:"expectedRuleHits"`
	ActualRuleHits   map[string]int `json:"actualRuleHits"`
	Overwritten      bool           `json:"overwritten"`
}

type EvalFailureDraftReport struct {
	SchemaVersion       int               `json:"schemaVersion"`
	Command             string            `json:"command"`
	GeneratedAt         string            `json:"generatedAt"`
	Status              string            `json:"status"`
	EvidenceLabel       string            `json:"evidenceLabel"`
	Boundary            string            `json:"boundary"`
	Suite               string            `json:"suite"`
	ID                  string            `json:"id"`
	File                string            `json:"file"`
	Source              RuleSource        `json:"source"`
	Description         string            `json:"description,omitempty"`
	ExpectedRuleHits    map[string]int    `json:"expectedRuleHits"`
	ActualRuleHits      map[string]int    `json:"actualRuleHits"`
	MatchesExpected     bool              `json:"matchesExpected"`
	ProposedFixturePath string            `json:"proposedFixturePath"`
	Fixture             policyEvalFixture `json:"fixture"`
	AddFailureCommand   string            `json:"addFailureCommand,omitempty"`
	Evidence            []string          `json:"evidence"`
	NextAction          string            `json:"nextAction"`
}

type RuleProposalReport struct {
	SchemaVersion    int            `json:"schemaVersion"`
	Command          string         `json:"command"`
	GeneratedAt      string         `json:"generatedAt"`
	Status           string         `json:"status"`
	Source           RuleSource     `json:"source"`
	EvidenceLabel    string         `json:"evidenceLabel"`
	NeedsHumanReview bool           `json:"needsHumanReview"`
	Proposals        []RuleProposal `json:"proposals"`
	Evidence         []string       `json:"evidence"`
	BlockedReason    string         `json:"blockedReason,omitempty"`
	NextAction       string         `json:"nextAction"`
}

type RuleSource struct {
	Kind string `json:"kind"`
	Path string `json:"path,omitempty"`
}

type RuleProposal struct {
	Title            string   `json:"title"`
	Body             string   `json:"body"`
	Source           string   `json:"source"`
	EvidenceLabel    string   `json:"evidenceLabel"`
	NeedsHumanReview bool     `json:"needsHumanReview"`
	RuleIDs          []string `json:"ruleIds,omitempty"`
}

func runOrchestrationPolicyEvalFixtures(repo string, evalDir string) policyEvalResult {
	result := policyEvalResult{
		Passed:   true,
		Evidence: []string{},
		Blocked:  []string{},
	}
	fixtureDir := resolveRepoRelativePath(repo, evalDir)
	entries, err := os.ReadDir(fixtureDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			result.Evidence = append(result.Evidence, "Policy eval fixtures not found; skipped: "+fixtureDir)
			return result
		}
		result.Passed = false
		result.Blocked = append(result.Blocked, "Could not read policy eval fixtures: "+err.Error())
		result.BlockedReason = "could not read policy eval fixtures"
		return result
	}
	checked := 0
	failures := []string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		checked++
		path := filepath.Join(fixtureDir, entry.Name())
		fixture, loadErr := loadPolicyEvalFixture(path)
		if loadErr != nil {
			result.Passed = false
			result.Blocked = append(result.Blocked, "Could not load policy eval fixture "+path+": "+loadErr.Error())
			result.BlockedReason = "could not load policy eval fixture"
			return result
		}
		findings := []policyAuditFinding{}
		fileNames := make([]string, 0, len(fixture.Files))
		for name := range fixture.Files {
			fileNames = append(fileNames, name)
		}
		sort.Strings(fileNames)
		for _, name := range fileNames {
			findings = append(findings, auditOrchestrationPolicyText(name, fixture.Files[name])...)
		}
		actual := countPolicyAuditFindings(findings)
		if !sameRuleCounts(actual, fixture.ExpectedRuleHits) {
			result.Passed = false
			failures = append(failures, fmt.Sprintf(
				"%s: expected %s, got %s.",
				fixture.ID,
				formatRuleCounts(fixture.ExpectedRuleHits),
				formatRuleCounts(actual),
			))
		}
	}
	if checked == 0 {
		result.Passed = false
		result.Blocked = append(result.Blocked, "Policy eval fixture directory has no JSON fixtures: "+fixtureDir)
		result.BlockedReason = "policy eval fixtures are missing"
		return result
	}
	result.Evidence = append(result.Evidence, fmt.Sprintf("Ran %d orchestration policy eval fixture(s) from %s.", checked, fixtureDir))
	if len(failures) > 0 {
		sort.Strings(failures)
		result.Evidence = append(result.Evidence, failures...)
	} else {
		result.Evidence = append(result.Evidence, "Policy eval fixtures: passed.")
	}
	return result
}

func addFailureEvalFixture(repo string, suite string, evalDir string, id string, description string, fileName string, text string, textFile string, expects []string, force bool) (evalAddFailureResult, error) {
	result := evalAddFailureResult{}
	repo = expandPath(repo)
	if repo == "" {
		repo = "."
	}
	suite = strings.TrimSpace(suite)
	if suite == "" {
		suite = "orchestration-policy-auditor"
	}
	if suite != "orchestration-policy-auditor" {
		return result, fmt.Errorf("unsupported eval suite %q", suite)
	}
	if evalDir == "" {
		evalDir = filepath.Join("eval", suite)
	}
	id = strings.TrimSpace(id)
	if err := validateFixtureID(id); err != nil {
		return result, err
	}
	fileName = strings.TrimSpace(fileName)
	if fileName == "" {
		return result, errors.New("eval add-failure requires --file")
	}
	if filepath.IsAbs(fileName) || strings.Contains(fileName, "..") {
		return result, errors.New("eval add-failure --file must be a relative fixture file path without '..'")
	}
	body, err := failureText(text, textFile)
	if err != nil {
		return result, err
	}
	expected, err := parseRuleExpectations(expects)
	if err != nil {
		return result, err
	}
	if len(expected) == 0 {
		return result, errors.New("eval add-failure requires at least one --expect RULE=N")
	}
	fixture := policyEvalFixture{
		SchemaVersion:    1,
		ID:               id,
		Description:      strings.TrimSpace(description),
		Files:            map[string]string{fileName: body},
		ExpectedRuleHits: expected,
	}
	findings := auditOrchestrationPolicyText(fileName, body)
	actual := countPolicyAuditFindings(findings)
	if !sameRuleCounts(actual, expected) {
		return result, fmt.Errorf("fixture %s expected %s, but text produced %s", id, formatRuleCounts(expected), formatRuleCounts(actual))
	}
	fixtureDir := resolveRepoRelativePath(repo, evalDir)
	if err := os.MkdirAll(fixtureDir, 0o755); err != nil {
		return result, err
	}
	path := filepath.Join(fixtureDir, id+".json")
	_, statErr := os.Stat(path)
	exists := statErr == nil
	if exists && !force {
		return result, fmt.Errorf("eval fixture already exists: %s; pass --force to overwrite", path)
	}
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return result, statErr
	}
	data, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		return result, err
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return result, err
	}
	return evalAddFailureResult{
		Suite:            suite,
		ID:               id,
		Path:             path,
		File:             fileName,
		ExpectedRuleHits: expected,
		ActualRuleHits:   actual,
		Overwritten:      exists,
	}, nil
}

func draftFailureEvalFixture(repo string, suite string, evalDir string, id string, description string, fileName string, fromReview string, text string, textFile string, expects []string) (EvalFailureDraftReport, error) {
	report := EvalFailureDraftReport{
		SchemaVersion: 1,
		Command:       "eval draft-failure",
		GeneratedAt:   nowISO(),
		Status:        "blocked",
		EvidenceLabel: "local/static",
		Boundary:      "Drafting an eval fixture is local/static planning evidence only. It does not write fixtures, mutate policy, edit docs, dispatch workers, merge, push, cleanup, or prove runtime behavior.",
		Evidence:      []string{},
		NextAction:    "Fix the blocked draft input, then rerun eval draft-failure.",
	}
	repo = expandPath(repo)
	if repo == "" {
		repo = "."
	}
	suite = strings.TrimSpace(suite)
	if suite == "" {
		suite = "orchestration-policy-auditor"
	}
	report.Suite = suite
	if suite != "orchestration-policy-auditor" {
		return report, fmt.Errorf("unsupported eval suite %q", suite)
	}
	if evalDir == "" {
		evalDir = filepath.Join("eval", suite)
	}
	id = strings.TrimSpace(id)
	if err := validateFixtureID(id); err != nil {
		return report, err
	}
	report.ID = id
	fileName = strings.TrimSpace(fileName)
	if fileName == "" {
		return report, errors.New("eval draft-failure requires --file")
	}
	if filepath.IsAbs(fileName) || strings.Contains(fileName, "..") {
		return report, errors.New("eval draft-failure --file must be a relative fixture file path without '..'")
	}
	report.File = fileName
	body, source, err := failureDraftText(fromReview, text, textFile)
	report.Source = source
	if err != nil {
		return report, err
	}
	expected, err := parseRuleExpectations(expects)
	if err != nil {
		return report, err
	}
	if len(expected) == 0 {
		return report, errors.New("eval draft-failure requires at least one --expect RULE=N")
	}
	fixture := policyEvalFixture{
		SchemaVersion:    1,
		ID:               id,
		Description:      strings.TrimSpace(description),
		Files:            map[string]string{fileName: body},
		ExpectedRuleHits: expected,
	}
	actual := countPolicyAuditFindings(auditOrchestrationPolicyText(fileName, body))
	fixtureDir := resolveRepoRelativePath(repo, evalDir)
	path := filepath.Join(fixtureDir, id+".json")
	report.Description = fixture.Description
	report.ExpectedRuleHits = expected
	report.ActualRuleHits = actual
	report.MatchesExpected = sameRuleCounts(actual, expected)
	report.ProposedFixturePath = path
	report.Fixture = fixture
	sourceName := source.Path
	if sourceName == "" {
		sourceName = "inline text"
	}
	report.Evidence = append(report.Evidence, "Read local fixture draft input from "+sourceName+".")
	report.Evidence = append(report.Evidence, "Applied current orchestration policy rules read-only; actual hits: "+formatRuleCounts(actual)+".")
	report.Evidence = append(report.Evidence, "No eval fixture was written. Use eval add-failure only after orchestrator/human approval.")
	if report.MatchesExpected {
		report.Status = "ready-for-approval"
		report.AddFailureCommand = buildEvalAddFailureCommand(repo, suite, evalDir, id, fixture.Description, fileName, source, body, expected)
		report.NextAction = "Review the draft fixture and, if the failure class is confirmed, run the add-failure command to lock it into the regression suite."
	} else {
		report.Status = "needs-expectation-review"
		report.NextAction = "Expected rule hits do not match current policy output. Adjust --expect, tighten the rule, or reject this as the wrong fixture."
	}
	return report, nil
}

func loadPolicyEvalFixture(path string) (policyEvalFixture, error) {
	var fixture policyEvalFixture
	data, err := os.ReadFile(path)
	if err != nil {
		return fixture, err
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		return fixture, err
	}
	if fixture.SchemaVersion != 1 {
		return fixture, fmt.Errorf("unsupported schemaVersion %d", fixture.SchemaVersion)
	}
	if strings.TrimSpace(fixture.ID) == "" {
		return fixture, errors.New("fixture id is required")
	}
	if len(fixture.Files) == 0 {
		return fixture, errors.New("fixture files are required")
	}
	if fixture.ExpectedRuleHits == nil {
		fixture.ExpectedRuleHits = map[string]int{}
	}
	return fixture, nil
}

func validateFixtureID(id string) error {
	if id == "" {
		return errors.New("eval fixture requires --id")
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		case r == '-' || r == '_':
		default:
			return fmt.Errorf("fixture id %q must contain only lowercase letters, digits, '-' or '_'", id)
		}
	}
	if strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) {
		return fmt.Errorf("fixture id %q must not contain path separators", id)
	}
	return nil
}

func failureText(text string, textFile string) (string, error) {
	text = strings.TrimSpace(text)
	textFile = strings.TrimSpace(textFile)
	if text != "" && textFile != "" {
		return "", errors.New("use either --text or --text-file, not both")
	}
	if textFile != "" {
		data, err := os.ReadFile(expandPath(textFile))
		if err != nil {
			return "", err
		}
		text = strings.TrimSpace(string(data))
	}
	if text == "" {
		return "", errors.New("eval add-failure requires --text or --text-file")
	}
	return text, nil
}

func failureDraftText(fromReview string, text string, textFile string) (string, RuleSource, error) {
	fromReview = strings.TrimSpace(fromReview)
	text = strings.TrimSpace(text)
	textFile = strings.TrimSpace(textFile)
	count := 0
	for _, value := range []string{fromReview, text, textFile} {
		if value != "" {
			count++
		}
	}
	if count == 0 {
		return "", RuleSource{}, errors.New("eval draft-failure requires one of --from-review, --text, or --text-file")
	}
	if count > 1 {
		return "", RuleSource{}, errors.New("use only one of --from-review, --text, or --text-file")
	}
	if fromReview != "" {
		data, err := os.ReadFile(expandPath(fromReview))
		if err != nil {
			return "", RuleSource{Kind: "review", Path: fromReview}, err
		}
		body := strings.TrimSpace(string(data))
		if body == "" {
			return "", RuleSource{Kind: "review", Path: fromReview}, errors.New("eval draft-failure input is empty")
		}
		return body, RuleSource{Kind: "review", Path: fromReview}, nil
	}
	if textFile != "" {
		data, err := os.ReadFile(expandPath(textFile))
		if err != nil {
			return "", RuleSource{Kind: "text-file", Path: textFile}, err
		}
		body := strings.TrimSpace(string(data))
		if body == "" {
			return "", RuleSource{Kind: "text-file", Path: textFile}, errors.New("eval draft-failure input is empty")
		}
		return body, RuleSource{Kind: "text-file", Path: textFile}, nil
	}
	return text, RuleSource{Kind: "text"}, nil
}

func buildEvalAddFailureCommand(repo string, suite string, evalDir string, id string, description string, fileName string, source RuleSource, body string, expected map[string]int) string {
	parts := []string{
		"codex-orchestrator",
		"eval",
		"add-failure",
		"--repo", repo,
		"--suite", suite,
		"--id", id,
		"--file", fileName,
	}
	if strings.TrimSpace(evalDir) != "" {
		parts = append(parts, "--eval-dir", evalDir)
	}
	if strings.TrimSpace(description) != "" {
		parts = append(parts, "--description", description)
	}
	if source.Path != "" {
		parts = append(parts, "--text-file", source.Path)
	} else {
		parts = append(parts, "--text", body)
	}
	for _, item := range ruleExpectationsArgs(expected) {
		parts = append(parts, "--expect", item)
	}
	quoted := make([]string, 0, len(parts))
	for _, part := range parts {
		quoted = append(quoted, shellQuote(part))
	}
	return strings.Join(quoted, " ")
}

func ruleExpectationsArgs(expected map[string]int) []string {
	keys := make([]string, 0, len(expected))
	for key, value := range expected {
		if value > 0 {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	args := make([]string, 0, len(keys))
	for _, key := range keys {
		args = append(args, fmt.Sprintf("%s=%d", key, expected[key]))
	}
	return args
}

func parseRuleExpectations(values []string) (map[string]int, error) {
	expectations := map[string]int{}
	for _, value := range values {
		parts := strings.Split(strings.TrimSpace(value), "=")
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid --expect %q; expected RULE=N", value)
		}
		ruleID := strings.TrimSpace(parts[0])
		countText := strings.TrimSpace(parts[1])
		if !isKnownPolicyRule(ruleID) {
			return nil, fmt.Errorf("unsupported policy rule %q", ruleID)
		}
		count, err := parseNonNegativeInt(countText)
		if err != nil {
			return nil, fmt.Errorf("invalid count in --expect %q: %w", value, err)
		}
		if count == 0 {
			delete(expectations, ruleID)
			continue
		}
		expectations[ruleID] = count
	}
	return expectations, nil
}

func parseNonNegativeInt(value string) (int, error) {
	if value == "" {
		return 0, errors.New("empty integer")
	}
	total := 0
	for _, r := range value {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("not a non-negative integer: %s", value)
		}
		total = total*10 + int(r-'0')
	}
	return total, nil
}

func isKnownPolicyRule(ruleID string) bool {
	switch ruleID {
	case policyRuleDryRunBarrier,
		policyRuleMainFallbackGuard,
		policyRuleContinuationGuard,
		policyRuleWorkerBoundary,
		policyRuleEvidenceBoundary,
		policyRuleHeartbeatBinding,
		policyRulePendingLedger,
		policyRuleBudgetBoundary,
		policyRulePackageContinuity,
		policyRuleClaimVerification,
		policyRuleRouterBoundary:
		return true
	default:
		return false
	}
}

func sameRuleCounts(left map[string]int, right map[string]int) bool {
	normalizedLeft := positiveRuleCounts(left)
	normalizedRight := positiveRuleCounts(right)
	if len(normalizedLeft) != len(normalizedRight) {
		return false
	}
	for key, leftValue := range normalizedLeft {
		if normalizedRight[key] != leftValue {
			return false
		}
	}
	return true
}

func positiveRuleCounts(counts map[string]int) map[string]int {
	normalized := map[string]int{}
	for key, value := range counts {
		if value > 0 {
			normalized[key] = value
		}
	}
	return normalized
}

func resolveRepoRelativePath(repo string, path string) string {
	path = expandPath(path)
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(repo, path)
}

func validateRoutineSpec(spec RoutineSpec) []string {
	var issues []string
	if spec.SchemaVersion != 1 {
		issues = append(issues, "schemaVersion must be 1")
	}
	requiredStrings := map[string]string{
		"id":      spec.ID,
		"title":   spec.Title,
		"purpose": spec.Purpose,
		"trigger": spec.Trigger,
	}
	for key, value := range requiredStrings {
		if strings.TrimSpace(value) == "" {
			issues = append(issues, key+" is required")
		}
	}
	requiredLists := map[string][]string{
		"inputs":           spec.Inputs,
		"allowedActions":   spec.AllowedActions,
		"forbiddenActions": spec.ForbiddenActions,
		"gates":            spec.Gates,
		"evidenceLabels":   spec.EvidenceLabels,
		"escalation":       spec.Escalation,
		"requiredFields":   spec.OutputSchema.RequiredFields,
		"statusValues":     spec.OutputSchema.StatusValues,
	}
	for key, values := range requiredLists {
		if len(values) == 0 {
			issues = append(issues, key+" must not be empty")
		}
		for index, value := range values {
			if strings.TrimSpace(value) == "" {
				issues = append(issues, fmt.Sprintf("%s[%d] must not be empty", key, index))
			}
		}
	}
	for _, required := range []string{"direct", "proxy", "local", "blocked"} {
		if !containsString(spec.EvidenceLabels, required) {
			issues = append(issues, "evidenceLabels must include "+required)
		}
	}
	for _, required := range []string{"status", "evidence", "actionsTaken", "needsHuman", "blockedReason", "nextSuggestedAction"} {
		if !containsString(spec.OutputSchema.RequiredFields, required) {
			issues = append(issues, "outputSchema.requiredFields must include "+required)
		}
	}
	for _, required := range []string{"passed", "failed", "blocked"} {
		if !containsString(spec.OutputSchema.StatusValues, required) {
			issues = append(issues, "outputSchema.statusValues must include "+required)
		}
	}
	if spec.MaxRuntimeMinutes < 0 {
		issues = append(issues, "maxRuntimeMinutes cannot be negative")
	}
	if spec.ReviewBudgetMinutes < 0 {
		issues = append(issues, "reviewBudgetMinutes cannot be negative")
	}
	return issues
}

func printRoutineValidationReport(report RoutineValidationReport) {
	fmt.Printf("Routine directory: %s\n", report.Directory)
	fmt.Printf("Valid: %t\n", report.Valid)
	for _, issue := range report.Errors {
		fmt.Printf("Error: %s\n", issue)
	}
	for _, spec := range report.Specs {
		fmt.Println()
		fmt.Printf("- %s", spec.Path)
		if spec.ID != "" {
			fmt.Printf(" (%s)", spec.ID)
		}
		fmt.Printf(": valid=%t\n", spec.Valid)
		for _, issue := range spec.Errors {
			fmt.Printf("  - %s\n", issue)
		}
	}
}
