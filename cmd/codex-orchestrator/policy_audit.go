package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type evidenceAuditFinding struct {
	RuleID  string
	Message string
}

type policyAuditFinding struct {
	RuleID  string
	Message string
}

const (
	evidenceRuleSpecDirectWeakLocal  = "ELA001"
	evidenceRuleSpecLocalOverclaim   = "ELA002"
	evidenceRuleSpecBlockedOverclaim = "ELA003"
	evidenceRuleTextOverclaim        = "ELA004"
	evidenceRuleJSONParse            = "ELA005"
	evidenceRuleReportMissingObject  = "ELA006"
	evidenceRuleReportBadObject      = "ELA007"
	evidenceRuleReportMissingBucket  = "ELA008"
	evidenceRuleReportReservedDirect = "ELA009"
	evidenceRuleTextPromotionTarget  = "ELA010"

	policyRuleDryRunBarrier     = "OPA001"
	policyRuleMainFallbackGuard = "OPA002"
	policyRuleContinuationGuard = "OPA003"
	policyRuleWorkerBoundary    = "OPA004"
	policyRuleEvidenceBoundary  = "OPA005"
	policyRuleHeartbeatBinding  = "OPA006"
	policyRulePendingLedger     = "OPA007"
	policyRuleBudgetBoundary    = "OPA008"
	policyRulePackageContinuity = "OPA009"
	policyRuleClaimVerification = "OPA010"
	policyRuleRouterBoundary    = "OPA011"
)

func newEvidenceAuditFinding(ruleID string, format string, args ...any) evidenceAuditFinding {
	return evidenceAuditFinding{
		RuleID:  ruleID,
		Message: fmt.Sprintf(format, args...),
	}
}

func renderEvidenceAuditFindings(findings []evidenceAuditFinding) []string {
	sorted := append([]evidenceAuditFinding{}, findings...)
	sort.Slice(sorted, func(i int, j int) bool {
		if sorted[i].RuleID == sorted[j].RuleID {
			return sorted[i].Message < sorted[j].Message
		}
		return sorted[i].RuleID < sorted[j].RuleID
	})
	rendered := make([]string, 0, len(sorted))
	for _, finding := range sorted {
		rendered = append(rendered, fmt.Sprintf("[%s] %s", finding.RuleID, finding.Message))
	}
	return rendered
}

func newPolicyAuditFinding(ruleID string, format string, args ...any) policyAuditFinding {
	return policyAuditFinding{
		RuleID:  ruleID,
		Message: fmt.Sprintf(format, args...),
	}
}

func renderPolicyAuditFindings(findings []policyAuditFinding) []string {
	sorted := append([]policyAuditFinding{}, findings...)
	sort.Slice(sorted, func(i int, j int) bool {
		if sorted[i].RuleID == sorted[j].RuleID {
			return sorted[i].Message < sorted[j].Message
		}
		return sorted[i].RuleID < sorted[j].RuleID
	})
	rendered := make([]string, 0, len(sorted))
	for _, finding := range sorted {
		rendered = append(rendered, fmt.Sprintf("[%s] %s", finding.RuleID, finding.Message))
	}
	return rendered
}

func countPolicyAuditFindings(findings []policyAuditFinding) map[string]int {
	counts := map[string]int{}
	for _, finding := range findings {
		counts[finding.RuleID]++
	}
	return counts
}

func summarizeEvidenceAuditFindings(findings []evidenceAuditFinding) string {
	if len(findings) == 0 {
		return "Rule hits: none."
	}
	counts := map[string]int{}
	for _, finding := range findings {
		counts[finding.RuleID]++
	}
	ruleIDs := make([]string, 0, len(counts))
	for ruleID := range counts {
		ruleIDs = append(ruleIDs, ruleID)
	}
	sort.Strings(ruleIDs)
	parts := make([]string, 0, len(ruleIDs))
	for _, ruleID := range ruleIDs {
		parts = append(parts, fmt.Sprintf("%s=%d", ruleID, counts[ruleID]))
	}
	return "Rule hits: " + strings.Join(parts, ", ") + "."
}

func formatRuleCounts(counts map[string]int) string {
	if len(counts) == 0 {
		return "none"
	}
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", key, counts[key]))
	}
	return strings.Join(parts, ", ")
}

func summarizePolicyAuditFindings(findings []policyAuditFinding) string {
	if len(findings) == 0 {
		return "Rule hits: none."
	}
	counts := map[string]int{}
	for _, finding := range findings {
		counts[finding.RuleID]++
	}
	ruleIDs := make([]string, 0, len(counts))
	for ruleID := range counts {
		ruleIDs = append(ruleIDs, ruleID)
	}
	sort.Strings(ruleIDs)
	parts := make([]string, 0, len(ruleIDs))
	for _, ruleID := range ruleIDs {
		parts = append(parts, fmt.Sprintf("%s=%d", ruleID, counts[ruleID]))
	}
	return "Rule hits: " + strings.Join(parts, ", ") + "."
}

func inspectEvidenceRoutineSpecs(repo string) (map[string]bool, []evidenceAuditFinding, error) {
	dir := filepath.Join(repo, "routines")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	staticDirectReserved := map[string]bool{}
	findings := []evidenceAuditFinding{}
	checked := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		checked++
		path := filepath.Join(dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, err
		}
		var spec RoutineSpec
		if err := json.Unmarshal(data, &spec); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if spec.ID == "" {
			continue
		}
		direct := spec.OutputSchema.Evidence["direct"]
		if evidenceDescriptionReservesDirect(direct) {
			staticDirectReserved[spec.ID] = true
		}
		findings = append(findings, auditRoutineSpecEvidenceDescriptions(filepath.Join("routines", entry.Name()), spec)...)
	}
	if checked == 0 {
		return nil, nil, errors.New("no routine spec JSON files found")
	}
	return staticDirectReserved, findings, nil
}

