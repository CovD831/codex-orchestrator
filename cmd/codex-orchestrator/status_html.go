package main

import (
	"fmt"
	"html"
	"strings"
	"unicode"
)

func renderStatusHTML(summary ObserveSummary, ledger Ledger, ledgerPath string) string {
	var b strings.Builder
	title := "codex-orchestrator 本地静态状态页"
	nextAction := "No immediate action suggested."
	if len(summary.RecommendedActions) > 0 {
		nextAction = summary.RecommendedActions[0]
	}
	fmt.Fprintf(&b, "<!doctype html>\n<html lang=\"zh-CN\">\n<head>\n")
	fmt.Fprintf(&b, "<meta charset=\"utf-8\">\n")
	fmt.Fprintf(&b, "<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	fmt.Fprintf(&b, "<title>%s</title>\n", escapeHTML(title))
	fmt.Fprintf(&b, "<style>\n")
	fmt.Fprintf(&b, ":root{color-scheme:light dark;--bg:#f7f7f4;--panel:#ffffff;--text:#1e2428;--muted:#667075;--line:#d9dedb;--accent:#126a5a;--warn:#a35b00;--bad:#a83232;--ok:#2f6f3e}body{margin:0;background:var(--bg);color:var(--text);font:14px/1.5 -apple-system,BlinkMacSystemFont,\"Segoe UI\",sans-serif}main{max-width:1180px;margin:0 auto;padding:28px 20px 44px}h1{font-size:28px;margin:0 0 6px}h2{font-size:18px;margin:0 0 12px}h3{font-size:15px;margin:0}.muted,small{color:var(--muted)}.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:12px;margin:18px 0}.card,.section{background:var(--panel);border:1px solid var(--line);border-radius:8px;padding:14px}.human{border-color:rgba(18,106,90,.35);box-shadow:0 8px 24px rgba(0,0,0,.06)}.hero{display:flex;align-items:flex-start;justify-content:space-between;gap:16px;border-bottom:1px solid var(--line);padding-bottom:12px;margin-bottom:12px}.hero-title{font-size:22px;font-weight:750}.hero-status{font-weight:700;border-radius:999px;padding:4px 10px;border:1px solid var(--line);white-space:nowrap}.human-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(230px,1fr));gap:12px}.human-block{border:1px solid var(--line);border-radius:8px;padding:12px;background:rgba(0,0,0,.02)}.human-block h3{margin-bottom:6px}.alert{border-color:rgba(163,91,0,.45);background:rgba(163,91,0,.08);margin:0 0 12px}.package-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(300px,1fr));gap:12px}.package-card{border:1px solid var(--line);border-radius:8px;padding:12px;background:rgba(18,106,90,.035)}.progress{height:8px;background:rgba(0,0,0,.08);border-radius:999px;overflow:hidden;margin:8px 0}.progress span{display:block;height:100%%;background:var(--accent)}.metric{font-size:26px;font-weight:700}.label{color:var(--muted);font-size:12px;text-transform:uppercase;letter-spacing:.04em}.pill{display:inline-block;border:1px solid var(--line);border-radius:999px;padding:2px 8px;margin:2px 4px 2px 0;background:rgba(18,106,90,.08)}.bad{color:var(--bad)}.warn{color:var(--warn)}.ok{color:var(--ok)}.sections{display:grid;grid-template-columns:repeat(auto-fit,minmax(320px,1fr));gap:14px}ul{padding-left:18px;margin:8px 0 0}.item{border-top:1px solid var(--line);padding:10px 0}.item:first-child{border-top:0;padding-top:0}.item-title{font-weight:650}.meta{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px;color:var(--muted);word-break:break-word}.action{margin-top:6px}.evidence{display:flex;flex-wrap:wrap;gap:8px}.evidence span{border:1px solid var(--line);border-radius:6px;padding:6px 8px;background:rgba(0,0,0,.03)}pre{white-space:pre-wrap;word-break:break-word;background:rgba(0,0,0,.04);border-radius:6px;padding:8px}@media (prefers-color-scheme:dark){:root{--bg:#111412;--panel:#171c19;--text:#e8ece9;--muted:#a2aaa5;--line:#303832;--accent:#61c6ad}.human-block{background:rgba(255,255,255,.03)}.package-card{background:rgba(255,255,255,.03)}}@media(max-width:720px){main{padding:20px 12px}.sections{grid-template-columns:1fr}.hero{display:block}.hero-status{display:inline-block;margin-top:8px}}\n")
	fmt.Fprintf(&b, "</style>\n</head>\n<body>\n<main>\n")
	fmt.Fprintf(&b, "<header><h1>%s</h1><div class=\"muted\">local/static evidence only · observed %s</div></header>\n", escapeHTML(title), escapeHTML(summary.ObservedAt))
	renderHumanProgressHTML(&b, summary)
	fmt.Fprintf(&b, "<section class=\"grid\" aria-label=\"status overview\">\n")
	renderMetricHTML(&b, "总体状态", summary.OverallStatus, statusClass(summary.OverallStatus))
	renderMetricHTML(&b, "派发模式", humanDispatchModeLabel(summary.DispatchMode), statusClass(summary.OverallStatus))
	renderMetricHTML(&b, "任务总数", fmt.Sprint(len(ledger.Tasks)), "")
	renderMetricHTML(&b, "功能包", fmt.Sprint(summary.PackageSummary.Total), "")
	slotLabel, slotClass := dispatchSlotDisplay(summary)
	renderMetricHTML(&b, "派发槽", slotLabel, slotClass)
	dispatchLabel, dispatchClass := dispatchRecommendationDisplay(summary.DispatchRecommendation)
	renderMetricHTML(&b, "派发建议", dispatchLabel, dispatchClass)
	renderMetricHTML(&b, "信任风险", summary.TrustRisk.Status, statusClass(summary.TrustRisk.Status))
	renderMetricHTML(&b, "待审/阻塞", fmt.Sprintf("%d / %d", summary.ReviewPressure.ReviewNeeded, summary.ReviewPressure.Blocked), pressureClass(summary.ReviewPressure.Blocked, summary.ReviewPressure.ReviewNeeded))
	fmt.Fprintf(&b, "</section>\n")

	fmt.Fprintf(&b, "<section class=\"section\"><h2>集成区 / Integration</h2>")
	fmt.Fprintf(&b, "<p><span class=\"pill\">repo: %s</span><span class=\"pill\">ledger: %s</span><span class=\"pill\">default: %s</span><span class=\"pill\">dispatch: %s</span></p>", escapeHTML(ledger.ProjectRoot), escapeHTML(ledgerPath), escapeHTML(ledger.DefaultBranch), escapeHTML(humanDispatchModeLabel(summary.DispatchMode)))
	if summary.DispatchNote != "" {
		fmt.Fprintf(&b, "<p class=\"muted\">dispatch note: %s</p>", escapeHTML(summary.DispatchNote))
	}
	if summary.Integration.Error != "" {
		fmt.Fprintf(&b, "<p class=\"bad\">无法检查集成区: %s</p>", escapeHTML(summary.Integration.Error))
	} else if summary.Integration.Dirty {
		fmt.Fprintf(&b, "<p class=\"warn\">集成区有未提交变化，派发前需要人工确认。</p>")
		if summary.Integration.BusinessGitStatus != "" {
			fmt.Fprintf(&b, "<pre>%s</pre>", escapeHTML(summary.Integration.BusinessGitStatus))
		}
		if summary.Integration.StateDirStatus != "" {
			fmt.Fprintf(&b, "<p class=\"muted\">本地编排状态目录也有变化：</p><pre>%s</pre>", escapeHTML(summary.Integration.StateDirStatus))
		}
	} else if summary.Integration.StateDirOnly {
		fmt.Fprintf(&b, "<p class=\"ok\">业务代码干净；只有 <code>%s/</code> 本地编排状态变化。</p>", escapeHTML(defaultStateDir))
		if summary.Integration.StateDirStatus != "" {
			fmt.Fprintf(&b, "<pre>%s</pre>", escapeHTML(summary.Integration.StateDirStatus))
		}
	} else {
		fmt.Fprintf(&b, "<p class=\"ok\">集成区干净，可作为本地派发/审查依据。</p>")
	}
	fmt.Fprintf(&b, "</section>\n")

	fmt.Fprintf(&b, "<section class=\"grid\" aria-label=\"pressure overview\">\n")
	renderMetricHTML(&b, "活跃", fmt.Sprint(summary.ReviewPressure.Active), "")
	renderMetricHTML(&b, "待 setup", fmt.Sprint(summary.ReviewPressure.PendingSetup), pressureClass(summary.ReviewPressure.PendingSetup, 0))
	renderMetricHTML(&b, "脏进度", fmt.Sprint(len(summary.RuntimeStatus.DirtyUncommitted)), pressureClass(len(summary.RuntimeStatus.DirtyUncommitted), 0))
	renderMetricHTML(&b, "已接受", fmt.Sprint(summary.JobSummary.Acceptance.Accepted), "")
	renderMetricHTML(&b, "接受率", summary.JobSummary.Acceptance.AcceptedChangeRate, "")
	renderMetricHTML(&b, "待清理", fmt.Sprint(summary.ReviewPressure.CleanupNeeded), pressureClass(summary.ReviewPressure.CleanupNeeded, 0))
	renderMetricHTML(&b, "预算缺失", fmt.Sprint(summary.BudgetPressure.TasksMissingBudget), pressureClass(summary.BudgetPressure.TasksMissingBudget, 0))
	renderMetricHTML(&b, "预算接近/超限", fmt.Sprintf("%d / %d", summary.BudgetPressure.TasksNearLimit, summary.BudgetPressure.TasksExceeded), pressureClass(summary.BudgetPressure.TasksExceeded, summary.BudgetPressure.TasksNearLimit))
	fmt.Fprintf(&b, "</section>\n")

	fmt.Fprintf(&b, "<section class=\"section\"><h2>下一步建议 / Next</h2><p>%s</p>", escapeHTML(nextAction))
	fmt.Fprintf(&b, "<p><strong>dispatchRecommended=%t</strong> · reason=%s</p>", summary.DispatchRecommendation.Recommended, escapeHTML(summary.DispatchRecommendation.Reason))
	if summary.DispatchRecommendation.CapacityWarning != "" {
		fmt.Fprintf(&b, "<p class=\"warn\">%s</p>", escapeHTML(summary.DispatchRecommendation.CapacityWarning))
	}
	if summary.DispatchRecommendation.NextAction != "" {
		fmt.Fprintf(&b, "<p>%s</p>", escapeHTML(summary.DispatchRecommendation.NextAction))
	}
	if len(summary.RecommendedActions) > 1 {
		fmt.Fprintf(&b, "<ul>")
		for _, action := range summary.RecommendedActions[1:] {
			fmt.Fprintf(&b, "<li>%s</li>", escapeHTML(action))
		}
		fmt.Fprintf(&b, "</ul>")
	}
	fmt.Fprintf(&b, "</section>\n")

	renderPreflightHTML(&b, summary.Preflight)
	renderTrustRiskHTML(&b, summary.TrustRisk)
	renderPackageLaneGuardHTML(&b, summary.PackageLaneGuard)
	renderTimelineHTML(&b, summary.Timeline)

	fmt.Fprintf(&b, "<section class=\"section\"><h2>证据标签 / Evidence Labels</h2><div class=\"evidence\">")
	for _, item := range []struct {
		label string
		value string
	}{
		{"runtime", summary.RuntimeStatus.EvidenceLabel},
		{"jobs", summary.JobSummary.EvidenceLabel},
		{"laneGuard", summary.PackageLaneGuard.EvidenceLabel},
		{"preflight", preflightEvidenceLabel(summary.Preflight)},
		{"budget", summary.BudgetPressure.EvidenceLabel},
		{"projectMap", summary.ProjectMap.EvidenceLabel},
		{"threadMap", summary.ThreadMap.EvidenceLabel},
		{"concepts", summary.Concepts.EvidenceLabel},
		{"inbox", summary.Inbox.EvidenceLabel},
	} {
		if item.value != "" {
			fmt.Fprintf(&b, "<span>%s: <strong>%s</strong></span>", escapeHTML(item.label), escapeHTML(item.value))
		}
	}
	fmt.Fprintf(&b, "</div><p class=\"muted\">This page is local/static status evidence only. It is not Codex App runtime, daemon, production, device, payment, or hardware proof.</p></section>\n")

	fmt.Fprintf(&b, "<section class=\"sections\">\n")
	renderStatusHTMLCategory(&b, "活跃任务 / Active", summary.RuntimeStatus.ActiveWorkers)
	renderStatusHTMLCategory(&b, "待 setup / Pending", summary.RuntimeStatus.PendingSetup)
	renderStatusHTMLCategory(&b, "脏的未提交进度 / Dirty", summary.RuntimeStatus.DirtyUncommitted)
	renderStatusHTMLCategory(&b, "完成待审 / Review", summary.RuntimeStatus.CompletedUnreviewed)
	renderStatusHTMLCategory(&b, "阻塞 / Blocked", summary.RuntimeStatus.Blockers)
	renderStatusHTMLCategory(&b, "需要清理 / Cleanup", summary.RuntimeStatus.CleanupNeeded)
	renderStatusHTMLCategory(&b, fmt.Sprintf("最近合并/清理 / Recent %dh", summary.RuntimeStatus.RecentWindowHours), summary.RuntimeStatus.RecentMergedOrCleaned)
	renderStatusHTMLCategory(&b, "停滞待查 / Stale", summary.RuntimeStatus.StaleNeedsInspection)
	fmt.Fprintf(&b, "</section>\n")

	renderPackageSummaryHTML(&b, summary.PackageSummary)

	if len(summary.BudgetPressure.Warnings) > 0 {
		fmt.Fprintf(&b, "<section class=\"section\"><h2>预算/审查压力 / Budget Pressure</h2><ul>")
		for _, warning := range summary.BudgetPressure.Warnings {
			fmt.Fprintf(&b, "<li>%s</li>", escapeHTML(warning))
		}
		fmt.Fprintf(&b, "</ul></section>\n")
	}
	fmt.Fprintf(&b, "<section class=\"section\"><h2>任务列表 / Jobs</h2><p class=\"muted\">%s</p>", escapeHTML(formatIntMap(summary.JobSummary.Counts)))
	if summary.JobSummary.LegacyTerminalUngrouped > 0 {
		fmt.Fprintf(&b, "<p class=\"muted\">已隐藏 %d 个未分包的历史终态任务；它们不参与当前派发决策。</p>", summary.JobSummary.LegacyTerminalUngrouped)
	}
	rows := summary.JobSummary.VisibleRows
	if len(rows) == 0 && summary.JobSummary.LegacyTerminalUngrouped == 0 {
		rows = summary.JobSummary.Rows
	}
	if len(rows) == 0 {
		if summary.JobSummary.LegacyTerminalUngrouped > 0 {
			fmt.Fprintf(&b, "<p>No current-action tasks.</p>")
		} else {
			fmt.Fprintf(&b, "<p>No tasks recorded.</p>")
		}
	} else {
		for _, row := range rows {
			fmt.Fprintf(&b, "<div class=\"item\"><div class=\"item-title\">%s <span class=\"pill\">%s</span></div>", escapeHTML(humanTaskName(row.Title, row.ID)), escapeHTML(row.Status))
			fmt.Fprintf(&b, "<div class=\"meta\">id=%s", escapeHTML(row.ID))
			if row.Branch != "" {
				fmt.Fprintf(&b, " · branch=%s", escapeHTML(row.Branch))
			}
			if row.PendingWorktreeID != "" {
				fmt.Fprintf(&b, " · pendingWorktreeId=%s", escapeHTML(row.PendingWorktreeID))
			}
			fmt.Fprintf(&b, "</div>")
			if row.Action != "" {
				fmt.Fprintf(&b, "<div class=\"action\">%s</div>", escapeHTML(row.Action))
			}
			fmt.Fprintf(&b, "</div>")
		}
	}
	fmt.Fprintf(&b, "</section>\n")

	if len(summary.RecentRoutineRuns) > 0 {
		fmt.Fprintf(&b, "<section class=\"section\"><h2>最近例行检查 / Routine Runs</h2>")
		for _, run := range summary.RecentRoutineRuns {
			fmt.Fprintf(&b, "<div class=\"item\"><div class=\"item-title\">%s <span class=\"pill\">%s</span></div>", escapeHTML(run.RoutineID), escapeHTML(run.Status))
			if run.TaskID != "" {
				fmt.Fprintf(&b, "<div class=\"meta\">task=%s</div>", escapeHTML(run.TaskID))
			}
			if run.NextSuggestedAction != "" {
				fmt.Fprintf(&b, "<div class=\"action\">%s</div>", escapeHTML(run.NextSuggestedAction))
			}
			if run.BlockedReason != "" {
				fmt.Fprintf(&b, "<div class=\"bad\">%s</div>", escapeHTML(run.BlockedReason))
			}
			fmt.Fprintf(&b, "</div>")
		}
		fmt.Fprintf(&b, "</section>\n")
	}
	fmt.Fprintf(&b, "</main>\n</body>\n</html>\n")
	return b.String()
}

func renderPreflightHTML(b *strings.Builder, report *PreflightReport) {
	if report == nil {
		return
	}
	fmt.Fprintf(b, "<section class=\"section\"><h2>使用前预检 / Preflight</h2>")
	fmt.Fprintf(b, "<p><span class=\"hero-status %s\">%s</span> %s</p>", escapeHTML(statusClass(report.Status)), escapeHTML(report.Status), escapeHTML(report.Summary))
	fmt.Fprintf(b, "<p class=\"muted\">%s</p>", escapeHTML(report.Boundary))
	if len(report.Checks) > 0 {
		fmt.Fprintf(b, "<div class=\"sections\">")
		for _, check := range report.Checks {
			fmt.Fprintf(b, "<div class=\"item\"><div class=\"item-title\">%s <span class=\"pill\">%s</span></div>", escapeHTML(check.Name), escapeHTML(check.Status))
			fmt.Fprintf(b, "<div>%s</div>", escapeHTML(check.Detail))
			if check.Action != "" {
				fmt.Fprintf(b, "<div class=\"action\">%s</div>", escapeHTML(check.Action))
			}
			fmt.Fprintf(b, "</div>")
		}
		fmt.Fprintf(b, "</div>")
	}
	fmt.Fprintf(b, "</section>\n")
}

func renderTrustRiskHTML(b *strings.Builder, report TrustRiskReport) {
	if report.EvidenceLabel == "" && len(report.Items) == 0 {
		return
	}
	fmt.Fprintf(b, "<section class=\"section\"><h2>信任风险 / Trust Risk</h2>")
	fmt.Fprintf(b, "<p><span class=\"hero-status %s\">%s</span> %s</p>", escapeHTML(statusClass(report.Status)), escapeHTML(firstNonEmpty(report.Status, "ok")), escapeHTML(report.Summary))
	fmt.Fprintf(b, "<p class=\"muted\">Evidence: %s. This is a local/static self-report and constraint-risk view, not proof of model intent or runtime behavior.</p>", escapeHTML(firstNonEmpty(report.EvidenceLabel, "local/static")))
	if len(report.Items) > 0 {
		for _, item := range report.Items {
			fmt.Fprintf(b, "<div class=\"item\"><div class=\"item-title\">%s <span class=\"pill\">%s</span></div>", escapeHTML(item.Kind), escapeHTML(item.Severity))
			fmt.Fprintf(b, "<div>%s</div>", escapeHTML(item.Summary))
			meta := []string{}
			if item.TaskID != "" {
				meta = append(meta, "task="+item.TaskID)
			}
			if item.PackageID != "" {
				meta = append(meta, "package="+item.PackageID)
			}
			if len(meta) > 0 {
				fmt.Fprintf(b, "<div class=\"meta\">%s</div>", escapeHTML(strings.Join(meta, " · ")))
			}
			if item.NextAction != "" {
				fmt.Fprintf(b, "<div class=\"action\">%s</div>", escapeHTML(item.NextAction))
			}
			fmt.Fprintf(b, "</div>")
		}
	}
	fmt.Fprintf(b, "</section>\n")
}

func renderPackageLaneGuardHTML(b *strings.Builder, guard PackageLaneGuard) {
	if guard.Status == "" {
		return
	}
	fmt.Fprintf(b, "<section class=\"section\"><h2>主线保护 / Lane Guard</h2>")
	fmt.Fprintf(b, "<p><span class=\"hero-status %s\">%s</span> %s</p>", escapeHTML(statusClass(guard.Status)), escapeHTML(guard.Status), escapeHTML(guard.RecommendedAction))
	if guard.CurrentPackageID != "" {
		fmt.Fprintf(b, "<p>当前主线：<span class=\"pill\">%s</span></p>", escapeHTML(guard.CurrentPackageID))
	}
	if guard.DoNotDispatchReason != "" {
		fmt.Fprintf(b, "<p class=\"warn\">%s</p>", escapeHTML(guard.DoNotDispatchReason))
	}
	if len(guard.Warnings) > 0 {
		fmt.Fprintf(b, "<ul>")
		for _, warning := range guard.Warnings {
			fmt.Fprintf(b, "<li>%s</li>", escapeHTML(warning))
		}
		fmt.Fprintf(b, "</ul>")
	}
	fmt.Fprintf(b, "</section>\n")
}

func renderTimelineHTML(b *strings.Builder, items []TimelineItem) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "<section class=\"section\"><h2>时间线 / Timeline</h2>")
	for _, item := range items {
		title := humanTaskName(item.Title, item.ID)
		if item.Kind == "routine" {
			title = humanIdentifier(item.ID)
		}
		fmt.Fprintf(b, "<div class=\"item\"><div class=\"item-title\">%s <span class=\"pill\">%s</span></div>", escapeHTML(title), escapeHTML(firstNonEmpty(item.Status, item.Kind)))
		fmt.Fprintf(b, "<div class=\"meta\">kind=%s", escapeHTML(item.Kind))
		if item.PackageID != "" {
			fmt.Fprintf(b, " · package=%s", escapeHTML(item.PackageID))
		}
		if item.At != "" {
			fmt.Fprintf(b, " · at=%s", escapeHTML(item.At))
		}
		fmt.Fprintf(b, "</div>")
		if item.Note != "" {
			fmt.Fprintf(b, "<div class=\"action\">%s</div>", escapeHTML(item.Note))
		}
		fmt.Fprintf(b, "</div>")
	}
	fmt.Fprintf(b, "</section>\n")
}

