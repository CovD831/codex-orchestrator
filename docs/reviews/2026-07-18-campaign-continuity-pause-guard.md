# Campaign continuity / pause guard review note

日期：2026-07-18

## Failure

一次 finish-all 多 package 任务在首个 package 完成后提前停止。fresh Project
Orchestrator 的 handoff 把授权缩成 same-package-only；campaign 和 dispatch 仍 active，
status 仍 dispatch-possible，但 automation 被置为 PAUSED。不得暂停 heartbeat；
package 收口不能当成用户总任务收口。

## Fix boundary

- ledger 持久化 umbrella outcome、跨 package authority、exit criteria、current/remaining
  packages 与明确 terminal decision；
- `campaign pause-check` 在 campaign active、缺失 campaign、或 completed 状态不一致时
  fail closed；
- active campaign 禁止 `run-mode set --dispatch-mode paused`；
- status/context/preflight 明示 package terminal 与 campaign active 的分裂状态；
- machine `overallStatus` / `dispatchRecommendation` 只会选择 campaign 中具名且未
  cleaned 的 current/remaining package；没有候选时禁止推荐 unrelated work；
- SKILL、router、starter templates 与 full guide 要求 fresh orchestrator 继承 campaign，
  禁止把 finish-all 缩成 same-package-only；
- OPA003 新增真实失败形状 fixture，覆盖 package cleaned + dispatch-possible + heartbeat
  paused。

## Local/static verification

- `go test ./...`：通过；
- `policy check --repo . --json`：通过，34 个 policy fixtures 全部通过；
- `eval run --suite orchestration-policy-auditor --repo . --json`：通过；
- `docs-drift-checker`、`evidence-label-auditor`、`validate-routines`：通过；
- skill `quick_validate.py`：通过，`SKILL.md` 499 行；
- 临时 ledger CLI smoke：缺失 authority 被拒；active campaign 的 pause-check 和
  run-mode pause 均被拒；completed + empty remaining + closure note 后两者均放行。

以上均为 local/static 证据，不是 Codex App automation 的 direct persisted-state 证明。

## Independent review

首个候选 `f0c45e6` 经 `gpt-5.6-terra` 独立只读复核为 REJECT：P1=0，P2=3。
三项 P2 已回到原分支修复：否定语义改为逐句识别相关 action；pause decision 对恢复的
terminal ledger 重做完整 campaign contract 校验；machine status/dispatch 绑定具名
campaign package。第二、三轮又分别发现并修复同句混合 action 漏报与安全并列 action
误报。最终候选 `fac3095` 由同一 `gpt-5.6-terra` reviewer 复审 ACCEPT：
P1=0、P2=0、P3=0；34 个 policy fixtures、完整 Go tests 与定向 campaign tests 均通过。
