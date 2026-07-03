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
	"time"
	"unicode"
)

func cmdRoadmapScore(args []string) error {
	fs := flag.NewFlagSet("roadmap score", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path to inspect")
	configPath := fs.String("config", "", "optional JSON config with a sources array")
	ledgerPath := fs.String("ledger", "", "optional ledger path; defaults to REPO/.codex-orchestrator/ledger.json when present")
	writeReport := fs.String("write-report", "", "write roadmap score report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := runRoadmapScore(*repo, *configPath, *ledgerPath)
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut {
		return printJSON(report)
	}
	if *writeReport == "" {
		fmt.Print(renderRoadmapScoreReport(report))
		return nil
	}
	fmt.Printf("Wrote roadmap score report: %s\n", *writeReport)
	return nil
}

func runRoadmapScore(repo string, configPath string, ledgerPath string) RoadmapScoreReport {
	repo = expandPath(repo)
	if repo == "" {
		repo = "."
	}
	report := RoadmapScoreReport{
		SchemaVersion: 1,
		Command:       "roadmap score",
		GeneratedAt:   nowISO(),
		Status:        "blocked",
		EvidenceLabel: "local",
		RepoPath:      repo,
		ConfigPath:    configPath,
		Sources:       []RoadmapScoreSource{},
		Candidates:    []RoadmapScoreCandidate{},
		Summary: RoadmapScoreSummary{
			ByClass: map[string]int{},
		},
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Read local roadmap/progress/review docs only",
			"Scored candidates with static keyword and write-set heuristics",
		},
		NeedsHuman:          true,
		NextSuggestedAction: "Fix the blocked roadmap score precondition, then rerun roadmap score.",
	}
	if info, err := os.Stat(repo); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Repository path does not exist: "+repo)
		report.BlockedReason = "repository path is missing"
		return report
	} else if !info.IsDir() {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Repository path is not a directory: "+repo)
		report.BlockedReason = "repository path is not a directory"
		return report
	}

	sources, err := roadmapScoreSources(repo, configPath)
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not load roadmap score sources: "+err.Error())
		report.BlockedReason = "could not load roadmap score sources"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Roadmap score source list: "+strings.Join(sources, ", "))

	var ledgerTasks []Task
	if resolvedLedger, ok := resolveOptionalLedgerPath(repo, ledgerPath); ok {
		ledger, loadErr := loadLedger(resolvedLedger)
		if loadErr != nil {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not inspect optional roadmap score ledger "+resolvedLedger+": "+loadErr.Error())
			report.BlockedReason = "could not inspect optional ledger"
			return report
		}
		report.LedgerPath = resolvedLedger
		ledgerTasks = ledger.Tasks
		report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf("Ledger loaded from %s with %d task(s); completed/merged/cleaned matches are demoted read-only.", resolvedLedger, len(ledger.Tasks)))
		report.ActionsTaken = append(report.ActionsTaken, "Applied optional ledger completed-state demotion to roadmap candidates")
	} else {
		report.Evidence["local"] = append(report.Evidence["local"], "Repo-local ledger is absent; completed-task demotion skipped.")
	}

	seen := map[string]bool{}
	for _, source := range sources {
		path := source
		if !filepath.IsAbs(path) {
			path = filepath.Join(repo, path)
		}
		rel, relErr := filepath.Rel(repo, path)
		if relErr != nil || strings.HasPrefix(rel, "..") {
			rel = path
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			report.Sources = append(report.Sources, RoadmapScoreSource{Path: source, Status: "missing", Error: readErr.Error()})
			continue
		}
		candidates := parseRoadmapScoreCandidates(rel, string(data))
		added := 0
		for _, candidate := range candidates {
			key := normalizeRoadmapKey(candidate.Source + " " + candidate.Title)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			candidate = applyRoadmapScoreLedgerDemotion(candidate, ledgerTasks)
			report.Candidates = append(report.Candidates, candidate)
			report.Summary.ByClass[candidate.Classification]++
			added++
		}
		report.Sources = append(report.Sources, RoadmapScoreSource{Path: source, Status: "read", Candidates: added})
	}

	if len(report.Candidates) == 0 {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "No actionable local/static candidate lines were found in configured roadmap sources.")
		report.BlockedReason = "no roadmap score candidates found"
		report.NextSuggestedAction = "Add candidate bullets to configured local roadmap/progress docs or pass --config with source files that contain remaining work."
		return report
	}

	sort.SliceStable(report.Candidates, func(i, j int) bool {
		if report.Candidates[i].Score != report.Candidates[j].Score {
			return report.Candidates[i].Score > report.Candidates[j].Score
		}
		leftSourceRank := roadmapScoreSourceRank(report.Candidates[i].Source)
		rightSourceRank := roadmapScoreSourceRank(report.Candidates[j].Source)
		if leftSourceRank != rightSourceRank {
			return leftSourceRank < rightSourceRank
		}
		if report.Candidates[i].Source != report.Candidates[j].Source {
			return report.Candidates[i].Source < report.Candidates[j].Source
		}
		return report.Candidates[i].Line < report.Candidates[j].Line
	})
	report.Status = "passed"
	report.Summary.TotalCandidates = len(report.Candidates)
	report.Summary.TopAction = report.Candidates[0].SuggestedAction
	report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf("Scored %d local/static roadmap candidate(s); top classification=%s score=%d title=%q.", len(report.Candidates), report.Candidates[0].Classification, report.Candidates[0].Score, report.Candidates[0].Title))
	report.Evidence["blocked"] = append(report.Evidence["blocked"], "Real project judgement, owner decisions, runtime/product proof, deployment state, provider credentials, and device evidence remain outside this local/static scorer.")
	report.NextSuggestedAction = fmt.Sprintf("%s: %s", report.Candidates[0].SuggestedAction, report.Candidates[0].Title)
	return report
}