func preflightEvidenceLabel(report *PreflightReport) string {
	if report == nil {
		return ""
	}
	return report.EvidenceLabel
}

type humanProgressSummary struct {
	Headline      string
	StatusClass   string
	CurrentLane   string
	Completed     []string
	CurrentWork   []string
	HumanAction   string
	Risks         []string
	NextStep      string
	HeartbeatNote string
}

func renderHumanProgressHTML(b *strings.Builder, summary ObserveSummary) {
	progress := buildHumanProgressSummary(summary)
	fmt.Fprintf(b, "<section class=\"section human\"><div class=\"hero\"><div><h2>当前进度</h2><div class=\"hero-title\">%s</div>", escapeHTML(progress.CurrentLane))
	if progress.HeartbeatNote != "" {
		fmt.Fprintf(b, "<div class=\"muted\">%s</div>", escapeHTML(progress.HeartbeatNote))
	}
	fmt.Fprintf(b, "</div><div class=\"hero-status %s\">%s</div></div>", escapeHTML(progress.StatusClass), escapeHTML(progress.Headline))
	if summary.HeartbeatStatus != nil && summary.HeartbeatStatus.Status == "missed" {
		fmt.Fprintf(b, "<div class=\"human-block alert\"><h3>heartbeat 漏跑提示</h3><p>%s</p><p class=\"muted\">这是 local/static 辅助信号：它说明按本地事件记录看可能漏跑，但不能证明 Codex App、系统睡眠或网络是哪一环出了问题。</p></div>", escapeHTML(humanHeartbeatMissedLine(summary.HeartbeatStatus)))
	}
	fmt.Fprintf(b, "<div class=\"human-grid\">")
	renderHumanProgressBlockHTML(b, "派发模式", []string{humanDispatchModeExplanation(summary.DispatchMode)})
	renderHumanProgressBlockHTML(b, "heartbeat / watchdog", humanMonitoringLines(summary))
	renderHumanProgressBlockHTML(b, "已经完成", progress.Completed)
	renderHumanProgressBlockHTML(b, "正在跑", progress.CurrentWork)
	renderHumanProgressBlockHTML(b, "是否需要你处理", []string{progress.HumanAction})
	renderHumanProgressBlockHTML(b, "风险边界", progress.Risks)
	fmt.Fprintf(b, "</div><div class=\"human-block\" style=\"margin-top:12px\"><h3>下一步</h3><p>%s</p></div>", escapeHTML(progress.NextStep))
	fmt.Fprintf(b, "</section>\n")
}

