package main

import (
	"fmt"
	"sort"
	"strings"
)

func statusAtAGlanceLines(summary ObserveSummary) []string {
	progress := buildHumanProgressSummary(summary)
	lines := []string{}
	lines = append(lines, "当前状态: "+progress.Headline)
	lines = append(lines, "当前主线: "+progress.CurrentLane)
	lines = append(lines, "派发模式: "+humanDispatchModeExplanation(summary.DispatchMode))
	if summary.Campaign != nil {
		lines = append(lines, fmt.Sprintf("总任务: %s（%s，剩余 package=%d）", summary.Campaign.ID, summary.Campaign.Status, len(summary.Campaign.RemainingPackages)))
	}
	lines = append(lines, fmt.Sprintf("heartbeat 暂停门禁: allowed=%t；%s", summary.CampaignPause.Allowed, summary.CampaignPause.Reason))
	if summary.DispatchNote != "" {
		lines = append(lines, "最新用户意图: "+summary.DispatchNote)
	}
	if len(progress.CurrentWork) > 0 {
		lines = append(lines, "正在跑: "+strings.Join(progress.CurrentWork, "；"))
	}
	if len(progress.Completed) > 0 {
		lines = append(lines, "最近完成: "+strings.Join(progress.Completed, "；"))
	}
	lines = append(lines, "需要你处理: "+progress.HumanAction)
	lines = append(lines, "下一步: "+progress.NextStep)
	if progress.HeartbeatNote != "" {
		lines = append(lines, progress.HeartbeatNote)
	}
	if len(progress.Risks) > 0 {
		lines = append(lines, "边界: "+strings.Join(progress.Risks, "；"))
	}
	return lines
}

func buildHumanProgressSummary(summary ObserveSummary) humanProgressSummary {
	progress := humanProgressSummary{
		Headline:    "正常运行，不需要你操作",
		StatusClass: "ok",
		CurrentLane: currentLaneName(summary),
		HumanAction: "无。",
		NextStep:    "等待下一次状态刷新；统领会按当前功能包继续处理。",
	}
	// Attention priority: local repo state, missed heartbeat, blocked/review/cleanup
	// pressure, active work, then idle states. Later critical states intentionally
	// override earlier informational states.
	hasRepoAttention := summary.Integration.Error != "" ||
		summary.Integration.Dirty ||
		(summary.HeartbeatStatus != nil && summary.HeartbeatStatus.Status == "missed")
	hasWorkerPressure := summary.ReviewPressure.Blocked > 0 ||
		summary.ReviewPressure.ReviewNeeded > 0 ||
		summary.ReviewPressure.CleanupNeeded > 0 ||
		summary.ReviewPressure.Active > 0 ||
		summary.ReviewPressure.PendingSetup > 0
	if summary.Integration.Error != "" {
		progress.Headline = "需要先处理本地状态"
		progress.StatusClass = "bad"
		progress.HumanAction = "需要统领先确认 repo 状态；不要派发或合并。"
		progress.NextStep = "修复或解释 git 状态检查失败，再恢复编排。"
	} else if summary.Integration.Dirty {
		progress.Headline = "本地有未分类改动"
		progress.StatusClass = "warn"
		progress.HumanAction = "通常不需要你；统领应先分类未提交变化。"
		progress.NextStep = "先区分业务代码改动、本地编排状态和生成文件，再决定是否继续。"
	}
	if summary.HeartbeatStatus != nil && summary.HeartbeatStatus.Status == "missed" {
		progress.Headline = "heartbeat 可能漏跑"
		progress.StatusClass = "warn"
		progress.HeartbeatNote = humanHeartbeatMissedLine(summary.HeartbeatStatus)
		progress.Risks = append(progress.Risks, "heartbeat 漏跑只是 local/static 监控信号，不能证明 Codex App 具体失败原因。")
	}
	if summary.ReviewPressure.Blocked > 0 {
		progress.Headline = "有阻塞需要处理"
		progress.StatusClass = "bad"
		progress.HumanAction = fmt.Sprintf("有 %d 个阻塞项；如果涉及设备、账号、部署或产品决策，需要你处理。", summary.ReviewPressure.Blocked)
		progress.NextStep = "先处理阻塞项，不要派发无关任务。"
	} else if summary.ReviewPressure.ReviewNeeded > 0 {
		progress.Headline = "有 worker 等待验收"
		progress.StatusClass = "warn"
		progress.HumanAction = "不需要你；统领应验收 completed worker 的 diff、gates、docs 和 evidence label。"
		progress.NextStep = "验收通过后 merge/push/cleanup；失败则标 blocked。"
	} else if summary.ReviewPressure.CleanupNeeded > 0 {
		progress.Headline = "有已收口任务待清理"
		progress.StatusClass = "warn"
		progress.HumanAction = "不需要你；统领应清理已验收的 worktree/branch。"
		progress.NextStep = "完成 cleanup 后刷新 ledger/status。"
	} else if summary.ReviewPressure.Active > 0 || summary.ReviewPressure.PendingSetup > 0 {
		progress.NextStep = "等待当前 worker 产出或下一次 heartbeat 刷新；不要为了填满并发槽派无关模块任务。"
	} else if !hasRepoAttention && !hasWorkerPressure && normalizedDispatchMode(summary.DispatchMode) == "drain" {
		progress.Headline = "队列已停，不再派发"
		progress.StatusClass = "ok"
		progress.NextStep = "run-mode=drain 且没有活动、待审、阻塞或待清理 worker；保持收口状态，除非用户恢复 active。"
	} else if !hasRepoAttention && !hasWorkerPressure && normalizedDispatchMode(summary.DispatchMode) == "paused" {
		progress.Headline = "编排已暂停"
		progress.StatusClass = "warn"
		progress.NextStep = "run-mode=paused；不要验收推进或派发新 worker，除非用户明确恢复。"
	} else if !hasRepoAttention && !hasWorkerPressure && summary.JobSummary.Total == 0 {
		progress.Headline = "当前空闲"
		progress.StatusClass = ""
		progress.NextStep = "没有记录中的 worker；需要先建立 feature package 和任务队列。"
	} else if !hasRepoAttention && !hasWorkerPressure {
		progress.Headline = "当前没有活动 worker"
		progress.StatusClass = "ok"
		progress.NextStep = humanNextAction(summary)
	}
	if summary.Campaign != nil && summary.Campaign.Status == "active" && !hasRepoAttention && !hasWorkerPressure {
		progress.Headline = "当前 package 已收口，总任务仍进行中"
		progress.StatusClass = "warn"
		progress.NextStep = summary.CampaignPause.NextAction
		if normalizedDispatchMode(summary.DispatchMode) == "paused" {
			progress.Headline = "总任务未完成但编排已暂停"
			progress.StatusClass = "bad"
			progress.HumanAction = "统领应恢复 campaign 控制面，或记录明确的用户暂停/真实 blocker；不得宣称总任务完成。"
		}
	}
	progress.Completed = humanCompletedLines(summary)
	progress.CurrentWork = humanCurrentWorkLines(summary)
	if len(progress.CurrentWork) == 0 && (summary.ReviewPressure.Active > 0 || summary.ReviewPressure.PendingSetup > 0) {
		progress.CurrentWork = append(progress.CurrentWork, fmt.Sprintf("active=%d，pending setup=%d，等待下一次状态刷新。", summary.ReviewPressure.Active, summary.ReviewPressure.PendingSetup))
	}
	progress.Risks = append(progress.Risks, humanRiskLines(summary)...)
	progress.Risks = uniqueSortedStrings(progress.Risks)
	return progress
}