func roadmapScoreSources(repo string, configPath string) ([]string, error) {
	if strings.TrimSpace(configPath) != "" {
		path := expandPath(configPath)
		if !filepath.IsAbs(path) {
			path = filepath.Join(repo, path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var config RoadmapScoreConfig
		if err := json.Unmarshal(data, &config); err != nil {
			return nil, err
		}
		return cleanRoadmapScoreSources(config.Sources), nil
	}
	sources := []string{"docs/roadmap.md", "PROGRESS.md", "docs/整体开发计划与进度.md"}
	return cleanRoadmapScoreSources(sources), nil
}

func roadmapScoreSourceRank(source string) int {
	source = filepath.ToSlash(strings.ToLower(strings.TrimSpace(source)))
	switch {
	case source == "docs/roadmap.md":
		return 0
	case source == "progress.md" || strings.Contains(source, "整体开发计划"):
		return 1
	case strings.HasPrefix(source, "docs/reviews/"):
		return 3
	default:
		return 2
	}
}

func cleanRoadmapScoreSources(values []string) []string {
	cleaned := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		cleaned = append(cleaned, value)
	}
	return cleaned
}

func parseRoadmapScoreCandidates(source string, text string) []RoadmapScoreCandidate {
	candidates := []RoadmapScoreCandidate{}
	currentSection := ""
	sourcePath := filepath.ToSlash(source)
	sectionGatedSource := strings.HasPrefix(sourcePath, "docs/reviews/") || strings.Contains(strings.ToLower(sourcePath), "roadmap")
	for index, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "#") {
			currentSection = strings.TrimSpace(strings.TrimLeft(trimmed, "# "))
			continue
		}
		if roadmapScoreLooksLikeSectionLabel(trimmed) {
			currentSection = strings.TrimSuffix(strings.TrimSuffix(trimmed, ":"), "：")
			continue
		}
		if raw != trimmed && (strings.HasPrefix(trimmed, "- ") || hasNumberedListPrefix(trimmed)) {
			continue
		}
		title, ok := roadmapScoreCandidateTitle(trimmed)
		if !ok || roadmapCandidateMarkedCompleted(title) || !roadmapScoreLooksActionable(title, currentSection) {
			continue
		}
		if sectionGatedSource && !roadmapScoreSectionLooksPlanning(currentSection) {
			continue
		}
		if roadmapScoreSkipEvidenceOrCommandBullet(title) {
			continue
		}
		candidates = append(candidates, classifyRoadmapScoreCandidate(title, source, index+1, trimmed))
	}
	return candidates
}

func roadmapScoreLooksLikeSectionLabel(line string) bool {
	if line == "" || strings.HasPrefix(line, "- ") || hasNumberedListPrefix(line) {
		return false
	}
	if !(strings.HasSuffix(line, ":") || strings.HasSuffix(line, "：")) {
		return false
	}
	return len([]rune(line)) <= 80
}

func roadmapScoreCandidateTitle(line string) (string, bool) {
	switch {
	case strings.HasPrefix(line, "- "):
		return cleanRoadmapCandidateText(strings.TrimPrefix(line, "- ")), true
	case hasNumberedListPrefix(line):
		return cleanRoadmapCandidateText(line[strings.Index(line, ".")+1:]), true
	default:
		return "", false
	}
}

func roadmapScoreLooksActionable(title string, section string) bool {
	lower := strings.ToLower(title + " " + section)
	for _, skip := range []string{"not on this roadmap", "暂不进入", "not suitable", "不适合假装", "不放进本项目"} {
		if strings.Contains(lower, strings.ToLower(skip)) {
			return false
		}
	}
	for _, marker := range []string{"next", "remaining", "todo", "follow-up", "blocked", "needs", "proof", "runtime", "owner", "human", "review", "audit", "dispatch", "candidate", "roadmap", "下一步", "剩余", "候选", "阻塞", "验证", "证明", "人工", "待", "需要", "闭环"} {
		if strings.Contains(lower, strings.ToLower(marker)) {
			return true
		}
	}
	return false
}