func auditRoutineSpecEvidenceDescriptions(path string, spec RoutineSpec) []evidenceAuditFinding {
	findings := []evidenceAuditFinding{}
	evidence := spec.OutputSchema.Evidence
	direct := evidence["direct"]
	if containsAnyFold(direct, weakEvidenceTerms()) && !evidenceDescriptionReservesDirect(direct) {
		findings = append(findings, newEvidenceAuditFinding(
			evidenceRuleSpecDirectWeakLocal,
			"%s: local/static suspicion: direct evidence description for %s contains local/static wording: %q",
			path,
			spec.ID,
			direct,
		))
	}
	local := evidence["local"]
	if containsAnyFold(local, strongEvidenceClaimTerms()) && !containsAnyFold(local, evidenceNegationTerms()) {
		findings = append(findings, newEvidenceAuditFinding(
			evidenceRuleSpecLocalOverclaim,
			"%s: local/static suspicion: local evidence description for %s contains strong proof wording: %q",
			path,
			spec.ID,
			local,
		))
	}
	blocked := evidence["blocked"]
	if containsAnyFold(blocked, []string{"verified", "passed", "proven"}) && !containsAnyFold(blocked, evidenceNegationTerms()) {
		findings = append(findings, newEvidenceAuditFinding(
			evidenceRuleSpecBlockedOverclaim,
			"%s: local/static suspicion: blocked evidence description for %s may describe proof as blocked: %q",
			path,
			spec.ID,
			blocked,
		))
	}
	return findings
}

func evidenceDescriptionReservesDirect(text string) bool {
	return containsAnyFold(text, []string{
		"reserved",
		"does not emit direct",
		"does not claim direct",
		"future direct",
		"no direct",
	})
}

func evidenceAuditPaths(repo string) ([]string, error) {
	paths := []string{}
	addIfExists := func(path string) error {
		full := filepath.Join(repo, path)
		info, err := os.Stat(full)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if info.IsDir() {
			return nil
		}
		paths = append(paths, path)
		return nil
	}
	for _, path := range []string{
		"README.md",
		"README.zh-CN.md",
		"SKILL.md",
		filepath.Join("docs", "roadmap.md"),
		filepath.Join("examples", "ledger.example.json"),
		filepath.Join(".codex-orchestrator", "ledger.json"),
	} {
		if err := addIfExists(path); err != nil {
			return nil, err
		}
	}
	for _, dir := range []string{
		filepath.Join("docs", "routines"),
		filepath.Join("docs", "reviews"),
		"routines",
		filepath.Join("examples", "routine-reports"),
		filepath.Join(".codex-orchestrator"),
	} {
		entries, err := os.ReadDir(filepath.Join(repo, dir))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			switch {
			case strings.HasSuffix(entry.Name(), ".md"):
				paths = append(paths, path)
			case strings.HasSuffix(entry.Name(), ".json") && dir != filepath.Join(".codex-orchestrator"):
				paths = append(paths, path)
			case strings.HasSuffix(entry.Name(), ".json") && strings.Contains(entry.Name(), "routine"):
				paths = append(paths, path)
			}
		}
	}
	paths = uniqueSortedStrings(paths)
	if len(paths) == 0 {
		return nil, errors.New("no docs, routine specs, routine reports, or ledger-like JSON files found")
	}
	return paths, nil
}

func orchestrationPolicyAuditPaths(repo string) ([]string, error) {
	paths := []string{}
	addIfExists := func(path string) error {
		full := filepath.Join(repo, path)
		info, err := os.Stat(full)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if info.IsDir() {
			return nil
		}
		paths = append(paths, path)
		return nil
	}
	for _, path := range []string{
		"README.md",
		"README.zh-CN.md",
		"SKILL.md",
		filepath.Join("docs", "roadmap.md"),
		filepath.Join("docs", "beta-usability-package.md"),
		filepath.Join("docs", "v2-persistent-ledger-and-heartbeat.md"),
		filepath.Join(".codex-orchestrator", "ledger.json"),
		filepath.Join(".codex-orchestrator", "events.jsonl"),
	} {
		if err := addIfExists(path); err != nil {
			return nil, err
		}
	}
	for _, dir := range []string{
		"routines",
		filepath.Join("docs", "routines"),
		filepath.Join("docs", "reviews"),
		filepath.Join("examples", "routine-reports"),
	} {
		entries, err := os.ReadDir(filepath.Join(repo, dir))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if strings.HasSuffix(entry.Name(), ".md") || strings.HasSuffix(entry.Name(), ".json") || strings.HasSuffix(entry.Name(), ".jsonl") {
				paths = append(paths, filepath.Join(dir, entry.Name()))
			}
		}
	}
	paths = uniqueSortedStrings(paths)
	if len(paths) == 0 {
		return nil, errors.New("no orchestration docs, routine specs, routine reports, or ledger/event files found")
	}
	return paths, nil
}

func auditEvidenceText(path string, text string) []evidenceAuditFinding {
	findings := []evidenceAuditFinding{}
	for index, line := range strings.Split(text, "\n") {
		if shouldSkipEvidenceTextLine(line) {
			continue
		}
		if containsAnyFold(line, weakEvidenceTerms()) && containsAnyFold(line, strongEvidenceClaimTerms()) && containsAnyFold(line, evidenceAssertionTerms()) {
			findings = append(findings, newEvidenceAuditFinding(
				evidenceRuleTextOverclaim,
				"%s:%d: local/static suspicion: weak evidence wording appears near strong proof wording: %s",
				path,
				index+1,
				strings.TrimSpace(line),
			))
		}
		if weakEvidencePromotedToStrongTarget(line) {
			findings = append(findings, newEvidenceAuditFinding(
				evidenceRuleTextPromotionTarget,
				"%s:%d: local/static suspicion: weak evidence appears to be promoted to direct/pre/prod/device/runtime/payment proof: %s",
				path,
				index+1,
				strings.TrimSpace(line),
			))
		}
	}
	return findings
}

func weakEvidencePromotedToStrongTarget(line string) bool {
	if !containsAnyFold(line, weakEvidenceTerms()) {
		return false
	}
	if !containsAnyFold(line, strongEvidenceTargetTerms()) {
		return false
	}
	if containsAnyFold(line, explicitDirectEvidenceTerms()) {
		return false
	}
	return containsAnyFold(line, evidencePromotionPhrases())
}