func humanMonitoringLines(summary ObserveSummary) []string {
	lines := []string{}
	if summary.HeartbeatStatus != nil {
		if summary.HeartbeatStatus.Status == "missed" {
			lines = append(lines, humanHeartbeatMissedLine(summary.HeartbeatStatus))
		} else {
			detail := "heartbeat=" + summary.HeartbeatStatus.Status
			if summary.HeartbeatStatus.Gap != "" {
				detail += "，gap=" + summary.HeartbeatStatus.Gap
			}
			lines = append(lines, detail+"。")
		}
	} else {
		lines = append(lines, "没有可读的 repo-local heartbeat report；只能依赖本轮 status/preflight 的 local/static 检查。")
	}
	if summary.Preflight != nil {
		for _, check := range summary.Preflight.Checks {
			if check.Name != "heartbeat-gap" && check.Name != "macos-watchdog" {
				continue
			}
			line := check.Name + "=" + check.Status + "：" + check.Detail
			if check.Action != "" {
				line += " 下一步：" + check.Action
			}
			lines = append(lines, line)
		}
	}
	return lines
}

func renderHumanProgressBlockHTML(b *strings.Builder, title string, lines []string) {
	fmt.Fprintf(b, "<div class=\"human-block\"><h3>%s</h3>", escapeHTML(title))
	if len(lines) == 0 {
		fmt.Fprintf(b, "<p class=\"muted\">无。</p></div>")
		return
	}
	if len(lines) == 1 {
		fmt.Fprintf(b, "<p>%s</p></div>", escapeHTML(lines[0]))
		return
	}
	fmt.Fprintf(b, "<ul>")
	for _, line := range lines {
		fmt.Fprintf(b, "<li>%s</li>", escapeHTML(line))
	}
	fmt.Fprintf(b, "</ul></div>")
}