func roadmapScoreSectionLooksPlanning(section string) bool {
	lower := strings.ToLower(section)
	for _, marker := range []string{
		"next action",
		"next work",
		"next task",
		"next stage",
		"backlog",
		"roadmap",
		"candidate",
		"task queue",
		"remaining",
		"remaining work",
		"plan",
		"todo",
		"priority",
		"priorities",
		"下一",
		"下阶段",
		"下一阶段",
		"后续任务",
		"任务队列",
		"待办",
		"候选",
		"路线图",
		"计划",
		"优先级",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func roadmapScoreSkipEvidenceOrCommandBullet(title string) bool {
	lower := strings.ToLower(strings.TrimSpace(title))
	for _, prefix := range []string{"`go ", "`git ", "`blocked`", "`local`", "`proxy`", "`direct`", "local:", "proxy:", "direct:", "blocked:", "acceptance:", "input:", "output:"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	for _, phrase := range []string{"does not prove", "did not create", "cannot prove", "not claim", "not semantic proof", "no direct", "no daemon", "no runtime", "no production"} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	if strings.HasPrefix(lower, "`") && strings.Contains(lower, "/") {
		return true
	}
	return false
}

func classifyRoadmapScoreCandidate(title string, source string, line int, snippet string) RoadmapScoreCandidate {
	lower := strings.ToLower(title + " " + snippet)
	classification := "vertical-completion"
	score := 70
	action := "dispatch after human review"
	risks := []string{}

	if containsAny(lower, []string{"runtime", "proof", "device", "browser", "smoke", "prod", "pre", "deployment", "pax", "printer", "webhook", "真实", "运行", "设备", "证明", "预发", "生产"}) {
		classification = "runtime-proof"
		score = 82
		action = "prepare proof plan; do not claim direct proof"
	}
	if containsAny(lower, []string{"owner", "human", "manual", "approval", "product decision", "人工", "负责人", "owner-gated", "确认", "审批"}) {
		classification = "owner-gated"
		score = 55
		action = "ask owner before dispatch"
		risks = append(risks, "needs human/owner decision")
	}
	if containsAny(lower, []string{"blocked", "blocker", "unblock", "阻塞", "blocked-removal", "解锁", "清除阻塞"}) {
		classification = "blocked-removal"
		score = 90
		action = "prioritize if blocker is locally removable"
	}
	if containsAny(lower, []string{"docs only", "readiness page", "polish", "cosmetic", "copy", "cleanup", "shallow", "低价值", "浅", "文档-only", "只改文档"}) {
		classification = "shallow-risk"
		score = 30
		action = "skip unless it removes a named blocker"
		risks = append(risks, "may be safe but shallow")
	}
	if classification == "vertical-completion" && containsAny(lower, []string{"待做", "todo", "follow-up", "next"}) {
		score = 88
	}
	if classification == "vertical-completion" && containsAny(lower, []string{"feature package", "package ledger", "package status", "package lane", "功能包", "模块闭环", "功能闭环", "产品包"}) {
		score = 96
		action = "dispatch as one feature-package lane, not as unrelated task filler"
	}

	writeHints := roadmapWriteSetHints(lower)
	sharedResourceHints := roadmapSharedResourceHints(lower)
	commonRiskHints := roadmapCommonRiskHints(lower)
	externalHints := roadmapExternalDependencyHints(lower)
	if len(sharedResourceHints) > 0 {
		risks = append(risks, "shared resource writes require serialization or append-only discipline")
	}
	if len(commonRiskHints) > 0 {
		risks = append(risks, "matches common P1 review pattern; require explicit self-check before handoff")
	}
	if len(externalHints) > 0 && classification != "shallow-risk" {
		risks = append(risks, "external dependency requires separate proof or owner input")
	}
	return RoadmapScoreCandidate{
		Title:                   title,
		Source:                  source,
		Line:                    line,
		EvidenceSnippet:         snippet,
		Classification:          classification,
		Score:                   score,
		SuggestedAction:         action,
		WriteSetHints:           writeHints,
		SharedResourceHints:     sharedResourceHints,
		CommonRiskHints:         commonRiskHints,
		ExternalDependencyHints: externalHints,
		RiskHints:               risks,
	}
}

func applyRoadmapScoreLedgerDemotion(candidate RoadmapScoreCandidate, tasks []Task) RoadmapScoreCandidate {
	if len(tasks) == 0 {
		return candidate
	}
	candidateKey := normalizeRoadmapKey(candidate.Title)
	if candidateKey == "" {
		return candidate
	}
	for _, task := range tasks {
		if !roadmapScoreTaskTerminal(task) || !roadmapScoreTaskMatchesCandidate(task, candidateKey) {
			continue
		}
		match := fmt.Sprintf("%s status=%s", task.ID, emptyToUnknown(task.Status))
		candidate.LedgerMatch = match
		candidate.RiskHints = append(candidate.RiskHints, "matched completed/merged/cleaned ledger task; demoted as stale local planning candidate")
		candidate.SuggestedAction = "skip; already represented by completed ledger task"
		if candidate.Score > 10 {
			candidate.Score = 10
		}
		return candidate
	}
	if roadmapScoreCandidateLooksLikeBlocker(candidate) {
		for _, task := range tasks {
			if !roadmapScoreTaskTerminal(task) {
				continue
			}
			if matched, overlap := roadmapScoreTaskTokenOverlap(task, candidate.Title); matched {
				match := fmt.Sprintf("%s status=%s overlap=%s", task.ID, emptyToUnknown(task.Status), strings.Join(overlap, ","))
				candidate.LedgerMatch = match
				candidate.RiskHints = append(candidate.RiskHints, "matched terminal ledger task by blocker token overlap; demoted as possibly resolved stale blocker")
				candidate.SuggestedAction = "skip or re-verify; blocker may already be represented by terminal ledger task"
				if candidate.Score > 25 {
					candidate.Score = 25
				}
				return candidate
			}
		}
	}
	return candidate
}

func roadmapScoreCandidateLooksLikeBlocker(candidate RoadmapScoreCandidate) bool {
	lower := strings.ToLower(candidate.Title + " " + candidate.Classification + " " + candidate.EvidenceSnippet)
	return containsAny(lower, []string{"blocked", "blocker", "unblock", "阻塞", "解锁"})
}

func roadmapScoreTaskTokenOverlap(task Task, candidateTitle string) (bool, []string) {
	candidateTokens := roadmapScoreMeaningfulTokens(candidateTitle)
	if len(candidateTokens) == 0 {
		return false, nil
	}
	taskTokens := map[string]bool{}
	for _, value := range roadmapScoreTaskMatchValues(task) {
		for token := range roadmapScoreMeaningfulTokens(value) {
			taskTokens[token] = true
		}
	}
	overlap := []string{}
	for token := range candidateTokens {
		if taskTokens[token] {
			overlap = append(overlap, token)
		}
	}
	sort.Strings(overlap)
	return len(overlap) >= 3, overlap
}

func roadmapScoreMeaningfulTokens(value string) map[string]bool {
	stop := map[string]bool{
		"task": true, "package": true, "local": true, "proof": true, "readiness": true,
		"blocked": true, "blocker": true, "unblock": true, "needs": true, "need": true,
		"next": true, "todo": true, "done": true, "cleaned": true, "merged": true,
		"status": true, "worker": true, "pre": true, "prod": true,
	}
	tokens := map[string]bool{}
	var b strings.Builder
	flush := func() {
		token := strings.ToLower(strings.TrimSpace(b.String()))
		b.Reset()
		if len(token) < 4 || stop[token] {
			return
		}
		tokens[token] = true
	}
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return tokens
}

func roadmapScoreTaskTerminal(task Task) bool {
	switch strings.TrimSpace(task.Status) {
	case "completed-unreviewed", "merged", "released", "cleaned", "rejected", "abandoned":
		return true
	}
	for _, event := range task.History {
		status := event["status"]
		if status == "" {
			status = event["result"]
		}
		switch status {
		case "completed-unreviewed", "merged", "released", "cleaned", "rejected", "abandoned":
			return true
		}
	}
	return false
}

func roadmapScoreTaskMatchesCandidate(task Task, candidateKey string) bool {
	for _, value := range roadmapScoreTaskMatchValues(task) {
		key := normalizeRoadmapKey(value)
		if key == "" {
			continue
		}
		if key == candidateKey || strings.Contains(key, candidateKey) || strings.Contains(candidateKey, key) {
			return true
		}
	}
	return false
}

func roadmapScoreTaskMatchValues(task Task) []string {
	values := []string{task.ID, task.Title, task.Branch}
	for _, event := range task.History {
		for _, key := range []string{"title", "summary", "note", "action", "result", "status"} {
			values = append(values, event[key])
		}
	}
	return values
}

func containsAny(value string, needles []string) bool {
	for _, needle := range needles {
		if strings.Contains(value, strings.ToLower(needle)) {
			return true
		}
	}
	return false
}

func roadmapWriteSetHints(lower string) []string {
	hints := []string{}
	for _, entry := range []struct {
		markers []string
		hint    string
	}{
		{[]string{"readme", "docs/", "roadmap", "progress", "文档"}, "docs/**"},
		{[]string{"cmd/", "cli", "command", "helper", "go helper"}, "cmd/codex-orchestrator/**"},
		{[]string{"routine", "routines/"}, "routines/**"},
		{[]string{"terminal", "ios", "android", "mobile", "web", "admin"}, "product app surfaces"},
		{[]string{"backend", "api", "server", "cloud", "edge"}, "backend/service surfaces"},
	} {
		if containsAny(lower, entry.markers) {
			hints = append(hints, entry.hint)
		}
	}
	return hints
}

func roadmapSharedResourceHints(lower string) []string {
	hints := []string{}
	for _, entry := range []struct {
		markers []string
		hint    string
	}{
		{[]string{"strings.xml", "localization", "i18n", "translation", "copy deck"}, "localized strings / copy resources"},
		{[]string{"route registry", "navigation", "nav graph", "router", "routes"}, "navigation/route registry"},
		{[]string{"shared protocol", "proto", "api envelope", "contract"}, "shared protocol/API contract"},
		{[]string{"migration", "schema", "database", "db"}, "database schema/migration"},
		{[]string{"dependency injection", "di module", "service registry", "module registry"}, "dependency injection/service registry"},
		{[]string{"config", "feature flag", "settings registry"}, "shared config/feature flags"},
	} {
		if containsAny(lower, entry.markers) {
			hints = append(hints, entry.hint)
		}
	}
	return uniqueSortedStrings(hints)
}

func roadmapCommonRiskHints(lower string) []string {
	hints := []string{}
	for _, entry := range []struct {
		markers []string
		hint    string
	}{
		{[]string{"dto", "field name", "json field", "serialization", "deserialize"}, "DTO/serialization field-name drift"},
		{[]string{"state machine", "transition", "lifecycle", "status enum"}, "state-machine transition coverage"},
		{[]string{"tenant", "store filter", "store id", "scope filter", "multi-tenant"}, "tenant/store scoping filter"},
		{[]string{"cents", "money", "amount", "rounding", "currency"}, "integer cents and currency rounding"},
		{[]string{"nullable", "null", "optional external", "provider field"}, "nullable external/provider field handling"},
		{[]string{"cleanup", "retry", "outbox", "aggregate version", "unique constraint", "idempotent"}, "idempotency and unique-constraint handling"},
	} {
		if containsAny(lower, entry.markers) {
			hints = append(hints, entry.hint)
		}
	}
	return uniqueSortedStrings(hints)
}

func roadmapExternalDependencyHints(lower string) []string {
	hints := []string{}
	for _, entry := range []struct {
		markers []string
		hint    string
	}{
		{[]string{"pax", "printer", "device", "hardware", "terminal"}, "device/hardware"},
		{[]string{"sms", "stripe", "cardpointe", "webhook", "provider"}, "external provider"},
		{[]string{"prod", "production", "pre", "deployment", "release"}, "deployment environment"},
		{[]string{"owner", "human", "manual", "approval", "人工", "确认"}, "human/owner input"},
	} {
		if containsAny(lower, entry.markers) {
			hints = append(hints, entry.hint)
		}
	}
	return hints
}

func renderRoadmapScoreReport(report RoadmapScoreReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# codex-orchestrator roadmap score\n\n")
	fmt.Fprintf(&b, "- status: `%s`\n", report.Status)
	fmt.Fprintf(&b, "- evidenceLabel: `%s`\n", report.EvidenceLabel)
	fmt.Fprintf(&b, "- repo: `%s`\n", report.RepoPath)
	fmt.Fprintf(&b, "- candidates: `%d`\n", report.Summary.TotalCandidates)
	if report.BlockedReason != "" {
		fmt.Fprintf(&b, "- blockedReason: %s\n", report.BlockedReason)
	}
	if len(report.Candidates) > 0 {
		fmt.Fprintf(&b, "\n## Top Candidates\n\n")
		limit := len(report.Candidates)
		if limit > 10 {
			limit = 10
		}
		for _, candidate := range report.Candidates[:limit] {
			fmt.Fprintf(&b, "- `%s` score=%d action=`%s` source=`%s:%d` title=%s\n", candidate.Classification, candidate.Score, candidate.SuggestedAction, candidate.Source, candidate.Line, candidate.Title)
		}
	}
	if len(report.Evidence["blocked"]) > 0 {
		fmt.Fprintf(&b, "\n## Blocked Boundaries\n\n")
		for _, item := range report.Evidence["blocked"] {
			fmt.Fprintf(&b, "- %s\n", item)
		}
	}
	fmt.Fprintf(&b, "\n## Next Action\n\n%s\n", report.NextSuggestedAction)
	return b.String()
}

func cmdRunRoadmapNextTaskSuggesterRoutine(args []string) error {
	fs := flag.NewFlagSet("run-routine roadmap-next-task-suggester", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path to inspect")
	ledgerPath := fs.String("ledger", "", "optional ledger path; defaults to REPO/.codex-orchestrator/ledger.json when present")
	writeReport := fs.String("write-report", "", "write routine report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := runRoadmapNextTaskSuggesterRoutine(*repo, *ledgerPath)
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

func runRoadmapNextTaskSuggesterRoutine(repo string, ledgerPath string) RoutineRunReport {
	report := RoutineRunReport{
		RoutineID: "roadmap-next-task-suggester",
		Status:    "blocked",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Inspected roadmap, routine specs, runnable routines, and repo-local ledger state read-only",
		},
		NeedsHuman:          false,
		BlockedReason:       "",
		NextSuggestedAction: "Fix the blocked roadmap-next-task-suggester precondition, then rerun the routine.",
	}
	repo = expandPath(repo)
	if repo == "" {
		repo = "."
	}
	if info, err := os.Stat(repo); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path does not exist: %s", repo))
		report.BlockedReason = "repository path is missing"
		return report
	} else if !info.IsDir() {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path is not a directory: %s", repo))
		report.BlockedReason = "repository path is not a directory"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Repository exists: "+repo)

	roadmapPath := filepath.Join(repo, "docs", "roadmap.md")
	roadmapData, err := os.ReadFile(roadmapPath)
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not read docs/roadmap.md: "+err.Error())
		report.BlockedReason = "could not inspect roadmap"
		return report
	}
	candidates, err := parseRoadmapNextTaskCandidates(string(roadmapData))
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not derive roadmap task candidates from docs/roadmap.md: "+err.Error())
		report.BlockedReason = "roadmap candidate list is missing or ambiguous"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Roadmap candidate tasks: "+formatRoadmapCandidateNames(candidates))
	report.ActionsTaken = append(report.ActionsTaken, "Parsed roadmap candidate sections from docs/roadmap.md")

	sourcePath := filepath.Join(repo, "cmd", "codex-orchestrator", "main.go")
	sourceData, err := os.ReadFile(sourcePath)
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not read runnable routine source "+sourcePath+": "+err.Error())
		report.BlockedReason = "could not inspect runnable routine source"
		return report
	}
	runnableIDs, err := extractRunnableRoutineIDs(string(sourceData))
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not extract run-routine command surface: "+err.Error())
		report.BlockedReason = "could not inspect run-routine command surface"
		return report
	}
	specIDs, err := collectRoutineSpecIDs(filepath.Join(repo, "routines"))
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not inspect routines directory: "+err.Error())
		report.BlockedReason = "could not inspect routine specs"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Runnable routines from cmd/codex-orchestrator/main.go: "+strings.Join(runnableIDs, ", "))
	report.Evidence["local"] = append(report.Evidence["local"], "Routine specs in routines/: "+strings.Join(specIDs, ", "))
	report.ActionsTaken = append(report.ActionsTaken, "Compared roadmap candidates against local runnable routines and routine specs")

	implemented := knownRoutineNameSet(append(append([]string{}, runnableIDs...), specIDs...))

	var ledger Ledger
	var observationsByTaskID map[string]string
	if resolvedLedger, ok := resolveOptionalLedgerPath(repo, ledgerPath); ok {
		loaded, loadErr := loadLedger(resolvedLedger)
		if loadErr != nil {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not inspect repo-local ledger "+resolvedLedger+": "+loadErr.Error())
			report.BlockedReason = "could not inspect ledger"
			return report
		}
		ledger = loaded
		report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf("Ledger loaded from %s with %d task(s).", resolvedLedger, len(ledger.Tasks)))
		observationsByTaskID = observeTaskStatuses(ledger.Tasks)
		report.ActionsTaken = append(report.ActionsTaken, "Applied ledger task-state filters to roadmap candidates")
	} else {
		report.Evidence["local"] = append(report.Evidence["local"], "Repo-local ledger is absent; active/merged task filter skipped.")
	}

	suggestions := []string{}
	skipped := []string{}
	for _, candidate := range candidates {
		if roadmapCandidateMarkedCompleted(candidate.Name) {
			skipped = append(skipped, fmt.Sprintf("%s: skipped because the roadmap candidate text already marks it completed/done/covered.", candidate.Name))
			continue
		}
		if implemented[normalizeRoadmapKey(candidate.Name)] {
			skipped = append(skipped, fmt.Sprintf("%s: already runnable or already has a routine spec.", candidate.Name))
			continue
		}
		if reason, ok := candidateBlockedByLedger(candidate, ledger.Tasks, observationsByTaskID); ok {
			skipped = append(skipped, fmt.Sprintf("%s: %s", candidate.Name, reason))
			continue
		}
		safe, safetyNote := classifyRoadmapCandidateSafety(candidate.Name)
		if !safe {
			skipped = append(skipped, fmt.Sprintf("%s: deferred because it is not a conservative read-only local task (%s).", candidate.Name, safetyNote))
			continue
		}
		reason := fmt.Sprintf("roadmap still lists %q under %s and it remains unimplemented in local runnable routines/specs", candidate.Name, candidate.Source)
		suggestions = append(suggestions, fmt.Sprintf("local suggestion: %s. reason: %s. safety: %s.", candidate.Name, reason, safetyNote))
	}
	if len(skipped) > 0 {
		report.Evidence["local"] = append(report.Evidence["local"], skipped...)
	}

	if len(suggestions) == 0 {
		report.Status = "passed"
		report.BlockedReason = ""
		report.Evidence["local"] = append(report.Evidence["local"], "No remaining safe read-only roadmap tasks were found after implemented-state and ledger filters.")
		report.NextSuggestedAction = "Safe read-only roadmap queue appears drained; either widen scope to a mutating/network task with explicit approval or update docs/roadmap.md with the next bounded local slice."
		return report
	}

	report.Status = "passed"
	report.BlockedReason = ""
	report.Evidence["local"] = append(report.Evidence["local"], suggestions...)
	report.NextSuggestedAction = primaryRoadmapNextAction(suggestions[0])
	return report
}

func cmdRunBudgetPolicyReportRoutine(args []string) error {
	fs := flag.NewFlagSet("run-routine budget-policy-report", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path to inspect")
	ledgerPath := fs.String("ledger", "", "optional ledger path; defaults to REPO/.codex-orchestrator/ledger.json when present")
	heartbeatReport := fs.String("heartbeat-report", "", "optional heartbeat report path; defaults to REPO/.codex-orchestrator/heartbeat-report.json when present")
	writeReport := fs.String("write-report", "", "write routine report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := runBudgetPolicyReportRoutine(*repo, *ledgerPath, *heartbeatReport)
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

func runBudgetPolicyReportRoutine(repo string, ledgerPath string, heartbeatReportPath string) RoutineRunReport {
	report := RoutineRunReport{
		RoutineID: "budget-policy-report",
		Status:    "blocked",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Inspected roadmap, routine docs, routine specs, optional ledger, and optional heartbeat report read-only",
			"Separated local/static budget metadata and heartbeat warnings from unknown live timing states",
			"Performed no scheduler, priority, worker-control, merge, push, delete, cleanup, or ledger mutation action",
		},
		NeedsHuman:          true,
		BlockedReason:       "",
		NextSuggestedAction: "Fix the blocked budget-policy-report precondition, then rerun the routine.",
	}
	repo = expandPath(repo)
	if repo == "" {
		repo = "."
	}
	if info, err := os.Stat(repo); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path does not exist: %s", repo))
		report.BlockedReason = "repository path is missing"
		return report
	} else if !info.IsDir() {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path is not a directory: %s", repo))
		report.BlockedReason = "repository path is not a directory"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Repository exists: "+repo)

	for _, doc := range []string{filepath.Join("docs", "roadmap.md"), filepath.Join("docs", "routines", "README.md")} {
		data, err := os.ReadFile(filepath.Join(repo, doc))
		if err != nil {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Could not read %s: %v", doc, err))
			report.BlockedReason = "could not inspect budget-policy docs"
			return report
		}
		issues := budgetPolicyBoundaryIssues(doc, string(data))
		if len(issues) > 0 {
			report.Status = "failed"
			report.Evidence["local"] = append(report.Evidence["local"], issues...)
			report.NextSuggestedAction = "Restore review-only budget-policy boundary wording in roadmap/routine docs, then rerun budget-policy-report."
			return report
		}
		report.Evidence["local"] = append(report.Evidence["local"], doc+" preserves budget-policy-report review-only boundary wording.")
	}

	coverage, err := inspectRoutineBudgetCoverage(filepath.Join(repo, "routines"))
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not inspect routines directory: "+err.Error())
		report.BlockedReason = "could not inspect routine specs"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], coverage.summary())
	if len(coverage.MissingMaxRuntime) > 0 || len(coverage.MissingReviewBudget) > 0 {
		report.Evidence["local"] = append(report.Evidence["local"], "Budget metadata gaps are local/static advisory warnings only; this routine did not enforce dispatch eligibility or worker limits.")
	}

	if resolvedLedger, ok := resolveOptionalLedgerPath(repo, ledgerPath); ok {
		ledger, err := loadLedger(resolvedLedger)
		if err != nil {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not inspect repo-local ledger "+resolvedLedger+": "+err.Error())
			report.BlockedReason = "could not inspect optional ledger"
			return report
		}
		summary := summarizeTaskBudgets(ledger.Tasks)
		report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf(
			"Ledger budget metadata summary from %s: tasksWithBudget=%d tasksMissingBudget=%d totalMaxRuntimeMinutes=%d totalReviewBudgetMinutes=%d.",
			resolvedLedger,
			summary.TasksWithBudget,
			summary.TasksMissingBudget,
			summary.TotalMaxRuntimeMinutes,
			summary.TotalReviewBudgetMinutes,
		))
		report.Evidence["blocked"] = append(report.Evidence["blocked"], ledgerUnknownTimingEvidence(ledger.Tasks)...)
	} else {
		report.Evidence["local"] = append(report.Evidence["local"], "Repo-local ledger is absent; task budget metadata inspection skipped.")
	}

	if resolvedHeartbeat, ok := resolveOptionalHeartbeatReportPath(repo, heartbeatReportPath); ok {
		heartbeat, err := loadObserveSummary(resolvedHeartbeat)
		if err != nil {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not inspect heartbeat report "+resolvedHeartbeat+": "+err.Error())
			report.BlockedReason = "could not inspect optional heartbeat report"
			return report
		}
		report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf(
			"Heartbeat budgetSummary from %s: tasksWithBudget=%d tasksMissingBudget=%d routineSpecsWithBudget=%d routineSpecsMissingBudget=%d.",
			resolvedHeartbeat,
			heartbeat.BudgetSummary.TasksWithBudget,
			heartbeat.BudgetSummary.TasksMissingBudget,
			heartbeat.BudgetSummary.RoutineSpecsWithBudget,
			heartbeat.BudgetSummary.RoutineSpecsMissingBudget,
		))
		report.Evidence["local"] = append(report.Evidence["local"], "Heartbeat budgetPressure evidenceLabel: "+emptyDefault(heartbeat.BudgetPressure.EvidenceLabel, "unknown/local-static-missing"))
		if len(heartbeat.BudgetPressure.Warnings) > 0 {
			report.Evidence["local"] = append(report.Evidence["local"], "Heartbeat budgetPressure warnings copied as local/static evidence: "+strings.Join(heartbeat.BudgetPressure.Warnings, " | "))
		} else {
			report.Evidence["local"] = append(report.Evidence["local"], "Heartbeat budgetPressure warnings: none recorded.")
		}
		if heartbeat.BudgetPressure.TasksWithUnknownReviewTime > 0 {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Heartbeat reports %d task(s) with unknown review elapsed time.", heartbeat.BudgetPressure.TasksWithUnknownReviewTime))
		}
	} else {
		report.Evidence["local"] = append(report.Evidence["local"], "Repo-local heartbeat report is absent; heartbeat budgetPressure copy skipped.")
	}

	report.Evidence["blocked"] = append(report.Evidence["blocked"], "Live Codex App session runtime, worker wall-clock state, and human review elapsed time were not available from direct runtime APIs; unknown live timing remains blocked/unknown.")
	report.Evidence["local"] = append(report.Evidence["local"], "No scheduler, priority engine, automatic killing, dispatch enforcement, merge, push, delete, cleanup, or worker-control action was performed.")
	report.Status = "passed"
	report.BlockedReason = ""
	report.NextSuggestedAction = "Review this local/static budget-policy report in Codex App or human review before changing concurrency, dispatch, pause, kill, merge, push, cleanup, or budget-enforcement behavior."
	return report
}