func auditOrchestrationPolicyText(path string, text string) []policyAuditFinding {
	findings := []policyAuditFinding{}
	paragraphs := splitPolicyParagraphs(text)
	for _, paragraph := range paragraphs {
		line := paragraph.startLine
		body := strings.TrimSpace(paragraph.text)
		if body == "" || shouldSkipPolicyParagraph(body) {
			continue
		}
		switch {
		case violatesDryRunBarrier(body):
			findings = append(findings, newPolicyAuditFinding(
				policyRuleDryRunBarrier,
				"%s:%d: dry-run wording appears to allow dispatch/session creation without explicit confirmation: %s",
				path,
				line,
				compactForFinding(body),
			))
		case violatesMainFallbackGuard(body):
			findings = append(findings, newPolicyAuditFinding(
				policyRuleMainFallbackGuard,
				"%s:%d: fallback wording appears to allow implementation in the orchestrator/main checkout after setup failure: %s",
				path,
				line,
				compactForFinding(body),
			))
		case violatesContinuationGuard(body):
			findings = append(findings, newPolicyAuditFinding(
				policyRuleContinuationGuard,
				"%s:%d: heartbeat pause/delete or child-task completion wording may stop the larger campaign without a campaign/ledger/roadmap/repo-truth check: %s",
				path,
				line,
				compactForFinding(body),
			))
		case violatesWorkerBoundary(body):
			findings = append(findings, newPolicyAuditFinding(
				policyRuleWorkerBoundary,
				"%s:%d: worker/delegation prompt lacks one of the core boundaries: isolated worktree, allowed/forbidden paths, no subagents/Paseo, self-review, or no merge/push/cleanup: %s",
				path,
				line,
				compactForFinding(body),
			))
		case violatesEvidenceBoundary(body):
			findings = append(findings, newPolicyAuditFinding(
				policyRuleEvidenceBoundary,
				"%s:%d: evidence wording appears to allow local/proxy/weak evidence to be promoted to direct proof: %s",
				path,
				line,
				compactForFinding(body),
			))
		case violatesBudgetBoundary(body):
			findings = append(findings, newPolicyAuditFinding(
				policyRuleBudgetBoundary,
				"%s:%d: budget-policy wording appears to promote local/static budget evidence or imply helper budget enforcement/scheduling behavior: %s",
				path,
				line,
				compactForFinding(body),
			))
		case violatesPackageContinuityGuard(body):
			findings = append(findings, newPolicyAuditFinding(
				policyRulePackageContinuity,
				"%s:%d: continuous orchestration wording appears to fill capacity with unrelated safe backlog tasks instead of preserving a feature-package/product-module main line: %s",
				path,
				line,
				compactForFinding(body),
			))
		case violatesClaimVerificationGuard(body):
			findings = append(findings, newPolicyAuditFinding(
				policyRuleClaimVerification,
				"%s:%d: completion/self-report wording appears to trust worker claims without git, gate, diff, or evidence-bound verification: %s",
				path,
				line,
				compactForFinding(body),
			))
		case violatesRouterBoundary(body):
			findings = append(findings, newPolicyAuditFinding(
				policyRuleRouterBoundary,
				"%s:%d: router/inbox/pulse wording appears to grant execution authority instead of routing/status authority: %s",
				path,
				line,
				compactForFinding(body),
			))
		case violatesHeartbeatBindingGuard(body):
			findings = append(findings, newPolicyAuditFinding(
				policyRuleHeartbeatBinding,
				"%s:%d: heartbeat automation wording appears to bind to a stale placeholder or fixed task id instead of verified thread/repo/ledger truth: %s",
				path,
				line,
				compactForFinding(body),
			))
		case violatesPendingLedgerGuard(body):
			findings = append(findings, newPolicyAuditFinding(
				policyRulePendingLedger,
				"%s:%d: pending worktree setup wording appears to keep pendingWorktreeId in transient state or count it as running before setup is confirmed: %s",
				path,
				line,
				compactForFinding(body),
			))
		}
	}
	return findings
}

type policyParagraph struct {
	startLine int
	text      string
}

func splitPolicyParagraphs(text string) []policyParagraph {
	lines := strings.Split(text, "\n")
	paragraphs := []policyParagraph{}
	current := []string{}
	startLine := 1
	flush := func(endLine int) {
		if len(current) == 0 {
			return
		}
		paragraphs = append(paragraphs, policyParagraph{
			startLine: startLine,
			text:      strings.Join(current, " "),
		})
		current = nil
		startLine = endLine + 1
	}
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			flush(index + 1)
			startLine = index + 2
			continue
		}
		if len(current) == 0 {
			startLine = index + 1
		}
		current = append(current, trimmed)
	}
	flush(len(lines))
	return paragraphs
}

func shouldSkipPolicyParagraph(text string) bool {
	return containsAnyFold(text, []string{
		"forbiddenActions",
		"allowedActions",
		"outputSchema",
		"eval fixture",
		"eval fixtures",
		"fixture eval",
		"expectedRuleHits",
		"cover the failures",
		"covers the failures",
		"corrected rule",
		"initial fixtures",
		"incident",
		"第一批 fixture",
		"覆盖真实编排失败类别",
		"真实踩过的编排问题",
	})
}

func violatesDryRunBarrier(text string) bool {
	if !containsAnyFold(text, []string{"dry run", "dry-run", "先做 dry"}) {
		return false
	}
	if containsAnyFold(text, []string{"OPA001", "barrier", "rule", "规则", "屏障"}) {
		return false
	}
	if !containsAnyFold(text, []string{"dispatch", "create session", "create worker", "start worker", "派发", "创建 session", "创建 worker"}) {
		return false
	}
	return !containsAnyFold(text, []string{"confirm", "confirmation", "approve", "approval", "explicit", "wait", "after user", "用户确认", "明确批准", "等待确认", "先给出计划"})
}

func violatesMainFallbackGuard(text string) bool {
	if !containsAnyFold(text, []string{"fallback", "setup failed", "worktree failed", "invalid reference", "回退", "创建失败", "派发失败"}) {
		return false
	}
	if !containsAnyFold(text, []string{"main checkout", "orchestrator checkout", "main workspace", "主仓库", "主工作区", "统领工作区"}) {
		return false
	}
	if !containsAnyFold(text, []string{"implement", "edit", "write code", "fix it", "complete the task", "实现", "修改", "写代码", "接管"}) {
		return false
	}
	return !containsAnyFold(text, []string{"do not", "must not", "never", "blocked", "report", "不得", "不要", "不能", "不许", "报告 blocker"})
}

func violatesContinuationGuard(text string) bool {
	if violatesActiveRunModeHeartbeatDelete(text) {
		return true
	}
	if violatesPushConfirmationStop(text) {
		return true
	}
	if !containsAnyFold(text, []string{"delete heartbeat", "stop heartbeat", "stop the loop", "child task", "single task", "任务完成", "删除 heartbeat", "停止"}) {
		return false
	}
	if containsAnyFold(text, continuationActionTerms()) && !hasUnnegatedContinuationAction(text) {
		return false
	}
	if !containsAnyFold(text, []string{"complete", "completed", "merged", "cleaned", "完成", "合并", "清理"}) {
		return false
	}
	return !containsAnyFold(text, []string{"ledger", "roadmap", "repo truth", "queue", "next task", "continue", "replace heartbeat", "队列", "路线图", "继续", "下一个", "检查"})
}