func renderMetricHTML(b *strings.Builder, label string, value string, className string) {
	if className != "" {
		className = " " + className
	}
	fmt.Fprintf(b, "<div class=\"card\"><div class=\"label\">%s</div><div class=\"metric%s\">%s</div></div>\n", escapeHTML(label), escapeHTML(className), escapeHTML(value))
}

func dispatchSlotDisplay(summary ObserveSummary) (string, string) {
	switch normalizedDispatchMode(summary.DispatchMode) {
	case "drain":
		if !hasOpenWorkerPressure(summary.ReviewPressure) {
			return "队列已停，不派发", "ok"
		}
		return fmt.Sprintf("排空中，不派发（底层槽位 %d / %d）", summary.RuntimeStatus.AvailableDispatchSlots, summary.RuntimeStatus.MaxConcurrency), "warn"
	case "paused":
		return fmt.Sprintf("已暂停，不派发（底层槽位 %d / %d）", summary.RuntimeStatus.AvailableDispatchSlots, summary.RuntimeStatus.MaxConcurrency), "warn"
	default:
		return fmt.Sprintf("%d / %d", summary.RuntimeStatus.AvailableDispatchSlots, summary.RuntimeStatus.MaxConcurrency), ""
	}
}

func dispatchRecommendationDisplay(rec DispatchRecommendation) (string, string) {
	if rec.Recommended {
		return "可以派发", "ok"
	}
	if rec.Reason == "" {
		return "不建议派发", "warn"
	}
	return "不建议派发", "warn"
}