type roadmapCandidate struct {
	Name   string
	Source string
	Line   int
	Kind   string
}

func parseRoadmapNextTaskCandidates(text string) ([]roadmapCandidate, error) {
	lines := strings.Split(text, "\n")
	candidates := []roadmapCandidate{}
	seen := map[string]bool{}
	currentSection := ""
	inV3 := false
	collectV3Candidates := false
	collectRemaining := false
	collectNextPriorities := false
	addCandidate := func(name string, line int, kind string) {
		name = cleanRoadmapCandidateText(name)
		key := normalizeRoadmapKey(name)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		source := currentSection
		if source == "" {
			source = "roadmap"
		}
		candidates = append(candidates, roadmapCandidate{Name: name, Source: source, Line: line, Kind: kind})
	}
	for index, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(trimmed, "## "):
			currentSection = strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			inV3 = strings.Contains(strings.ToLower(currentSection), "v3") && strings.Contains(strings.ToLower(currentSection), "routine")
			collectV3Candidates = false
			collectRemaining = false
			collectNextPriorities = strings.Contains(currentSection, "下一阶段优先级")
			continue
		case strings.HasPrefix(trimmed, "### "):
			collectV3Candidates = false
			collectRemaining = false
			collectNextPriorities = false
			continue
		case inV3 && strings.HasPrefix(trimmed, "候选 routine"):
			collectV3Candidates = true
			collectRemaining = false
			continue
		case trimmed == "剩余：":
			collectRemaining = true
			collectV3Candidates = false
			collectNextPriorities = false
			continue
		case collectNextPriorities && strings.HasPrefix(trimmed, "暂不进入"):
			collectNextPriorities = false
			continue
		}
		if collectV3Candidates {
			if strings.HasPrefix(trimmed, "- ") {
				addCandidate(strings.TrimPrefix(trimmed, "- "), index+1, "v3")
				continue
			}
			if trimmed == "" {
				continue
			}
			collectV3Candidates = false
		}
		if collectRemaining {
			switch {
			case strings.HasPrefix(trimmed, "- "):
				addCandidate(strings.TrimPrefix(trimmed, "- "), index+1, "remaining")
				continue
			case hasNumberedListPrefix(trimmed):
				addCandidate(trimmed[strings.Index(trimmed, ".")+1:], index+1, "remaining")
				continue
			case trimmed == "":
				continue
			default:
				collectRemaining = false
			}
		}
		if collectNextPriorities {
			switch {
			case hasNumberedListPrefix(trimmed):
				addCandidate(trimmed[strings.Index(trimmed, ".")+1:], index+1, "next-priority")
				continue
			case trimmed == "" || strings.HasPrefix(trimmed, "- "):
				continue
			}
		}
	}
	if len(candidates) == 0 {
		return nil, errors.New("no v3 candidates, explicit remaining tasks, or next-stage priorities found")
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		left := roadmapCandidatePriority(candidates[i])
		right := roadmapCandidatePriority(candidates[j])
		if left != right {
			return left < right
		}
		return candidates[i].Line < candidates[j].Line
	})
	return candidates, nil
}