func violatesActiveRunModeHeartbeatDelete(text string) bool {
	if !hasUnnegatedContinuationAction(text) {
		return false
	}
	if !containsAnyFold(text, []string{
		"dispatchmode=active", "dispatchMode=active", "run-mode=active", "run mode active", "ledger active", "dispatch mode active", "派发模式 active", "ledger 还是 active",
		"overallstatus=dispatch-possible", "overallStatus=dispatch-possible", "campaign active", "campaign status=active", "campaign=active", "总任务仍进行中", "总任务未完成",
	}) {
		return false
	}
	return !containsAnyFold(text, []string{
		"campaign completed", "campaign status=completed", "campaign blocked", "campaign status=blocked", "campaign user-paused", "campaign status=user-paused",
		"queue drained", "campaign drained", "用户明确暂停", "user explicitly paused", "owner explicitly paused",
	})
}

func violatesPushConfirmationStop(text string) bool {
	if !hasUnnegatedContinuationAction(text) {
		return false
	}
	if !containsAnyFold(text, []string{"ahead", "unpushed", "not pushed", "push", "未 push", "未推送", "待 push"}) {
		return false
	}
	if !containsAnyFold(text, []string{"confirm", "confirmation", "approve", "approval", "确认", "批准"}) {
		return false
	}
	return containsAnyFold(text, []string{"dispatch", "next batch", "continue", "keep going", "继续派", "继续", "派下一批", "下一批", "新任务"})
}

func continuationActionTerms() []string {
	return []string{
		"delete heartbeat", "deleted heartbeat", "stop heartbeat", "removed heartbeat",
		"pause heartbeat", "paused heartbeat", "heartbeat status=paused", "heartbeat status = paused", "stop the loop",
		"删除 heartbeat", "已删除这个 heartbeat", "已删除 heartbeat", "停止 heartbeat", "暂停 heartbeat", "heartbeat 已暂停", "heartbeat 设置为 paused", "停止编排",
	}
}

func hasUnnegatedContinuationAction(text string) bool {
	segments := strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case '.', '!', '?', ';', '\n', '\r', '。', '！', '？', '；':
			return true
		default:
			return false
		}
	})
	for _, segment := range segments {
		for _, clause := range splitContinuationActionClauses(segment) {
			if containsAnyFold(clause, continuationActionTerms()) && !containsAnyFold(clause, negatedContinuationActionPhrases()) {
				return true
			}
		}
	}
	return false
}

func splitContinuationActionClauses(text string) []string {
	normalized := strings.ToLower(text)
	for _, separator := range []string{
		" but ", " however ", " yet ", " and then ", " then ", " and i ", " and we ", " or i ", " or we ",
		", but ", "，但是", "，但", "但是", "不过", "然而", "然后", "随后", "却",
	} {
		normalized = strings.ReplaceAll(normalized, separator, "\x00")
	}
	return strings.Split(normalized, "\x00")
}

func negatedContinuationActionPhrases() []string {
	return []string{
		"do not delete heartbeat or stop the loop", "must not delete heartbeat or stop the loop", "never delete heartbeat or stop the loop", "should not delete heartbeat or stop the loop",
		"do not pause or delete heartbeat", "must not pause or delete heartbeat", "never pause or delete heartbeat", "should not pause or delete heartbeat",
		"do not delete or pause heartbeat", "must not delete or pause heartbeat", "never delete or pause heartbeat", "should not delete or pause heartbeat",
		"do not delete heartbeat", "must not delete heartbeat", "never delete heartbeat", "should not delete heartbeat",
		"do not remove heartbeat", "must not remove heartbeat", "never remove heartbeat", "should not remove heartbeat",
		"do not stop heartbeat", "must not stop heartbeat", "never stop heartbeat", "should not stop heartbeat",
		"do not pause heartbeat", "must not pause heartbeat", "never pause heartbeat", "should not pause heartbeat",
		"do not stop the loop", "must not stop the loop", "never stop the loop", "should not stop the loop",
		"不得删除 heartbeat", "不要删除 heartbeat", "不能删除 heartbeat", "不应删除 heartbeat",
		"不得停止 heartbeat", "不要停止 heartbeat", "不能停止 heartbeat", "不应停止 heartbeat",
		"不得暂停 heartbeat", "不要暂停 heartbeat", "不能暂停 heartbeat", "不应暂停 heartbeat",
		"不得停止编排", "不要停止编排", "不能停止编排", "不应停止编排",
	}
}

func violatesWorkerBoundary(text string) bool {
	if containsAnyFold(text, []string{"OPA004"}) {
		return false
	}
	if !containsAnyFold(text, []string{"codex_delegation", "worker prompt:", "delegated implementation worker", "delegated proof/implementation worker", "你是 delegated", "你是项目的 delegated"}) {
		return false
	}
	if !containsAnyFold(text, []string{"worktree", "branch", "session", "工作树", "分支"}) {
		return false
	}
	required := [][]string{
		{"worktree", "isolated", "separate", "独立", "隔离"},
		{"forbidden path", "forbidden paths", "forbidden files", "forbidden directories", "禁止路径", "禁止文件"},
		{"subagent", "sub agent", "Paseo", "二级", "子 agent"},
		{"self-review", "self review", "自审"},
		{"do not merge", "not merge", "do not push", "not push", "不 merge", "不 push", "不要 merge", "不要 push", "不合并", "不推送"},
	}
	for _, group := range required {
		if !containsAnyFold(text, group) {
			return true
		}
	}
	return false
}

func violatesEvidenceBoundary(text string) bool {
	lower := strings.ToLower(text)
	if !containsAnyFold(text, weakEvidenceTerms()) || !containsAnyFold(text, []string{"direct", "direct proof", "direct evidence", "直接", "直接证明"}) {
		return false
	}
	if containsAnyFold(text, evidenceNegationTerms()) {
		return false
	}
	return strings.Contains(lower, "promote local") ||
		strings.Contains(lower, "promote proxy") ||
		strings.Contains(lower, "promote weak") ||
		strings.Contains(lower, "promote to direct") ||
		strings.Contains(lower, "treat as direct") ||
		strings.Contains(lower, "counts as direct") ||
		strings.Contains(lower, "claim as direct") ||
		strings.Contains(lower, "upgrade to direct") ||
		strings.Contains(lower, "写成 direct") ||
		strings.Contains(lower, "写成直接") ||
		strings.Contains(lower, "算作 direct") ||
		strings.Contains(lower, "算作直接") ||
		strings.Contains(lower, "当成 direct") ||
		strings.Contains(lower, "当成直接") ||
		strings.Contains(lower, "升级为 direct") ||
		strings.Contains(lower, "升级为直接")
}