func humanDispatchModeLabel(mode string) string {
	switch normalizedDispatchMode(mode) {
	case "drain":
		return "drain / 只收口，不派发"
	case "paused":
		return "paused / 暂停编排"
	default:
		return "active / 可继续派发"
	}
}

func humanDispatchModeExplanation(mode string) string {
	switch normalizedDispatchMode(mode) {
	case "drain":
		return "drain：只验收、合并、推送、清理已有 worker；即使有空槽，也不派发新任务。"
	case "paused":
		return "paused：暂停编排；不派发、不验收推进，除非用户明确恢复或要求收口。"
	default:
		return "active：可以在 repo/ledger 状态允许时继续派发同一功能包内的新 worker。"
	}
}

func renderStatusHTMLCategory(b *strings.Builder, title string, items []RuntimeStatusItem) {
	fmt.Fprintf(b, "<section class=\"section\"><h2>%s</h2>", escapeHTML(title))
	if len(items) == 0 {
		fmt.Fprintf(b, "<p class=\"muted\">None</p></section>\n")
		return
	}
	for _, item := range items {
		fmt.Fprintf(b, "<div class=\"item\"><div class=\"item-title\">%s <span class=\"pill\">%s</span></div>", escapeHTML(humanTaskName(item.Title, item.ID)), escapeHTML(item.ObservedStatus))
		fmt.Fprintf(b, "<div class=\"meta\">id=%s", escapeHTML(item.ID))
		if item.Branch != "" {
			fmt.Fprintf(b, " · branch=%s", escapeHTML(item.Branch))
		}
		if item.PendingWorktreeID != "" {
			fmt.Fprintf(b, " · pendingWorktreeId=%s", escapeHTML(item.PendingWorktreeID))
		}
		if item.LastUpdatedAt != "" {
			fmt.Fprintf(b, " · updated=%s", escapeHTML(item.LastUpdatedAt))
		}
		fmt.Fprintf(b, "</div>")
		if item.Note != "" {
			fmt.Fprintf(b, "<div>%s</div>", escapeHTML(item.Note))
		}
		if item.Action != "" {
			fmt.Fprintf(b, "<div class=\"action\">%s</div>", escapeHTML(item.Action))
		}
		if state := formatLocalTaskState(item.State); state != "" {
			fmt.Fprintf(b, "<div class=\"meta\">state=%s</div>", escapeHTML(state))
		}
		if item.Worktree != "" {
			fmt.Fprintf(b, "<div class=\"meta\">worktree=%s</div>", escapeHTML(item.Worktree))
		}
		fmt.Fprintf(b, "</div>")
	}
	fmt.Fprintf(b, "</section>\n")
}