func roadmapCandidatePriority(candidate roadmapCandidate) int {
	switch candidate.Kind {
	case "v3":
		return 0
	case "remaining":
		return 1
	case "next-priority":
		return 2
	default:
		return 3
	}
}

func cleanRoadmapCandidateText(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "- ")
	value = strings.TrimSuffix(value, "；")
	value = strings.TrimSuffix(value, "。")
	value = strings.TrimSuffix(value, ":")
	return strings.TrimSpace(value)
}

func roadmapCandidateMarkedCompleted(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	statusParts := roadmapCandidateStatusParts(value)
	for _, part := range statusParts {
		if roadmapTextSaysCompleted(part) {
			return true
		}
	}
	return roadmapTextSaysCompleted(value)
}

func roadmapCandidateStatusParts(value string) []string {
	parts := []string{}
	for _, sep := range []string{"：", ":", " - ", " -- ", " — ", " – "} {
		if index := strings.Index(value, sep); index >= 0 {
			status := strings.TrimSpace(value[index+len(sep):])
			if status != "" {
				parts = append(parts, status)
			}
		}
	}
	for _, pair := range [][2]string{{"（", "）"}, {"(", ")"}} {
		start := strings.Index(value, pair[0])
		end := strings.LastIndex(value, pair[1])
		if start >= 0 && end > start {
			status := strings.TrimSpace(value[start+len(pair[0]) : end])
			if status != "" {
				parts = append(parts, status)
			}
		}
	}
	return parts
}