func currentLaneName(summary ObserveSummary) string {
	if row, ok := currentPackageLane(summary.PackageSummary); ok {
		name := humanIdentifier(row.ID)
		if row.TaskCount > 0 {
			return fmt.Sprintf("%s（%d 个任务，%s）", name, row.TaskCount, humanStatusLabel(row.Status))
		}
		return name
	}
	if summary.JobSummary.Total > 0 {
		return "未归入功能包的任务队列"
	}
	return "暂无功能包"
}

func currentPackageLane(summary PackageSummary) (PackageStatusItem, bool) {
	if summary.CurrentLane != nil {
		return *summary.CurrentLane, true
	}
	return selectCurrentPackageLane(summary.Rows)
}

func selectCurrentPackageLane(rows []PackageStatusItem) (PackageStatusItem, bool) {
	if len(rows) == 0 {
		return PackageStatusItem{}, false
	}
	preferred := []string{"active", "blocked", "cleanup-needed", "attention-needed", "review-needed", "review-only", "cleaned"}
	for _, status := range preferred {
		var candidates []PackageStatusItem
		for _, row := range rows {
			if row.Status == status {
				candidates = append(candidates, row)
			}
		}
		if len(candidates) == 0 {
			continue
		}
		sort.Slice(candidates, func(i, j int) bool {
			if candidates[i].LatestUpdatedAt != candidates[j].LatestUpdatedAt {
				return candidates[i].LatestUpdatedAt > candidates[j].LatestUpdatedAt
			}
			return candidates[i].ID < candidates[j].ID
		})
		return candidates[0], true
	}
	return rows[0], true
}

func humanCompletedLines(summary ObserveSummary) []string {
	lines := []string{}
	for _, item := range summary.RuntimeStatus.RecentMergedOrCleaned {
		if len(lines) >= 5 {
			break
		}
		name := humanTaskName(item.Title, item.ID)
		status := humanStatusLabel(item.ObservedStatus)
		lines = append(lines, fmt.Sprintf("%s：%s", name, status))
	}
	if len(lines) == 0 && summary.JobSummary.Total > 0 {
		lines = append(lines, "本轮状态页里没有最近合并或清理的 worker。")
	}
	return lines
}

func humanCurrentWorkLines(summary ObserveSummary) []string {
	lines := []string{}
	for _, item := range summary.RuntimeStatus.ActiveWorkers {
		lines = append(lines, humanWorkLine(item))
	}
	for _, item := range summary.RuntimeStatus.PendingSetup {
		lines = append(lines, humanWorkLine(item))
	}
	for _, item := range summary.RuntimeStatus.CompletedUnreviewed {
		lines = append(lines, humanWorkLine(item))
	}
	for _, item := range summary.RuntimeStatus.Blockers {
		lines = append(lines, humanWorkLine(item))
	}
	for _, item := range summary.RuntimeStatus.CleanupNeeded {
		lines = append(lines, humanWorkLine(item))
	}
	if len(lines) > 6 {
		lines = append(lines[:6], fmt.Sprintf("还有 %d 个状态项在机器详情里。", len(lines)-6))
	}
	return lines
}

func humanWorkLine(item RuntimeStatusItem) string {
	name := humanTaskName(item.Title, item.ID)
	status := humanStatusLabel(item.ObservedStatus)
	note := humanObservationNote(item)
	if note != "" {
		return fmt.Sprintf("%s：%s，%s", name, status, note)
	}
	return fmt.Sprintf("%s：%s", name, status)
}

func humanObservationNote(item RuntimeStatusItem) string {
	if item.State.Diff == "clean-no-task-commit" || strings.Contains(strings.ToLower(item.Note), "no commits after basecommit") {
		return "worker 已创建，但还没有可验收 commit"
	}
	if item.Note != "" {
		return item.Note
	}
	if item.Action != "" && item.Action != "quiet" {
		return item.Action
	}
	return ""
}

func humanHeartbeatMissedLine(status *HeartbeatStatus) string {
	if status == nil {
		return ""
	}
	parts := []string{"heartbeat 可能漏跑"}
	if status.Gap != "" {
		parts = append(parts, "gap="+status.Gap)
	}
	if status.EstimatedMissedRuns > 0 {
		parts = append(parts, fmt.Sprintf("estimatedMissedRuns=%d", status.EstimatedMissedRuns))
	}
	if status.MissedAfter != "" {
		parts = append(parts, "threshold="+status.MissedAfter)
	}
	return strings.Join(parts, "，") + "。"
}