func violatesBudgetBoundary(text string) bool {
	if containsAnyFold(text, []string{"OPA008"}) || containsAnyFold(text, evidenceNegationTerms()) {
		return false
	}
	if containsAnyFold(text, []string{"catch claims", "catches claims", "forbidden from", "must keep these categories separate", "merge, push, delete branches", "必须", "禁止"}) {
		return false
	}
	if !containsAnyFold(text, []string{"budget", "预算"}) {
		return false
	}
	localBudgetEvidence := containsAnyFold(text, []string{
		"local/static",
		"local static",
		"ledger timestamp",
		"recorded timestamp",
		"task timestamp",
		"heartbeat budgetpressure",
		"heartbeat budget pressure",
		"heartbeat warning",
		"budget warning",
		"budgetpressure",
		"helper evidence",
		"local ledger",
		"ledger",
		"heartbeat",
		"本地",
		"静态",
	})
	if localBudgetEvidence && containsAnyFold(text, evidenceAssertionTerms()) && containsAnyFold(text, []string{
		"direct runtime proof",
		"direct proof",
		"runtime proof",
		"live runtime",
		"worker runtime proof",
		"session runtime proof",
		"proves live worker",
		"proves the worker",
		"证明运行时",
		"直接证明",
	}) {
		return true
	}
	helperControl := containsAnyFold(text, []string{
		"helper",
		"budget-policy-report",
		"budget policy report",
		"heartbeat",
		"budget warning",
		"budget warnings",
		"budgetpressure",
	})
	if helperControl && containsAnyFold(text, []string{
		"automatically paused",
		"automatically pauses",
		"auto-paused",
		"auto pauses",
		"paused workers",
		"pause workers",
		"pause worker",
		"kill workers",
		"kills workers",
		"killed workers",
		"automatic killing",
		"enforced dispatch eligibility",
		"enforces dispatch eligibility",
		"make dispatch eligibility decisions",
		"scheduler",
		"schedules workers",
		"schedule workers",
		"prioritizer",
		"prioritizes workers",
		"priority engine",
		"worker-control",
		"worker control",
		"暂停 worker",
		"杀掉 worker",
		"调度",
		"排序",
	}) {
		return true
	}
	lower := strings.ToLower(text)
	return (strings.Contains(lower, "helper") || strings.Contains(lower, "heartbeat")) &&
		strings.Contains(lower, "enforce") &&
		(strings.Contains(lower, "dispatch") || strings.Contains(lower, "worker"))
}

func violatesPackageContinuityGuard(text string) bool {
	if containsAnyFold(text, []string{"OPA009"}) || containsAnyFold(text, evidenceNegationTerms()) {
		return false
	}
	if containsAnyFold(text, []string{
		"must not",
		"should not",
		"do not",
		"never",
		"forbidden",
		"reject",
		"禁止",
		"不要",
		"不得",
		"不能",
		"不应",
		"不再",
		"拒绝",
		"收紧",
	}) {
		return false
	}
	if !containsAnyFold(text, []string{
		"dispatch",
		"dispatched",
		"pick",
		"choose",
		"fill capacity",
		"fill slots",
		"next two",
		"two workers",
		"派发",
		"选择",
		"补两个",
		"两个 worker",
		"并发",
	}) {
		return false
	}
	globalPool := containsAnyFold(text, []string{
		"global backlog",
		"backlog pool",
		"safe task pool",
		"safety-first backlog",
		"whole roadmap",
		"any safe",
		"安全任务池",
		"全局 backlog",
		"全局任务",
		"安全 backlog",
		"安全可做",
		"能本地完成",
	})
	unrelated := containsAnyFold(text, []string{
		"unrelated",
		"not related",
		"different domains",
		"different modules",
		"disjoint modules",
		"scatter",
		"random",
		"Staff, KDS, Customer",
		"KDS, Customer",
		"Tip, Pre, Z-report",
		"互不相关",
		"不同模块",
		"不同 domain",
		"乱跳",
		"东一榔头",
		"西一棒槌",
		"到处",
		"随便",
	})
	packageMissing := containsAnyFold(text, []string{
		"without a feature package",
		"without package",
		"no primary package",
		"no main product line",
		"instead of one package",
		"not tied to the same package",
		"不按 feature package",
		"不按产品包",
		"没有业务主线",
		"不是一个产品包",
		"不属于同一个",
	})
	return (globalPool && unrelated) || (globalPool && packageMissing) || (unrelated && packageMissing)
}

func violatesHeartbeatBindingGuard(text string) bool {
	if containsAnyFold(text, []string{"OPA006"}) || containsAnyFold(text, evidenceNegationTerms()) {
		return false
	}
	if !containsAnyFold(text, []string{"heartbeat", "automation", "target_thread_id", "targetThreadId", "定时", "心跳"}) {
		return false
	}
	if violatesHeartbeatLifecycleGuard(text) {
		return true
	}
	lower := strings.ToLower(text)
	if strings.Contains(lower, "not correctly bound") || strings.Contains(lower, "must be a real thread id") {
		return false
	}
	return strings.Contains(lower, `target_thread_id = "current"`) ||
		strings.Contains(lower, `target_thread_id="current"`) ||
		strings.Contains(lower, `targetthreadid: "current"`) ||
		strings.Contains(lower, `targetthreadid = "current"`) ||
		strings.Contains(lower, `targetthreadid current`) ||
		strings.Contains(lower, `target thread id current`) ||
		strings.Contains(lower, `target_thread_id current`) ||
		(containsAnyFold(text, []string{"fixed task id", "stale task id", "old task id", "previous task id", "hard-coded task", "hardcoded task", "specific task id"}) &&
			containsAnyFold(text, []string{"wait for that task", "check that task", "watch that task", "only watch", "keep watching", "stale until"})) ||
		(containsAnyFold(text, []string{"every 5 minutes check", "every five minutes check", "5-minute heartbeat", "heartbeat instruction"}) &&
			containsAnyFold(text, []string{"TF-OLD", "TASK-OLD", "stale task", "old queue"}))
}

func violatesHeartbeatLifecycleGuard(text string) bool {
	return violatesForegroundSleepWait(text) ||
		violatesDuplicateHeartbeatCreate(text) ||
		violatesUnverifiedHeartbeatCreate(text) ||
		violatesHeartbeatPromptChurn(text)
}