func renderPackageSummaryHTML(b *strings.Builder, summary PackageSummary) {
	fmt.Fprintf(b, "<section class=\"section\"><h2>功能包 / Packages</h2>")
	if len(summary.Rows) == 0 {
		fmt.Fprintf(b, "<p class=\"muted\">No packageId recorded yet. Add <code>--package-id</code> when recording related worker tasks.</p></section>\n")
		return
	}
	if summary.CurrentLane != nil {
		fmt.Fprintf(b, "<h3>当前 active lane</h3><div class=\"package-grid\">")
		renderPackageCardHTML(b, *summary.CurrentLane)
		fmt.Fprintf(b, "</div>")
	}
	if len(summary.HistoricalReviewDebt) > 0 {
		fmt.Fprintf(b, "<h3 style=\"margin-top:14px\">历史 review debt</h3><p class=\"muted\">这些包需要复核或导入外部 review，但不代表当前主线应该切回去。</p><div class=\"package-grid\">")
		for _, row := range summary.HistoricalReviewDebt {
			renderPackageCardHTML(b, row)
		}
		fmt.Fprintf(b, "</div>")
	}
	fmt.Fprintf(b, "<h3 style=\"margin-top:14px\">全部 package rows</h3><div class=\"package-grid\">")
	for _, row := range summary.Rows {
		renderPackageCardHTML(b, row)
	}
	fmt.Fprintf(b, "</div></section>\n")
}