func roadmapTextSaysCompleted(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return false
	}
	if containsAnyFold(value, []string{
		"已完成",
		"已经完成",
		"已补",
		"已覆盖",
		"已经覆盖",
		"已具备",
		"已经具备",
		"already completed",
		"already done",
		"already covered",
		"already implemented",
		"has been completed",
		"have been completed",
		"was completed",
		"were completed",
		"is completed",
		"is complete",
		"now complete",
		"completed already",
		"done already",
		"covered already",
	}) {
		return true
	}
	for _, suffix := range []string{" completed", " done", " covered", " implemented", " shipped"} {
		if strings.HasSuffix(value, suffix) {
			return true
		}
	}
	return false
}

func hasNumberedListPrefix(value string) bool {
	if len(value) < 3 {
		return false
	}
	dot := strings.Index(value, ".")
	if dot <= 0 {
		return false
	}
	for _, r := range value[:dot] {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return dot+1 < len(value) && value[dot+1] == ' '
}

func normalizeRoadmapKey(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func formatRoadmapCandidateNames(candidates []roadmapCandidate) string {
	names := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		names = append(names, candidate.Name)
	}
	return strings.Join(names, ", ")
}

func knownRoutineNameSet(values []string) map[string]bool {
	known := map[string]bool{}
	for _, value := range values {
		key := normalizeRoadmapKey(value)
		if key != "" {
			known[key] = true
		}
	}
	return known
}

func resolveOptionalLedgerPath(repo string, explicit string) (string, bool) {
	if strings.TrimSpace(explicit) != "" {
		return explicit, true
	}
	defaultPath := filepath.Join(repo, defaultLedger)
	if _, err := os.Stat(defaultPath); err == nil {
		return defaultPath, true
	}
	return "", false
}

func resolveOptionalHeartbeatReportPath(repo string, explicit string) (string, bool) {
	if strings.TrimSpace(explicit) != "" {
		return explicit, true
	}
	defaultPath := filepath.Join(repo, defaultStateDir, "heartbeat-report.json")
	if _, err := os.Stat(defaultPath); err == nil {
		return defaultPath, true
	}
	return "", false
}

func loadObserveSummary(path string) (ObserveSummary, error) {
	var summary ObserveSummary
	data, err := os.ReadFile(expandPath(path))
	if err != nil {
		return summary, err
	}
	if err := json.Unmarshal(data, &summary); err != nil {
		return summary, err
	}
	return summary, nil
}

func emptyDefault(value string, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func resolveDefaultLedgerPath(repo string, ledgerPath string, ledgerExplicit bool) string {
	if ledgerExplicit {
		return ledgerPath
	}
	repo = expandPath(repo)
	if strings.TrimSpace(repo) == "" {
		repo = "."
	}
	return filepath.Join(repo, defaultLedger)
}

func flagProvided(fs *flag.FlagSet, name string) bool {
	provided := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			provided = true
		}
	})
	return provided
}