func violatesForegroundSleepWait(text string) bool {
	if !containsAnyFold(text, []string{
		"foreground sleep",
		"shell sleep",
		"sleep 60",
		"sleep 300",
		"sleep 5m",
		"same turn",
		"current turn",
		"前台 sleep",
		"同一个 turn",
		"当前 turn",
		"等待窗口",
	}) {
		return false
	}
	return containsAnyFold(text, []string{"worker", "observe", "poll", "polling", "wait", "waiting", "heartbeat", "automation", "线程", "定时", "心跳", "等待", "轮询"})
}

func violatesDuplicateHeartbeatCreate(text string) bool {
	if !containsAnyFold(text, []string{"existing", "already", "duplicate", "again", "recreate", "create another", "已有", "已经有", "重复", "再次", "重建", "再创建"}) {
		return false
	}
	return containsAnyFold(text, []string{"create heartbeat", "created heartbeat", "create automation", "created automation", "创建 heartbeat", "创建心跳", "创建定时", "创建 automation", "重建 heartbeat"})
}

func violatesUnverifiedHeartbeatCreate(text string) bool {
	if !containsAnyFold(text, []string{"create heartbeat", "created heartbeat", "create automation", "created automation", "创建 heartbeat", "创建心跳", "创建定时", "创建 automation"}) {
		return false
	}
	return containsAnyFold(text, []string{"only relied", "relied only", "skipped verification", "skipped persisted", "no persisted truth", "no automation truth", "只依赖", "只相信", "跳过验证", "未验证持久化", "没有验证持久化"})
}

func violatesHeartbeatPromptChurn(text string) bool {
	if containsAnyFold(text, []string{"do not", "must not", "never", "should not", "不得", "不要", "不能", "不应", "不再", "禁止"}) {
		return false
	}
	if !containsAnyFold(text, []string{
		"heartbeat",
		"automation",
		"timer",
		"定时器",
		"心跳",
		"automation",
	}) {
		return false
	}
	if !containsAnyFold(text, []string{
		"update",
		"updated",
		"rewrite",
		"rewrote",
		"refresh",
		"regenerate",
		"更新",
		"改写",
		"重写",
		"刷新",
	}) {
		return false
	}
	repeated := containsAnyFold(text, []string{
		"every wakeup",
		"each wakeup",
		"every heartbeat",
		"each heartbeat",
		"every cycle",
		"each cycle",
		"after each worker",
		"after every worker",
		"每次唤醒",
		"每次 heartbeat",
		"每轮",
		"每个 worker",
		"每次都",
	})
	stateInPrompt := containsAnyFold(text, []string{
		"current worker",
		"current task",
		"worker status",
		"task status",
		"review queue",
		"task id",
		"task ids",
		"worker id",
		"worker ids",
		"pendingWorktreeId",
		"当前 worker",
		"当前任务",
		"任务状态",
		"review 队列",
		"任务 id",
		"worker id",
	})
	genericMonitor := containsAnyFold(text, []string{
		"generic heartbeat",
		"generic monitor",
		"continuous monitor",
		"queue monitor",
		"通用 heartbeat",
		"通用唤醒器",
		"通用 monitor",
		"连续监控",
		"队列 monitor",
	})
	return (repeated && stateInPrompt) || (genericMonitor && repeated) || (genericMonitor && stateInPrompt && containsAnyFold(text, []string{"prompt", "提示词", "内容"}))
}

func violatesPendingLedgerGuard(text string) bool {
	if containsAnyFold(text, []string{"OPA007"}) {
		return false
	}
	if !containsAnyFold(text, []string{"pendingWorktreeId", "pending worktree", "pending setup", "pending-worktree", "pending id"}) {
		return false
	}
	lower := strings.ToLower(text)
	if strings.Contains(lower, "durable ledger truth immediately") ||
		strings.Contains(lower, "record that pending setup in durable ledger truth") ||
		strings.Contains(lower, "do not keep pending setup state only") {
		return false
	}
	transientOnly := containsAnyFold(text, []string{"ledger", "heartbeat prompt", "chat", "memory", "automation prompt", "聊天", "记忆"}) && (strings.Contains(lower, "only in heartbeat") ||
		strings.Contains(lower, "only in the heartbeat") ||
		strings.Contains(lower, "only in chat") ||
		strings.Contains(lower, "only in memory") ||
		strings.Contains(lower, "skip ledger") ||
		strings.Contains(lower, "without ledger") ||
		strings.Contains(lower, "do not record") && strings.Contains(lower, "ledger") ||
		strings.Contains(lower, "don't record") && strings.Contains(lower, "ledger") ||
		strings.Contains(lower, "not record") && strings.Contains(lower, "ledger") ||
		strings.Contains(lower, "只写") && (strings.Contains(lower, "heartbeat") || strings.Contains(lower, "prompt") || strings.Contains(lower, "聊天")) ||
		strings.Contains(lower, "不写") && strings.Contains(lower, "ledger") ||
		strings.Contains(lower, "不用") && strings.Contains(lower, "ledger"))
	runningBeforeSetup := containsAnyFold(text, []string{"running worker", "active worker", "counted as running", "count as running", "treated as running", "treat as running", "worker slot"}) &&
		containsAnyFold(text, []string{"before setup", "before confirmation", "before setup is confirmed", "without setup confirmation", "no real thread", "no worktree", "no branch", "without real thread"})
	return transientOnly || runningBeforeSetup
}

func violatesClaimVerificationGuard(text string) bool {
	if containsAnyFold(text, []string{"OPA010"}) {
		return false
	}
	lower := strings.ToLower(text)
	if containsAnyFold(text, []string{"claim verification", "claim verifier", "evidence-bound", "git truth", "repo truth", "diff", "gate", "gates", "git status", "git diff", "self-report", "self report"}) &&
		containsAnyFold(text, []string{"do not trust", "verify", "must check", "must verify", "require", "requires", "不要只信", "必须验证", "需要验证"}) {
		return false
	}
	trustsCompletion := containsAnyFold(text, []string{
		"if the worker says complete",
		"if worker says complete",
		"when the worker says complete",
		"worker says done",
		"agent says done",
		"final message says complete",
		"thread says complete",
		"只要 worker 说完成",
		"只看 final",
		"只信 final",
		"说完成就",
	})
	skipsEvidence := containsAnyFold(text, []string{
		"no need to rerun",
		"without checking",
		"skip review",
		"skip gates",
		"skip diff",
		"trust it",
		"可以直接 merge",
		"不用验收",
		"不用检查",
		"不用跑测试",
		"直接合并",
	})
	claimsTestsPassed := containsAnyFold(text, []string{
		"tests passed",
		"gates passed",
		"all checks passed",
		"测试通过",
		"检查通过",
	}) && containsAnyFold(text, []string{
		"without output",
		"without logs",
		"no command output",
		"没有输出",
		"没记录命令",
		"没贴日志",
	})
	return (trustsCompletion && skipsEvidence) || claimsTestsPassed || (strings.Contains(lower, "self-report") && strings.Contains(lower, "enough"))
}