func humanRiskLines(summary ObserveSummary) []string {
	lines := []string{}
	if summary.Integration.StateDirOnly {
		lines = append(lines, defaultStateDir+"/ 有本地编排状态变化；这不等同于业务代码 dirty。")
	}
	switch normalizedDispatchMode(summary.DispatchMode) {
	case "drain":
		lines = append(lines, "run-mode=drain：即使 raw availableSlots 大于 0，也不应该继续派发新 worker。")
	case "paused":
		lines = append(lines, "run-mode=paused：availableSlots 只是机器状态，不代表可以派发。")
	}
	if summary.RuntimeStatus.EvidenceLabel != "" {
		if summary.RuntimeStatus.EvidenceLabel == "local/static" {
			lines = append(lines, "当前状态页证据是 local/static，不是 direct/pre/prod/device proof。")
		} else {
			lines = append(lines, fmt.Sprintf("当前状态页证据标签是 %s；不要自动把它当成 direct/pre/prod/device proof。", summary.RuntimeStatus.EvidenceLabel))
		}
	}
	if summary.ProjectMap.Status == "missing" {
		lines = append(lines, "缺少 project map；首次编排前最好补一份项目地图。")
	}
	if summary.ThreadMap.Status == "missing" {
		lines = append(lines, "缺少 thread map；多线程长期编排前最好补一份 Router/Inbox/Pulse/Project Orchestrator 线程地图。")
	}
	if summary.Concepts.Status == "missing" {
		lines = append(lines, "缺少 concepts；长期编排前最好补一份项目术语、稳定规则、历史决策和坑点的概念库。")
	}
	if summary.Inbox.Status == "missing" {
		lines = append(lines, "缺少 inbox；外部反馈、issue、review 和运行观察最好先进入收件箱，再由 Router/统领分类。")
	}
	if summary.PackageLaneGuard.Status == "warning" || summary.PackageLaneGuard.Status == "blocked" {
		lines = append(lines, "主线保护提示："+summary.PackageLaneGuard.RecommendedAction)
		lines = append(lines, summary.PackageLaneGuard.Warnings...)
	}
	if summary.Preflight != nil && summary.Preflight.Status != "ready" {
		lines = append(lines, "preflight="+summary.Preflight.Status+"："+summary.Preflight.Summary)
	}
	if summary.Integration.Dirty {
		lines = append(lines, "集成区有未提交变化，派发/合并前需要分类。")
	}
	if summary.BudgetPressure.TasksExceeded > 0 || summary.BudgetPressure.TasksNearLimit > 0 {
		lines = append(lines, fmt.Sprintf("有任务接近或超过预算：near=%d exceeded=%d。", summary.BudgetPressure.TasksNearLimit, summary.BudgetPressure.TasksExceeded))
	}
	return lines
}

func humanNextAction(summary ObserveSummary) string {
	if row, ok := currentPackageLane(summary.PackageSummary); ok {
		if row.CloseoutStatus == "candidate-closed" && row.CloseoutNextAction != "" {
			return row.CloseoutNextAction
		}
		if row.CloseoutStatus == "review-needed" && row.CloseoutNextAction != "" {
			return row.CloseoutNextAction
		}
		if row.NextSuggestedAction != "" {
			return row.NextSuggestedAction
		}
	}
	if len(summary.RecommendedActions) > 0 {
		return summary.RecommendedActions[0]
	}
	return "根据当前产品包选择下一步，不要从全局 backlog 随机抓无关任务。"
}

func hasOpenWorkerPressure(pressure ReviewPressure) bool {
	return pressure.Active > 0 ||
		pressure.PendingSetup > 0 ||
		pressure.ReviewNeeded > 0 ||
		pressure.Blocked > 0 ||
		pressure.CleanupNeeded > 0 ||
		pressure.Stale > 0
}

func humanStatusLabel(status string) string {
	switch status {
	case "active":
		return "进行中"
	case "pending-setup":
		return "等待 worktree 创建"
	case "completed-unreviewed", "review-needed":
		return "等待验收"
	case "blocked":
		return "阻塞"
	case "cleanup-needed":
		return "待清理"
	case "merged":
		return "已合并"
	case "cleaned", "released":
		return "已收口"
	case "stale-needs-inspection", "stale":
		return "停滞待查"
	case "attention-needed":
		return "需要关注"
	case "quiet":
		return "安静等待"
	default:
		if status == "" {
			return "状态未知"
		}
		return status
	}
}