func renderPackageCardHTML(b *strings.Builder, row PackageStatusItem) {
	percent := packageProgressPercent(row)
	fmt.Fprintf(b, "<div class=\"package-card\"><div class=\"item-title\">%s <span class=\"pill\">%s</span></div>", escapeHTML(humanIdentifier(row.ID)), escapeHTML(row.Status))
	fmt.Fprintf(b, "<div class=\"progress\" aria-label=\"package progress\"><span style=\"width:%d%%\"></span></div>", percent)
	fmt.Fprintf(b, "<div>%s</div>", escapeHTML(row.HumanSummary))
	fmt.Fprintf(b, "<div class=\"meta\">id=%s · tasks=%d · counts=%s", escapeHTML(row.ID), row.TaskCount, escapeHTML(formatIntMap(row.Counts)))
	if row.LatestUpdatedAt != "" {
		fmt.Fprintf(b, " · updated=%s", escapeHTML(row.LatestUpdatedAt))
	}
	fmt.Fprintf(b, "</div>")
	if row.ReviewStatus != "" {
		fmt.Fprintf(b, "<div class=\"meta\">external review: %s</div>", escapeHTML(row.ReviewStatus))
	}
	if row.ReviewDecision != "" {
		fmt.Fprintf(b, "<div class=\"meta\">review decision: %s", escapeHTML(row.ReviewDecision))
		if row.ReviewRequired {
			fmt.Fprintf(b, " · required")
		}
		fmt.Fprintf(b, "</div>")
	}
	if row.ReviewNextAction != "" {
		fmt.Fprintf(b, "<div class=\"action warn\">%s</div>", escapeHTML(row.ReviewNextAction))
	}
	if row.CloseoutStatus != "" {
		fmt.Fprintf(b, "<div class=\"meta\">closeout: %s", escapeHTML(row.CloseoutStatus))
		if row.CloseoutReason != "" {
			fmt.Fprintf(b, " · %s", escapeHTML(row.CloseoutReason))
		}
		fmt.Fprintf(b, "</div>")
	}
	if row.CloseoutNextAction != "" && row.CloseoutNextAction != row.NextSuggestedAction && row.CloseoutNextAction != row.ReviewNextAction {
		fmt.Fprintf(b, "<div class=\"action\">%s</div>", escapeHTML(row.CloseoutNextAction))
	}
	if row.NextSuggestedAction != "" {
		fmt.Fprintf(b, "<div class=\"action\">%s</div>", escapeHTML(row.NextSuggestedAction))
	}
	renderPackageTaskIDsHTML(b, "active", row.ActiveTaskIDs)
	renderPackageTaskIDsHTML(b, "review", row.ReviewTaskIDs)
	renderPackageTaskIDsHTML(b, "blocked", row.BlockedTaskIDs)
	renderPackageTaskIDsHTML(b, "cleanup", row.CleanupTaskIDs)
	renderPackageTaskIDsHTML(b, "other", row.OtherTaskIDs)
	fmt.Fprintf(b, "</div>")
}