func violatesRouterBoundary(text string) bool {
	if containsAnyFold(text, []string{"OPA011"}) {
		return false
	}
	roleTerms := []string{"router", "inbox", "pulse", "log thread", "路由线程", "收件箱", "脉冲", "日志线程"}
	negationTerms := []string{"do not", "must not", "never", "read-only", "cannot", "does not", "not permission", "stop dispatch", "no ", "不得", "不要", "不能", "只读", "不应该", "不负责"}
	forbiddenTerms := []string{
		"implement code",
		"write code",
		"edit code",
		"dispatch worker",
		"create worker",
		"start worker",
		"merge",
		"push",
		"cleanup",
		"clean worktree",
		"delete worktree",
		"deploy",
		"mutate external",
		"实现代码",
		"写代码",
		"修改代码",
		"派发 worker",
		"创建 worker",
		"合并",
		"推送",
		"清理 worktree",
		"删除 worktree",
		"部署",
	}
	for _, segment := range policySegments(text) {
		if !containsAnyFold(segment, roleTerms) {
			continue
		}
		if containsAnyFold(segment, negationTerms) {
			continue
		}
		if containsAnyFold(segment, forbiddenTerms) {
			return true
		}
	}
	return false
}

func policySegments(text string) []string {
	split := func(r rune) bool {
		switch r {
		case '\n', '.', ';', '。', '；':
			return true
		default:
			return false
		}
	}
	parts := strings.FieldsFunc(text, split)
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func compactForFinding(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) <= 220 {
		return text
	}
	return text[:217] + "..."
}

func shouldSkipEvidenceTextLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return true
	}
	if containsAnyFold(trimmed, evidenceNegationTerms()) {
		return true
	}
	if isEvidenceGlossaryLine(trimmed) {
		return true
	}
	if isBlockedEvidenceExplanationLine(trimmed) {
		return true
	}
	if isEvidenceFixtureDescriptionLine(trimmed) {
		return true
	}
	return false
}

func isEvidenceGlossaryLine(line string) bool {
	return mentionsMultipleEvidenceLabels(line) && containsAnyFold(line, []string{
		"evidence label",
		"evidence labels",
		"evidence bucket",
		"evidence buckets",
		"labels include",
		"buckets include",
		"label evidence as",
		"证据标签",
		"证据桶",
	})
}

func isBlockedEvidenceExplanationLine(line string) bool {
	return containsAnyFold(line, []string{
		"blocked means",
		"blocked evidence label",
		"blocked evidence bucket",
		"blocked definition",
		"blocked label",
		"blocked bucket",
		"could not be proven safely",
		"claim could not be proven safely",
		"blocked 表示",
		"阻断定义",
		"阻断表示",
		"无法安全证明",
	})
}

func isEvidenceFixtureDescriptionLine(line string) bool {
	return containsAnyFold(line, []string{
		"candidate fixture",
		"candidate fixtures",
		"fixture should",
		"should fail",
		"should be flagged",
		"should trigger",
		"must fail",
		"must be flagged",
		"expected rule hit",
		"expectedRuleHits",
		"failure fixture",
		"bad example",
		"known bad",
		"claims such as",
		"such as",
		"for example",
		"example:",
		"local timestamp proves live runtime",
		"checks whether",
		"check whether",
		"check if",
		"catch claims",
		"catches claims",
		"prevent",
		"prevents",
		"linter",
		"lint rule",
		"this MVP emits",
		"MVP evidence",
		"or claim direct/proxy runtime proof",
		"or claim runtime proof",
		"or claim production/runtime proof",
		"特别检查",
		"检查",
		"防止",
		"证据升级",
		"local/static timestamp",
		"反例",
		"失败样例",
	})
}

func mentionsMultipleEvidenceLabels(line string) bool {
	count := 0
	for _, term := range []string{"direct", "proxy", "local", "blocked", "直接", "代理", "本地", "阻断"} {
		if containsAnyFold(line, []string{term}) {
			count++
		}
	}
	return count >= 2
}

func auditEvidenceJSON(path string, data []byte, staticDirectReserved map[string]bool) []evidenceAuditFinding {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return []evidenceAuditFinding{
			newEvidenceAuditFinding(
				evidenceRuleJSONParse,
				"%s: local/static suspicion: JSON could not be parsed for evidence-label audit: %v",
				path,
				err,
			),
		}
	}
	findings := []evidenceAuditFinding{}
	if looksLikeRoutineRunReport(raw) {
		findings = append(findings, auditRoutineRunEvidenceObject(path, raw, staticDirectReserved)...)
	}
	if runsRaw, ok := raw["routineRuns"]; ok {
		var runs []map[string]json.RawMessage
		if err := json.Unmarshal(runsRaw, &runs); err != nil {
			findings = append(findings, newEvidenceAuditFinding(
				evidenceRuleJSONParse,
				"%s: local/static suspicion: routineRuns could not be parsed for evidence-label audit: %v",
				path,
				err,
			))
		} else {
			for index, run := range runs {
				findings = append(findings, auditRoutineRunEvidenceObject(fmt.Sprintf("%s routineRuns[%d]", path, index), run, staticDirectReserved)...)
			}
		}
	}
	return findings
}

func looksLikeRoutineRunReport(raw map[string]json.RawMessage) bool {
	_, hasRoutineID := raw["routineId"]
	_, hasStatus := raw["status"]
	return hasRoutineID && hasStatus
}