func renderSummary(summary ObserveSummary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# codex-orchestrator heartbeat\n\n")
	fmt.Fprintf(&b, "## 当前进度\n\n")
	progress := buildHumanProgressSummary(summary)
	fmt.Fprintf(&b, "- 当前状态: %s\n", progress.Headline)
	fmt.Fprintf(&b, "- 当前主线: %s\n", progress.CurrentLane)
	fmt.Fprintf(&b, "- 派发模式: %s\n", humanDispatchModeExplanation(summary.DispatchMode))
	fmt.Fprintf(&b, "- 需要你处理: %s\n", progress.HumanAction)
	fmt.Fprintf(&b, "- 下一步: %s\n", progress.NextStep)
	if progress.HeartbeatNote != "" {
		fmt.Fprintf(&b, "- heartbeat 漏跑提示: %s\n", progress.HeartbeatNote)
	}
	if len(progress.Completed) > 0 {
		fmt.Fprintf(&b, "\n### 已经完成\n\n")
		for _, line := range progress.Completed {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	if len(progress.CurrentWork) > 0 {
		fmt.Fprintf(&b, "\n### 正在跑 / 待处理\n\n")
		for _, line := range progress.CurrentWork {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	if len(progress.Risks) > 0 {
		fmt.Fprintf(&b, "\n### 风险边界\n\n")
		for _, line := range progress.Risks {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	fmt.Fprintf(&b, "\n## Machine Summary\n\n")
	fmt.Fprintf(&b, "- observedAt: `%s`\n", summary.ObservedAt)
	fmt.Fprintf(&b, "- overallStatus: `%s`\n", summary.OverallStatus)
	fmt.Fprintf(&b, "- ledger: `%s`\n", summary.Ledger)
	fmt.Fprintf(&b, "- projectRoot: `%s`\n", summary.ProjectRoot)
	fmt.Fprintf(&b, "- defaultBranch: `%s`\n", summary.DefaultBranch)
	fmt.Fprintf(&b, "- dispatchMode: `%s`\n", summary.DispatchMode)
	fmt.Fprintf(&b, "- dispatchModeLabel: `%s`\n", humanDispatchModeLabel(summary.DispatchMode))
	if summary.Campaign != nil {
		fmt.Fprintf(&b, "- campaignId: `%s`\n", summary.Campaign.ID)
		fmt.Fprintf(&b, "- campaignStatus: `%s`\n", summary.Campaign.Status)
		fmt.Fprintf(&b, "- campaignRemainingPackages: `%d`\n", len(summary.Campaign.RemainingPackages))
	}
	fmt.Fprintf(&b, "- campaignPauseAllowed: `%t`\n", summary.CampaignPause.Allowed)
	fmt.Fprintf(&b, "- campaignPauseReason: %s\n", summary.CampaignPause.Reason)
	if summary.DispatchNote != "" {
		fmt.Fprintf(&b, "- latestUserOverride: %s\n", summary.DispatchNote)
	}
	fmt.Fprintf(&b, "- dispatchRecommended: `%t`\n", summary.DispatchRecommendation.Recommended)
	fmt.Fprintf(&b, "- dispatchCapacityOnly: `%t`\n", summary.DispatchRecommendation.CapacityOnly)
	if summary.DispatchRecommendation.CapacityWarning != "" {
		fmt.Fprintf(&b, "- dispatchCapacityWarning: %s\n", summary.DispatchRecommendation.CapacityWarning)
	}
	if summary.DispatchRecommendation.Reason != "" {
		fmt.Fprintf(&b, "- dispatchReason: %s\n", summary.DispatchRecommendation.Reason)
	}
	if summary.Reconciliation != nil {
		fmt.Fprintf(&b, "- observeReconciliation: `%s` updated=`%d`\n", summary.Reconciliation.Status, summary.Reconciliation.Updated)
		for _, action := range summary.Reconciliation.Actions {
			fmt.Fprintf(&b, "  - %s\n", action)
		}
	}
	if summary.DispatchRecommendation.NextAction != "" {
		fmt.Fprintf(&b, "- dispatchNextAction: %s\n", summary.DispatchRecommendation.NextAction)
	}
	if summary.DispatchNote != "" {
		fmt.Fprintf(&b, "- dispatchNote: `%s`\n", summary.DispatchNote)
	}
	if summary.HeartbeatStatus != nil {
		fmt.Fprintf(&b, "- heartbeatStatus: `%s`", summary.HeartbeatStatus.Status)
		if summary.HeartbeatStatus.Gap != "" {
			fmt.Fprintf(&b, " gap=`%s`", summary.HeartbeatStatus.Gap)
		}
		if summary.HeartbeatStatus.EstimatedMissedRuns > 0 {
			fmt.Fprintf(&b, " estimatedMissedRuns=`%d`", summary.HeartbeatStatus.EstimatedMissedRuns)
		}
		fmt.Fprintf(&b, "\n")
		if summary.HeartbeatStatus.Note != "" {
			fmt.Fprintf(&b, "- heartbeatNote: %s\n", summary.HeartbeatStatus.Note)
		}
	}
	fmt.Fprintf(&b, "- integrationDirty: `%t`\n", summary.Integration.Dirty)
	if summary.Integration.StateDirChanges {
		fmt.Fprintf(&b, "- integrationStateDirOnly: `%t`\n", summary.Integration.StateDirOnly)
	}
	fmt.Fprintf(&b, "- active: `%d`\n", summary.ReviewPressure.Active)
	fmt.Fprintf(&b, "- reviewNeeded: `%d`\n", summary.ReviewPressure.ReviewNeeded)
	fmt.Fprintf(&b, "- stale: `%d`\n", summary.ReviewPressure.Stale)
	fmt.Fprintf(&b, "- blocked: `%d`\n", summary.ReviewPressure.Blocked)
	fmt.Fprintf(&b, "- cleanupNeeded: `%d`\n", summary.ReviewPressure.CleanupNeeded)
	fmt.Fprintf(&b, "- availableSlots: `%d`\n", summary.ReviewPressure.AvailableSlots)
	fmt.Fprintf(&b, "- runtimeStatus: `%s`\n", summary.RuntimeStatus.Summary)
	fmt.Fprintf(&b, "- trustRisk: `%s` - %s\n", firstNonEmpty(summary.TrustRisk.Status, "ok"), firstNonEmpty(summary.TrustRisk.Summary, "No trust-risk report."))
	fmt.Fprintf(&b, "- jobs: `total=%d %s`\n", summary.JobSummary.Total, formatIntMap(summary.JobSummary.Counts))
	fmt.Fprintf(&b, "- packages: `total=%d`\n", summary.PackageSummary.Total)
	fmt.Fprintf(&b, "- packageLaneGuard: `%s`", summary.PackageLaneGuard.Status)
	if summary.PackageLaneGuard.CurrentPackageID != "" {
		fmt.Fprintf(&b, " currentPackage=`%s`", summary.PackageLaneGuard.CurrentPackageID)
	}
	fmt.Fprintf(&b, "\n")
	if summary.Preflight != nil {
		fmt.Fprintf(&b, "- preflight: `%s` - %s\n", summary.Preflight.Status, summary.Preflight.Summary)
	}
	fmt.Fprintf(&b, "- projectMap: `%s`", summary.ProjectMap.Status)
	if summary.ProjectMap.Path != "" {
		fmt.Fprintf(&b, " path=`%s`", summary.ProjectMap.Path)
	}
	fmt.Fprintf(&b, "\n")
	fmt.Fprintf(&b, "- threadMap: `%s`", summary.ThreadMap.Status)
	if summary.ThreadMap.Path != "" {
		fmt.Fprintf(&b, " path=`%s`", summary.ThreadMap.Path)
	}
	fmt.Fprintf(&b, "\n")
	fmt.Fprintf(&b, "- concepts: `%s`", summary.Concepts.Status)
	if summary.Concepts.Path != "" {
		fmt.Fprintf(&b, " path=`%s`", summary.Concepts.Path)
	}
	fmt.Fprintf(&b, "\n")
	fmt.Fprintf(&b, "- inbox: `%s`", summary.Inbox.Status)
	if summary.Inbox.Path != "" {
		fmt.Fprintf(&b, " path=`%s`", summary.Inbox.Path)
	}
	fmt.Fprintf(&b, "\n")
	fmt.Fprintf(&b, "- tasksWithBudget: `%d`\n", summary.BudgetSummary.TasksWithBudget)
	if summary.BudgetSummary.TotalMaxRuntimeMinutes > 0 {
		fmt.Fprintf(&b, "- totalMaxRuntimeMinutes: `%d`\n", summary.BudgetSummary.TotalMaxRuntimeMinutes)
	}
	if summary.BudgetSummary.TotalReviewBudgetMinutes > 0 {
		fmt.Fprintf(&b, "- totalReviewBudgetMinutes: `%d`\n", summary.BudgetSummary.TotalReviewBudgetMinutes)
	}
	if summary.BudgetSummary.RoutineSpecsWithBudget > 0 || summary.BudgetSummary.RoutineSpecsMissingBudget > 0 {
		fmt.Fprintf(&b, "- routineSpecsWithBudget: `%d`\n", summary.BudgetSummary.RoutineSpecsWithBudget)
		fmt.Fprintf(&b, "- routineSpecsMissingBudget: `%d`\n", summary.BudgetSummary.RoutineSpecsMissingBudget)
	}
	if len(summary.BudgetPressure.Warnings) > 0 {
		fmt.Fprintf(&b, "- budgetPressure: `%s`\n", summary.BudgetPressure.EvidenceLabel)
	}
	if summary.Integration.Error != "" {
		fmt.Fprintf(&b, "- integrationError: `%s`\n", summary.Integration.Error)
	}
	if len(summary.BudgetPressure.Warnings) > 0 {
		fmt.Fprintf(&b, "\n## Budget Pressure\n\n")
		for _, warning := range summary.BudgetPressure.Warnings {
			fmt.Fprintf(&b, "- %s\n", warning)
		}
	}
	if len(summary.RecommendedActions) > 0 {
		fmt.Fprintf(&b, "\n## Recommended Actions\n\n")
		for _, action := range summary.RecommendedActions {
			fmt.Fprintf(&b, "- %s\n", action)
		}
	}
	renderRuntimeStatusMarkdown(&b, summary.RuntimeStatus)
	renderTrustRiskMarkdown(&b, summary.TrustRisk)
	renderDispatchRecommendationMarkdown(&b, summary.DispatchRecommendation)
	renderPackageLaneGuardMarkdown(&b, summary.PackageLaneGuard)
	renderPreflightMarkdownInto(&b, summary.Preflight)
	renderTimelineMarkdown(&b, summary.Timeline)
	renderPackageSummaryMarkdown(&b, summary.PackageSummary)
	renderJobSummaryMarkdown(&b, summary.JobSummary)
	renderProjectMapMarkdown(&b, summary.ProjectMap)
	renderThreadMapMarkdown(&b, summary.ThreadMap)
	renderConceptsMarkdown(&b, summary.Concepts)
	renderInboxMarkdown(&b, summary.Inbox)
	fmt.Fprintf(&b, "\n## Tasks\n\n")
	if len(summary.Observations) == 0 {
		fmt.Fprintf(&b, "- No tasks recorded.\n")
	} else {
		for _, item := range summary.Observations {
			fmt.Fprintf(&b, "- `%s`: `%s` - %s\n", item.ID, item.Status, item.Action)
			if item.Note != "" {
				fmt.Fprintf(&b, "  - note: %s\n", item.Note)
			}
			if item.PendingWorktreeID != "" {
				fmt.Fprintf(&b, "  - pendingWorktreeId: `%s`\n", item.PendingWorktreeID)
			}
			if state := formatLocalTaskState(item.State); state != "" {
				fmt.Fprintf(&b, "  - state: %s\n", state)
			}
			if item.Branch != "" {
				fmt.Fprintf(&b, "  - branch: `%s`\n", item.Branch)
			}
			if item.Worktree != "" {
				fmt.Fprintf(&b, "  - worktree: `%s`\n", item.Worktree)
			}
			if item.LastUpdatedAt != "" {
				fmt.Fprintf(&b, "  - lastUpdatedAt: `%s`\n", item.LastUpdatedAt)
			}
			if budget := formatBudget(item.Budget); budget != "" {
				fmt.Fprintf(&b, "  - budget: %s\n", budget)
			}
			if item.BudgetPressure != nil {
				fmt.Fprintf(&b, "  - budgetPressure: %s", item.BudgetPressure.Status)
				if item.BudgetPressure.RuntimeBudgetMinutes > 0 {
					fmt.Fprintf(&b, " runtime=%dm/%dm", item.BudgetPressure.RuntimeElapsedMinutes, item.BudgetPressure.RuntimeBudgetMinutes)
				}
				if item.BudgetPressure.ReviewBudgetMinutes > 0 {
					fmt.Fprintf(&b, " review=%dm/%dm", item.BudgetPressure.ReviewElapsedMinutes, item.BudgetPressure.ReviewBudgetMinutes)
				}
				fmt.Fprintf(&b, " evidence=%s\n", item.BudgetPressure.EvidenceLabel)
			}
		}
	}
	if len(summary.RecentRoutineRuns) > 0 {
		fmt.Fprintf(&b, "\n## Recent Routine Runs\n\n")
		for _, run := range summary.RecentRoutineRuns {
			fmt.Fprintf(&b, "- `%s`: `%s`", run.RoutineID, run.Status)
			if run.TaskID != "" {
				fmt.Fprintf(&b, " task=`%s`", run.TaskID)
			}
			if run.NextSuggestedAction != "" {
				fmt.Fprintf(&b, " - next: %s", run.NextSuggestedAction)
			}
			fmt.Fprintf(&b, "\n")
			if run.BlockedReason != "" {
				fmt.Fprintf(&b, "  - blockedReason: %s\n", run.BlockedReason)
			}
		}
	}
	return b.String()
}

func renderRuntimeStatusMarkdown(b *strings.Builder, report RuntimeStatusReport) {
	fmt.Fprintf(b, "\n## Runtime Status\n\n")
	fmt.Fprintf(b, "- evidenceLabel: `%s`\n", report.EvidenceLabel)
	fmt.Fprintf(b, "- summary: `%s`\n", report.Summary)
	fmt.Fprintf(b, "- dispatchSlots: `%d/%d` used, `%d` available\n", report.UsedDispatchSlots, report.MaxConcurrency, report.AvailableDispatchSlots)
	renderRuntimeStatusCategoryMarkdown(b, "Active Workers", report.ActiveWorkers)
	renderRuntimeStatusCategoryMarkdown(b, "Pending Setup", report.PendingSetup)
	renderRuntimeStatusCategoryMarkdown(b, "Dirty Uncommitted", report.DirtyUncommitted)
	renderRuntimeStatusCategoryMarkdown(b, "Completed Unreviewed", report.CompletedUnreviewed)
	renderRuntimeStatusCategoryMarkdown(b, "Blockers", report.Blockers)
	renderRuntimeStatusCategoryMarkdown(b, "Cleanup Needed", report.CleanupNeeded)
	renderRuntimeStatusCategoryMarkdown(b, fmt.Sprintf("Recent Merged Or Cleaned (last %dh)", report.RecentWindowHours), report.RecentMergedOrCleaned)
	renderRuntimeStatusCategoryMarkdown(b, "Stale Needs Inspection", report.StaleNeedsInspection)
}

func renderRuntimeStatusCategoryMarkdown(b *strings.Builder, title string, items []RuntimeStatusItem) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "\n### %s\n\n", title)
	for _, item := range items {
		fmt.Fprintf(b, "- `%s`: `%s` - %s\n", item.ID, item.ObservedStatus, item.Action)
		if item.Note != "" {
			fmt.Fprintf(b, "  - note: %s\n", item.Note)
		}
		if item.Branch != "" {
			fmt.Fprintf(b, "  - branch: `%s`\n", item.Branch)
		}
		if item.Worktree != "" {
			fmt.Fprintf(b, "  - worktree: `%s`\n", item.Worktree)
		}
		if item.PendingWorktreeID != "" {
			fmt.Fprintf(b, "  - pendingWorktreeId: `%s`\n", item.PendingWorktreeID)
		}
		if state := formatLocalTaskState(item.State); state != "" {
			fmt.Fprintf(b, "  - state: %s\n", state)
		}
		if item.LastUpdatedAt != "" {
			fmt.Fprintf(b, "  - lastUpdatedAt: `%s`\n", item.LastUpdatedAt)
		}
	}
}

func renderTrustRiskMarkdown(b *strings.Builder, report TrustRiskReport) {
	if report.EvidenceLabel == "" && len(report.Items) == 0 {
		return
	}
	fmt.Fprintf(b, "\n## Trust Risk\n\n")
	fmt.Fprintf(b, "- evidenceLabel: `%s`\n", firstNonEmpty(report.EvidenceLabel, "local/static"))
	fmt.Fprintf(b, "- status: `%s`\n", firstNonEmpty(report.Status, "ok"))
	fmt.Fprintf(b, "- summary: %s\n", firstNonEmpty(report.Summary, "No open trust-risk signal found."))
	if len(report.RecommendedActions) > 0 {
		fmt.Fprintf(b, "- recommendedActions:\n")
		for _, action := range report.RecommendedActions {
			fmt.Fprintf(b, "  - %s\n", action)
		}
	}
	if len(report.Items) > 0 {
		fmt.Fprintf(b, "\n### Trust Risk Items\n\n")
		for _, item := range report.Items {
			fmt.Fprintf(b, "- `%s` `%s`: %s\n", item.Kind, item.Severity, item.Summary)
			if item.TaskID != "" {
				fmt.Fprintf(b, "  - taskId: `%s`\n", item.TaskID)
			}
			if item.PackageID != "" {
				fmt.Fprintf(b, "  - packageId: `%s`\n", item.PackageID)
			}
			if item.NextAction != "" {
				fmt.Fprintf(b, "  - nextAction: %s\n", item.NextAction)
			}
		}
	}
}

func renderDispatchRecommendationMarkdown(b *strings.Builder, rec DispatchRecommendation) {
	fmt.Fprintf(b, "\n## Dispatch Recommendation\n\n")
	fmt.Fprintf(b, "- evidenceLabel: `%s`\n", rec.EvidenceLabel)
	fmt.Fprintf(b, "- dispatchRecommended: `%t`\n", rec.Recommended)
	fmt.Fprintf(b, "- availableSlots: `%d`\n", rec.AvailableSlots)
	fmt.Fprintf(b, "- capacityOnly: `%t`\n", rec.CapacityOnly)
	if rec.CapacityWarning != "" {
		fmt.Fprintf(b, "- capacityWarning: %s\n", rec.CapacityWarning)
	}
	if rec.CurrentPackageID != "" {
		fmt.Fprintf(b, "- currentPackageId: `%s`\n", rec.CurrentPackageID)
	}
	if rec.Reason != "" {
		fmt.Fprintf(b, "- reason: %s\n", rec.Reason)
	}
	if rec.NextAction != "" {
		fmt.Fprintf(b, "- nextAction: %s\n", rec.NextAction)
	}
}

func renderPackageLaneGuardMarkdown(b *strings.Builder, guard PackageLaneGuard) {
	if guard.Status == "" {
		return
	}
	fmt.Fprintf(b, "\n## Package Lane Guard\n\n")
	fmt.Fprintf(b, "- evidenceLabel: `%s`\n", guard.EvidenceLabel)
	fmt.Fprintf(b, "- status: `%s`\n", guard.Status)
	if guard.CurrentPackageID != "" {
		fmt.Fprintf(b, "- currentPackageId: `%s`\n", guard.CurrentPackageID)
	}
	if len(guard.ActivePackageIDs) > 0 {
		fmt.Fprintf(b, "- activePackageIds: `%s`\n", strings.Join(guard.ActivePackageIDs, ", "))
	}
	if guard.DoNotDispatchReason != "" {
		fmt.Fprintf(b, "- doNotDispatchReason: `%s`\n", guard.DoNotDispatchReason)
	}
	fmt.Fprintf(b, "- recommendedAction: %s\n", guard.RecommendedAction)
	for _, warning := range guard.Warnings {
		fmt.Fprintf(b, "- warning: %s\n", warning)
	}
}

func renderPreflightMarkdownInto(b *strings.Builder, report *PreflightReport) {
	if report == nil {
		return
	}
	fmt.Fprintf(b, "\n## Preflight\n\n")
	fmt.Fprintf(b, "- evidenceLabel: `%s`\n", report.EvidenceLabel)
	fmt.Fprintf(b, "- status: `%s`\n", report.Status)
	fmt.Fprintf(b, "- summary: %s\n", report.Summary)
	for _, check := range report.Checks {
		fmt.Fprintf(b, "- `%s`: `%s` - %s\n", check.Name, check.Status, check.Detail)
		if check.Action != "" {
			fmt.Fprintf(b, "  - action: %s\n", check.Action)
		}
	}
}

func renderTimelineMarkdown(b *strings.Builder, items []TimelineItem) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "\n## Timeline\n\n")
	for _, item := range items {
		fmt.Fprintf(b, "- `%s` `%s` `%s`", item.At, item.Kind, item.ID)
		if item.PackageID != "" {
			fmt.Fprintf(b, " package=`%s`", item.PackageID)
		}
		if item.Status != "" {
			fmt.Fprintf(b, " status=`%s`", item.Status)
		}
		if item.Note != "" {
			fmt.Fprintf(b, " - %s", item.Note)
		}
		fmt.Fprintf(b, "\n")
	}
}

func renderPackageSummaryMarkdown(b *strings.Builder, summary PackageSummary) {
	fmt.Fprintf(b, "\n## Package Summary\n\n")
	fmt.Fprintf(b, "- evidenceLabel: `%s`\n", summary.EvidenceLabel)
	fmt.Fprintf(b, "- total: `%d`\n", summary.Total)
	if len(summary.Rows) == 0 {
		fmt.Fprintf(b, "- no packageId recorded yet; use `--package-id` when recording related worker tasks.\n")
		return
	}
	if summary.CurrentLane != nil {
		fmt.Fprintf(b, "- currentLane: `%s` `%s` - %s\n", summary.CurrentLane.ID, summary.CurrentLane.Status, firstNonEmpty(summary.CurrentLane.HumanSummary, summary.CurrentLane.ProgressLabel))
	}
	if len(summary.HistoricalReviewDebt) > 0 {
		ids := make([]string, 0, len(summary.HistoricalReviewDebt))
		for _, row := range summary.HistoricalReviewDebt {
			ids = append(ids, row.ID)
		}
		fmt.Fprintf(b, "- historicalReviewDebt: `%s` (not the active lane unless explicitly selected)\n", strings.Join(ids, ", "))
	}
	fmt.Fprintf(b, "\n| Package | Status | Closeout | Progress | External Review | Review Decision | Counts | Updated | Next |\n")
	fmt.Fprintf(b, "|---|---|---|---|---|---|---|---|---|\n")
	for _, row := range summary.Rows {
		next := firstNonEmpty(row.ReviewNextAction, row.CloseoutNextAction, row.NextSuggestedAction)
		closeout := row.CloseoutStatus
		if row.CloseoutReason != "" {
			closeout += ": " + row.CloseoutReason
		}
		fmt.Fprintf(b, "| `%s` | `%s` | %s | %s | `%s` | `%s` | `%s` | `%s` | %s |\n",
			row.ID,
			row.Status,
			escapeMarkdownTable(closeout),
			escapeMarkdownTable(firstNonEmpty(row.HumanSummary, row.ProgressLabel)),
			escapeMarkdownTable(row.ReviewStatus),
			escapeMarkdownTable(row.ReviewDecision),
			escapeMarkdownTable(formatIntMap(row.Counts)),
			row.LatestUpdatedAt,
			escapeMarkdownTable(next),
		)
	}
}

func printRuntimeStatusReport(report RuntimeStatusReport) {
	printRuntimeStatusCategory("Active workers", report.ActiveWorkers)
	printRuntimeStatusCategory("Pending setup", report.PendingSetup)
	printRuntimeStatusCategory("Dirty uncommitted", report.DirtyUncommitted)
	printRuntimeStatusCategory("Completed unreviewed", report.CompletedUnreviewed)
	printRuntimeStatusCategory("Blockers", report.Blockers)
	printRuntimeStatusCategory("Cleanup needed", report.CleanupNeeded)
	printRuntimeStatusCategory(fmt.Sprintf("Recent merged or cleaned (last %dh)", report.RecentWindowHours), report.RecentMergedOrCleaned)
	printRuntimeStatusCategory("Stale needs inspection", report.StaleNeedsInspection)
}

func printRuntimeStatusCategory(title string, items []RuntimeStatusItem) {
	if len(items) == 0 {
		return
	}
	fmt.Printf("%s:\n", title)
	for _, item := range items {
		fmt.Printf("- %s: %s", item.ID, item.ObservedStatus)
		if item.Branch != "" {
			fmt.Printf(" branch=%s", item.Branch)
		}
		if item.PendingWorktreeID != "" {
			fmt.Printf(" pendingWorktreeId=%s", item.PendingWorktreeID)
		}
		if state := formatLocalTaskState(item.State); state != "" {
			fmt.Printf(" state={%s}", state)
		}
		if item.LastUpdatedAt != "" {
			fmt.Printf(" updated=%s", item.LastUpdatedAt)
		}
		fmt.Println()
		if item.Note != "" {
			fmt.Printf("  note: %s\n", item.Note)
		}
		if item.Action != "" {
			fmt.Printf("  action: %s\n", item.Action)
		}
		if item.Worktree != "" {
			fmt.Printf("  worktree: %s\n", item.Worktree)
		}
	}
}

func printPackageSummary(summary PackageSummary) {
	if len(summary.Rows) == 0 {
		return
	}
	fmt.Println("Packages:")
	for _, row := range summary.Rows {
		fmt.Printf("- %s: %s tasks=%d counts=%s\n", row.ID, row.Status, row.TaskCount, formatIntMap(row.Counts))
		if row.ReviewDecision != "" {
			fmt.Printf("  review: decision=%s required=%t status=%s\n", row.ReviewDecision, row.ReviewRequired, row.ReviewStatus)
		}
		if row.ReviewNextAction != "" {
			fmt.Printf("  review-next: %s\n", row.ReviewNextAction)
		}
		if row.NextSuggestedAction != "" {
			fmt.Printf("  next: %s\n", row.NextSuggestedAction)
		}
	}
}

func renderJobSummaryMarkdown(b *strings.Builder, summary JobSummary) {
	fmt.Fprintf(b, "\n## Job Summary\n\n")
	fmt.Fprintf(b, "- evidenceLabel: `%s`\n", summary.EvidenceLabel)
	fmt.Fprintf(b, "- total: `%d`\n", summary.Total)
	fmt.Fprintf(b, "- counts: `%s`\n", formatIntMap(summary.Counts))
	fmt.Fprintf(b, "- accepted: `%d`\n", summary.Acceptance.Accepted)
	fmt.Fprintf(b, "- rejected: `%d`\n", summary.Acceptance.Rejected)
	fmt.Fprintf(b, "- abandoned: `%d`\n", summary.Acceptance.Abandoned)
	fmt.Fprintf(b, "- blocked: `%d`\n", summary.Acceptance.Blocked)
	fmt.Fprintf(b, "- reviewable: `%d`\n", summary.Acceptance.Reviewable)
	fmt.Fprintf(b, "- inProgress: `%d`\n", summary.Acceptance.InProgress)
	fmt.Fprintf(b, "- acceptedChangeRate: `%s`\n", summary.Acceptance.AcceptedChangeRate)
	fmt.Fprintf(b, "- acceptanceInterpretation: %s\n", summary.Acceptance.Interpretation)
	if summary.LegacyTerminalUngrouped > 0 {
		fmt.Fprintf(b, "- legacyTerminalUngrouped: `%d` hidden from current-action rows\n", summary.LegacyTerminalUngrouped)
	}
	if summary.UngroupedNonTerminal > 0 {
		fmt.Fprintf(b, "- ungroupedNonTerminal: `%d`\n", summary.UngroupedNonTerminal)
	}
	rows := summary.VisibleRows
	if len(rows) == 0 && summary.LegacyTerminalUngrouped == 0 {
		rows = summary.Rows
	}
	if len(rows) == 0 {
		return
	}
	fmt.Fprintf(b, "\n| Job | Package | Status | Signal | Branch | Updated | Action |\n")
	fmt.Fprintf(b, "|---|---|---|---|---|---|---|\n")
	for _, row := range rows {
		fmt.Fprintf(b, "| `%s` | `%s` | `%s` | `%s` | `%s` | `%s` | %s |\n",
			row.ID,
			row.PackageID,
			row.Status,
			row.Signal,
			row.Branch,
			row.LastUpdatedAt,
			escapeMarkdownTable(row.Action),
		)
	}
}

func renderProjectMapMarkdown(b *strings.Builder, status ProjectMapStatus) {
	fmt.Fprintf(b, "\n## Project Map\n\n")
	fmt.Fprintf(b, "- evidenceLabel: `%s`\n", status.EvidenceLabel)
	fmt.Fprintf(b, "- status: `%s`\n", status.Status)
	if status.Path != "" {
		fmt.Fprintf(b, "- path: `%s`\n", status.Path)
	}
	if status.RecommendedAction != "" {
		fmt.Fprintf(b, "- recommendedAction: %s\n", status.RecommendedAction)
	}
}

func renderThreadMapMarkdown(b *strings.Builder, status ThreadMapStatus) {
	fmt.Fprintf(b, "\n## Thread Map\n\n")
	fmt.Fprintf(b, "- evidenceLabel: `%s`\n", status.EvidenceLabel)
	fmt.Fprintf(b, "- status: `%s`\n", status.Status)
	if status.Path != "" {
		fmt.Fprintf(b, "- path: `%s`\n", status.Path)
	}
	if status.RecommendedAction != "" {
		fmt.Fprintf(b, "- recommendedAction: %s\n", status.RecommendedAction)
	}
}

func renderConceptsMarkdown(b *strings.Builder, status ConceptsStatus) {
	fmt.Fprintf(b, "\n## Concepts\n\n")
	fmt.Fprintf(b, "- evidenceLabel: `%s`\n", status.EvidenceLabel)
	fmt.Fprintf(b, "- status: `%s`\n", status.Status)
	if status.Path != "" {
		fmt.Fprintf(b, "- path: `%s`\n", status.Path)
	}
	if status.RecommendedAction != "" {
		fmt.Fprintf(b, "- recommendedAction: %s\n", status.RecommendedAction)
	}
}

func renderInboxMarkdown(b *strings.Builder, status InboxStatus) {
	fmt.Fprintf(b, "\n## Inbox\n\n")
	fmt.Fprintf(b, "- evidenceLabel: `%s`\n", status.EvidenceLabel)
	fmt.Fprintf(b, "- status: `%s`\n", status.Status)
	if status.Path != "" {
		fmt.Fprintf(b, "- path: `%s`\n", status.Path)
	}
	if status.RecommendedAction != "" {
		fmt.Fprintf(b, "- recommendedAction: %s\n", status.RecommendedAction)
	}
}

func escapeMarkdownTable(value string) string {
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\n", " ")
	return value
}

func compactEvent(event map[string]any) map[string]string {
	result := map[string]string{}
	for _, key := range []string{"at", "type", "status", "taskId", "pendingWorktreeId", "worktree", "branch", "note"} {
		value, ok := event[key]
		if !ok || value == nil {
			continue
		}
		text := fmt.Sprint(value)
		if text != "" {
			result[key] = text
		}
	}
	return result
}

func formatBudget(budget *BudgetMetadata) string {
	if budget == nil {
		return ""
	}
	parts := []string{}
	if budget.MaxRuntimeMinutes > 0 {
		parts = append(parts, fmt.Sprintf("maxRuntime=%dm", budget.MaxRuntimeMinutes))
	}
	if budget.ReviewBudgetMinutes > 0 {
		parts = append(parts, fmt.Sprintf("review=%dm", budget.ReviewBudgetMinutes))
	}
	if budget.Note != "" {
		parts = append(parts, "note="+budget.Note)
	}
	return strings.Join(parts, " ")
}

func formatLocalTaskState(state LocalTaskState) string {
	parts := []string{}
	if state.Lifecycle != "" {
		parts = append(parts, "lifecycle="+state.Lifecycle)
	}
	if state.Setup != "" {
		parts = append(parts, "setup="+state.Setup)
	}
	if state.Worktree != "" {
		parts = append(parts, "worktree="+state.Worktree)
	}
	if state.Branch != "" {
		parts = append(parts, "branch="+state.Branch)
	}
	if state.Diff != "" {
		parts = append(parts, "diff="+state.Diff)
	}
	if state.Review != "" {
		parts = append(parts, "review="+state.Review)
	}
	if state.Cleanup != "" {
		parts = append(parts, "cleanup="+state.Cleanup)
	}
	if state.EvidenceLabel != "" {
		parts = append(parts, "evidence="+state.EvidenceLabel)
	}
	return strings.Join(parts, " ")
}