func observeTaskStatuses(tasks []Task) map[string]string {
	statuses := map[string]string{}
	for _, task := range tasks {
		statuses[task.ID] = inspectTask(task, 15*time.Minute).Status
	}
	return statuses
}

func candidateBlockedByLedger(candidate roadmapCandidate, tasks []Task, observationsByTaskID map[string]string) (string, bool) {
	candidateKey := normalizeRoadmapKey(candidate.Name)
	if candidateKey == "" {
		return "", false
	}
	for _, task := range tasks {
		if !taskMatchesCandidate(task, candidateKey) {
			continue
		}
		taskStatus := strings.TrimSpace(task.Status)
		observedStatus := strings.TrimSpace(observationsByTaskID[task.ID])
		if isLedgerReservedStatus(taskStatus) || isObservationReservedStatus(observedStatus) {
			reason := fmt.Sprintf("already represented by ledger task %s (status=%s observed=%s)", task.ID, emptyToUnknown(taskStatus), emptyToUnknown(observedStatus))
			return reason, true
		}
	}
	return "", false
}

func taskMatchesCandidate(task Task, candidateKey string) bool {
	for _, value := range []string{task.ID, task.Title, task.Branch} {
		key := normalizeRoadmapKey(value)
		if key == "" {
			continue
		}
		if key == candidateKey || strings.Contains(key, candidateKey) || strings.Contains(candidateKey, key) {
			return true
		}
	}
	return false
}