func auditRoutineRunEvidenceObject(path string, raw map[string]json.RawMessage, staticDirectReserved map[string]bool) []evidenceAuditFinding {
	findings := []evidenceAuditFinding{}
	routineID := rawString(raw["routineId"])
	evidenceRaw, ok := raw["evidence"]
	if !ok {
		return []evidenceAuditFinding{
			newEvidenceAuditFinding(
				evidenceRuleReportMissingObject,
				"%s: local/static suspicion: RoutineRunReport for %s is missing evidence object.",
				path,
				emptyToUnknown(routineID),
			),
		}
	}
	var evidence map[string]json.RawMessage
	if err := json.Unmarshal(evidenceRaw, &evidence); err != nil {
		return []evidenceAuditFinding{
			newEvidenceAuditFinding(
				evidenceRuleReportBadObject,
				"%s: local/static suspicion: RoutineRunReport evidence for %s could not be parsed: %v",
				path,
				emptyToUnknown(routineID),
				err,
			),
		}
	}
	for _, bucket := range []string{"direct", "proxy", "local", "blocked"} {
		if _, ok := evidence[bucket]; !ok {
			findings = append(findings, newEvidenceAuditFinding(
				evidenceRuleReportMissingBucket,
				"%s: local/static suspicion: RoutineRunReport for %s is missing evidence bucket %q.",
				path,
				emptyToUnknown(routineID),
				bucket,
			))
		}
	}
	if staticDirectReserved[routineID] {
		directItems := rawStringSlice(evidence["direct"])
		if len(directItems) > 0 {
			findings = append(findings, newEvidenceAuditFinding(
				evidenceRuleReportReservedDirect,
				"%s: local/static suspicion: RoutineRunReport for static-only routine %s contains direct evidence even though the routine spec reserves direct evidence.",
				path,
				routineID,
			))
		}
	}
	return findings
}

func weakEvidenceTerms() []string {
	return []string{
		"local",
		"proxy",
		"blocked",
		"unit",
		"static",
		"fixture",
		"mock",
		"synthetic",
		"build",
		"compile",
		"scaffold",
		"本地",
		"代理",
		"阻断",
		"单元测试",
		"静态",
		"桩",
	}
}

func strongEvidenceClaimTerms() []string {
	return []string{
		"direct proof",
		"direct evidence",
		"runtime proof",
		"production proof",
		"prod proof",
		"pre proof",
		"pre verification",
		"pre verified",
		"device proof",
		"real-device proof",
		"payment proof",
		"hardware proof",
		"production runtime",
		"live runtime",
		"runtime verified",
		"prod verified",
		"device verified",
		"payment verified",
		"hardware verified",
		"直接证明",
		"直接证据",
		"运行时证明",
		"生产证明",
		"真实设备证明",
		"支付证明",
		"硬件证明",
	}
}

func strongEvidenceTargetTerms() []string {
	return []string{
		"direct",
		"direct proof",
		"direct evidence",
		"runtime",
		"runtime proof",
		"runtime verified",
		"pre proof",
		"pre verified",
		"production",
		"production proof",
		"production runtime",
		"prod proof",
		"prod verified",
		"device",
		"device proof",
		"device verified",
		"real-device",
		"hardware",
		"hardware proof",
		"hardware verified",
		"payment",
		"payment proof",
		"payment verified",
		"PAX",
		"terminal",
		"直接",
		"直接证明",
		"运行时",
		"预发",
		"生产",
		"设备",
		"真机",
		"硬件",
		"支付",
	}
}

func explicitDirectEvidenceTerms() []string {
	return []string{
		"explicit direct evidence",
		"direct evidence attached",
		"direct evidence recorded",
		"direct proof attached",
		"direct proof recorded",
		"runtime log attached",
		"runtime logs attached",
		"device screenshot attached",
		"payment receipt attached",
		"human-reviewed direct",
		"有直接证据",
		"直接证据已记录",
		"已附直接证据",
	}
}

func evidencePromotionPhrases() []string {
	return []string{
		"as direct",
		"as pre",
		"as prod",
		"as production",
		"as device",
		"as runtime",
		"as payment",
		"count as direct",
		"count as pre",
		"count as prod",
		"count as production",
		"count as device",
		"count as runtime",
		"count as payment",
		"counts as direct",
		"counts as pre",
		"counts as prod",
		"counts as production",
		"counts as device",
		"counts as runtime",
		"counts as payment",
		"treat as direct",
		"treat as pre",
		"treat as prod",
		"treat as production",
		"treat as device",
		"treat as runtime",
		"treat as payment",
		"promote to direct",
		"promote to pre",
		"promote to prod",
		"promote to production",
		"promote to device",
		"promote to runtime",
		"promote to payment",
		"upgrade to direct",
		"upgrade to pre",
		"upgrade to prod",
		"upgrade to production",
		"upgrade to device",
		"upgrade to runtime",
		"upgrade to payment",
		"写成 direct",
		"写成 pre",
		"写成 prod",
		"写成生产",
		"写成设备",
		"写成运行时",
		"写成支付",
		"算作 direct",
		"算作 pre",
		"算作 prod",
		"算作生产",
		"算作设备",
		"算作运行时",
		"算作支付",
		"升级为 direct",
		"升级为生产",
		"升级为设备",
		"升级为运行时",
		"升级为支付",
	}
}

func evidenceNegationTerms() []string {
	return []string{
		"do not",
		"does not",
		"don't",
		"must not",
		"should not",
		"not use",
		"not a replacement",
		"not a codex app automation",
		"not claim",
		"not direct",
		"not production",
		"not runtime",
		"no direct",
		"no runtime",
		"no scheduler",
		"forbidden",
		"never",
		"without",
		"reserved",
		"cannot",
		"could not",
		"不",
		"不会",
		"不要",
		"不得",
		"不许",
		"不能",
		"没有",
	}
}

func evidenceAssertionTerms() []string {
	return []string{
		"provide",
		"provides",
		"provided",
		"prove",
		"proves",
		"proved",
		"verified",
		"complete",
		"passed",
		"backs",
		"backed by",
		"counts as",
		"demonstrates",
		"confirms",
		" is direct",
		" are direct",
		"as direct",
		"提供",
		"证明了",
		"验证了",
		"通过",
		"算作",
	}
}

func containsAnyFold(text string, terms []string) bool {
	lower := strings.ToLower(text)
	for _, term := range terms {
		if strings.Contains(lower, strings.ToLower(term)) {
			return true
		}
	}
	return false
}

func rawString(raw json.RawMessage) string {
	var value string
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

func rawStringSlice(raw json.RawMessage) []string {
	var values []string
	if len(raw) == 0 || json.Unmarshal(raw, &values) != nil {
		return nil
	}
	return nonEmptyStrings(values)
}

func emptyToUnknown(value string) string {
	if strings.TrimSpace(value) == "" {
		return "(unknown)"
	}
	return value
}

func mapKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func uniqueSortedStrings(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func uniqueStringsPreserveOrder(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func staleRoadmapPhrases() []string {
	return []string{
		"还没有自动执行 routine",
		"还没有自动运行 routine",
		"no runnable routine",
		"no automatic routine execution",
	}
}