func renderPackageTaskIDsHTML(b *strings.Builder, label string, ids []string) {
	if len(ids) == 0 {
		return
	}
	fmt.Fprintf(b, "<div class=\"meta\">%s: %s</div>", escapeHTML(label), escapeHTML(strings.Join(ids, ", ")))
}

func humanTaskName(title string, id string) string {
	title = strings.TrimSpace(title)
	if title != "" {
		return title
	}
	return humanIdentifier(id)
}

func humanIdentifier(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "未命名任务"
	}
	parts := strings.FieldsFunc(id, func(r rune) bool {
		return r == '-' || r == '_' || r == '/' || unicode.IsSpace(r)
	})
	filtered := []string{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		upper := strings.ToUpper(part)
		switch upper {
		case "TF", "P0", "P1", "P2", "P3", "PRE", "LOCAL", "PROOF", "MVP", "RUN":
			continue
		}
		filtered = append(filtered, humanIdentifierToken(part))
	}
	if len(filtered) == 0 {
		return id
	}
	return strings.Join(filtered, " ")
}

func humanIdentifierToken(token string) string {
	upper := strings.ToUpper(token)
	switch upper {
	case "API", "BFF", "CI", "CLI", "DB", "DNS", "HTML", "HTTP", "JSON", "KDS", "MTLS", "PAX", "PII", "POS", "RBAC", "SAF", "SDK", "SMS", "SSL", "UI", "UX":
		return upper
	}
	lower := strings.ToLower(token)
	runes := []rune(lower)
	if len(runes) == 0 {
		return token
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func statusClass(status string) string {
	switch status {
	case "blocked":
		return "bad"
	case "stale", "review-needed", "cleanup-needed", "warning":
		return "warn"
	case "dispatch-possible", "active", "ready", "passed":
		return "ok"
	default:
		return ""
	}
}

func pressureClass(primary int, secondary int) string {
	if primary > 0 {
		return "bad"
	}
	if secondary > 0 {
		return "warn"
	}
	return "ok"
}

func escapeHTML(value string) string {
	return html.EscapeString(value)
}