func isLedgerReservedStatus(status string) bool {
	switch status {
	case "active", "pending-setup", "completed-unreviewed", "merged":
		return true
	default:
		return false
	}
}

func isObservationReservedStatus(status string) bool {
	switch status {
	case "active", "pending-setup", "completed-unreviewed":
		return true
	default:
		return false
	}
}

func classifyRoadmapCandidateSafety(name string) (bool, string) {
	key := normalizeRoadmapKey(name)
	switch {
	case strings.Contains(key, "runtimestatusreport"),
		strings.Contains(key, "statusreport"),
		strings.Contains(key, "statemodel"),
		strings.Contains(key, "worktreestatemodel"),
		strings.Contains(key, "reviewchecklist"),
		strings.Contains(key, "evidencelabellinter"),
		strings.Contains(key, "docsdriftguard"),
		strings.Contains(key, "casestudy"),
		strings.Contains(key, "bootstrapdocs"):
		return true, "it can stay bounded to repo-local docs/spec/ledger analysis without merge, push, release, or session mutation"
	case containsAnyFold(name, []string{"rebase", "merge", "push", "cleanup", "delete", "session", "worker pool", "daemon", "release", "tag", "deploy", "hardware", "payment", "prod", "notification"}):
		return false, "it implies mutating git/release/session/runtime work instead of a local read-only planning or audit slice"
	case strings.Contains(key, "reviewer"),
		strings.Contains(key, "checker"),
		strings.Contains(key, "auditor"),
		strings.Contains(key, "suggester"),
		strings.Contains(key, "budget"),
		strings.Contains(key, "policy"),
		strings.Contains(key, "eval"),
		strings.Contains(key, "ledger"),
		strings.Contains(key, "heartbeat"):
		return true, "it can stay bounded to repo-local docs/spec/ledger analysis without merge, push, release, or session mutation"
	default:
		return false, "it is not clearly a bounded read-only local task"
	}
}

func primaryRoadmapNextAction(suggestion string) string {
	const prefix = "local suggestion: "
	if strings.HasPrefix(suggestion, prefix) {
		suggestion = strings.TrimPrefix(suggestion, prefix)
	}
	if dot := strings.Index(suggestion, "."); dot >= 0 {
		suggestion = suggestion[:dot]
	}
	return suggestion
}
