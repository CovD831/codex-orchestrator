# IMPL：cmd/codex-orchestrator/main.go 单文件拆分

日期：2026-07-03 ｜ 状态：已过异模型 review（C/P/K，见 docs/reviews/2026-07-03-main-go-split-impl-multi-review.md），v2 ｜ 执行者：sonnet5-worker ｜ 验收：主对话

## 1. 背景与目标

`cmd/codex-orchestrator/main.go` 已增长到 18782 行（593 个顶层函数、106 个 type），`main_test.go` 6424 行（138 个测试）。单文件承载全部子命令逻辑，拖慢代码定位、review 和后续演进。

**目标**：把 main.go 按关注点拆成同包多文件，行为零变化（由 AST manifest + 全量测试机械验证），单文件认知负荷降到每文件 ≤ ~2600 行。

**关键约束（异模型 review P1，已代码核实）**：`runDocsDriftCheckerRoutine`（main.go:10145）和 `runRoadmapNextTaskSuggesterRoutine`（main.go:11234）在运行时读取 `cmd/codex-orchestrator/main.go` 源文件文本，`extractRunnableRoutineIDs`（15464）按 `func cmdRunRoutine(` 及其 `case "…"` 行提取可运行 routine 清单。**因此 main.go 必须保留，且必须完整包含 `cmdRunRoutine` 函数体**。测试用 t.TempDir 自建 fixture，编译和测试都检不出违反此约束的拆分——靠 gate 9 静态检查兜底。

**非目标（明确不做）**：
- 不抽 `internal/` 包。测绘结论：`Task`（142 处引用）、`ObserveSummary`、`RoutineRunReport` 粘合几乎所有分组；106 个 type 通过字段互相嵌套；138 个测试直接使用未导出符号。抽包工作量是本方案 4-6 倍，当前只有一个 binary，封装收益不成立。**后续触发条件**：出现第二个 cmd/ 或外部导入需求时启动；亦可先渐进抽真正低耦合的 leaf 包（gitutil / render / policyaudit），不必一步到位抽 model。
- 不改任何函数签名、可见性、语义；不重命名任何符号；不"顺手重构"。
- 不改 CI、release 流程。
- 唯一允许的新增内容：main.go 壳文件顶部一条约束注释（见 2.2）。

## 2. 拆分方案

### 2.1 目标文件清单（全部 `package main`，同目录，共 21 个代码文件）

分组沿用测绘报告（A-Y）。分组在原文件中穿插分布，按顶层声明逐个归位，不按行号区间整段切：

| 文件 | 分组 | 内容 | 估算行数 |
|---|---|---|---|
| `main.go`（保留壳） | — | 仅 `cmdRunRoutine` 完整函数体 + 约束注释（见 2.2）。main()/run() 不留在这里 | ~80 |
| `types.go` | A | 核心域类型（Ledger/Task/Observation/ObserveSummary 等 60+ struct）+ **22 行 const 块整块** | ~1200 |
| `cli.go` | B | main/run/usage、cmdSelfUpdate 系列、cmdCompletion + shell 生成器、`helperVersion`、**`stringList` 类型及其方法（main.go:122，flag 专用）** | ~850 |
| `ledger_cmd.go` | C | cmdInit/cmdRecordTask/cmdDispatch*/cmdAppendEvent/cmdMisalignment* | ~950 |
| `observe_cmd.go` | D | cmdObserve/cmdHeartbeat/cmdStatus/cmdContext/cmdPreflight/cmdHealth/cmdWatchdog*、`inspectLaunchAgentLoadedFn` | ~1150 |
| `pack_cmd.go` | E | cmdPack*/cmdReview* 分发层 | ~600 |
| `status_html.go` | F | renderStatusHTML…escapeHTML | ~600 |
| `routine_dispatch.go` | G | cmdValidateRoutines…runPolicyCheck、rules propose、eval 分发、**`RuleSource`/`RuleProposal`**、**`validateRoutineSpec`(18277)/`printRoutineValidationReport`(18337)** | ~600 |
| `pack_build.go` | H+I | PR-reviewer routine、8 个 pack 子命令业务构建、package spec/评估矩阵 | ~1850 |
| `review.go` | J+K | ReviewPack 构建、外部 reviewer 执行、ReviewPolicy、review util | ~800 |
| `authorization.go` | L+M | 授权矩阵/LiveProofGate/ClaimVerification、merge-readiness 路径/信号工具 | ~1000 |
| `routines.go` | N | 6 个 routine 实现（stale-task-rescuer/ci-fixer/release-verifier/docs-drift-checker/evidence-label-auditor/orchestration-policy-auditor）、**`githubReleaseView`/`githubReleaseAsset`** | ~1000 |
| `roadmap.go` | O | roadmap-score、roadmap-next-task-suggester、budget-policy-report | ~950 |
| `observe_engine.go` | P | observe 核心引擎（preflight builder/lane guard/dispatch recommendation/timeline/budget/package summary） | ~900 |
| `package_render.go` | Q | package 行状态/风险/进度渲染辅助 | ~550 |
| `task_inspect.go` | R+W | task/observation 检查原语、ledger 持久化校验、routine budget coverage、policy boundary、ledger evidence 辅助 | ~700 |
| `persistence.go` | S | writeJSON/writeText/starter 模板/appendEvent | ~500 |
| `status_human.go` | T | 人类可读状态摘要（status-at-a-glance/human progress/markdown 汇总） | ~1000 |
| `print_util.go` | U+V | 打印/序列化 util、routine spec 解析辅助、roadmap candidate 解析、project/thread/concepts/inbox map 检查、git worktree helpers | ~850 |
| `policy_audit.go` | X | 策略/证据审计引擎（evidenceAuditFinding、20+ 条 violatesXxx 规则）+ **16144 行 const 块（policy/evidence 规则 ID）整块**——规则函数与其字符串常量表必须同文件 | ~2300 |
| `shell_git.go` | Y | git/shell/系统底层 util（defaultBranch…nowISO） | ~430 |

**归位纪律**：
- 边界模糊的声明按"主要调用者所在文件"归位，handoff 里每条写明归位理由；**禁止"无法判断就丢 util 文件"**。
- 局部使用的 request/report/spec 类型允许跟随其唯一使用者所在文件，不强制进 types.go；跨 3+ 文件使用的类型必须在 types.go。
- **const 块只许整块搬动**（拆开会重置 iota / 破坏隐式值继承）：22 行块 → types.go；16144 行块 → policy_audit.go。除这两处外若发现其他 const 块，同样整块随其使用者走。
- 2 个包级 var（28 行 `inspectLaunchAgentLoadedFn`、30 行 `helperVersion`）均为无副作用初始化器（已核实），跨文件顺序安全；若拆分中发现其他有副作用的包级 var，停下报告。

### 2.2 main.go 壳文件

```go
// cmdRunRoutine MUST stay in this file. runDocsDriftCheckerRoutine and
// runRoadmapNextTaskSuggesterRoutine read this file's source at runtime
// (sourcePath: cmd/codex-orchestrator/main.go) and extractRunnableRoutineIDs
// parses the `case "..."` lines of cmdRunRoutine to list runnable routines.
// Moving or renaming this function/file breaks those routines silently.
```

`cmdRunRoutine` 函数体逐字保留（含全部 case 字符串）。`mentionsCentralDocsImpact`（main.go:10290 附近）的关键词 `cmd/codex-orchestrator/main.go`、`main_test.go` 因两个文件名都保留而继续有效——为此**测试共享 helper/fixture 留在 `main_test.go`**（见 2.4）。

### 2.3 执行方法（对 worker 的机械纪律）

0. **前置**：`which goimports || go install golang.org/x/tools/cmd/goimports@latest`；确认 `goimports` 可用后才开始（环境已核实缺失，必须先装）。安装失败即报 blocked，不许手工凑 import 硬干。
1. **基线**：写一个一次性 AST manifest 工具（放在仓库外，如 /tmp/declmanifest.go，用 go/parser + go/ast 标准库；**不许放进 cmd/codex-orchestrator/ 目录**——会混入 package main）。对目录内每个 .go 文件输出排序后的清单：每个 FuncDecl（含 receiver 类型）、每个 GenDecl 内每个 spec 的名字与种类、每个声明的 doc comment 的 hash、每个包级 var 的 initializer 文本。跑一次存 `/tmp/manifest-before.txt`；同时存 `go test -list '.*' ./cmd/... > /tmp/tests-before.txt`、`go run ./cmd/codex-orchestrator help > /tmp/help-before.txt`、`go test ./...` 全绿证据。
2. 逐个顶层声明（含其上方 doc comment 及关联注释）**剪切**到目标文件，一次一个分组；禁止复制粘贴后忘删原文（重复声明虽会被编译器抓，但浪费循环）。
3. 每个新文件头 `package main`，import 用 `goimports -w` 收敛。真实风险不是 import 循环（同包无循环概念），而是：每文件 import 完整性、误删 blank/side-effect import、平台相关 import 放错文件——goimports 后必须紧跟 `go build ./...`。
4. 每完成 3-5 个文件跑一次 `go build ./...`，不许攒到最后。
5. `inspectLaunchAgentLoadedFn` 与 watchdog 使用点同步搬入 observe_cmd.go；`helperVersion` 随 cli.go；`cmdRunRoutine` 原地不动留在 main.go。
6. 两个 commit：① 拆 main.go；② 拆 main_test.go。每个 commit 时点全部 gate 绿。

### 2.4 第二个 commit：main_test.go 拆分

- 按被测分组拆：`routines_test.go`、`pack_build_test.go`、`policy_audit_test.go`、`observe_test.go`、`roadmap_test.go`、`status_test.go` 等（以测试函数名前缀实际分布为准）。
- **共享 helper/fixture（原文件 5921-6392 附近的 createRepo/git/captureStdout/withFakeGH 等 ~14 个）留在 `main_test.go`**（文件保留，只是瘦身）——同时保住 mentionsCentralDocsImpact 关键词的有效性。
- **陷阱**：main_test.go 6038-6078 有一段字符串字面量内嵌 `func cmdRunRoutine(...)` Go 源码（docs-drift-checker 测试 fixture）——它是字符串不是声明，随其所属测试函数整体移动，不许拆开。
- 测试文件同样纳入 manifest 校验（gate 4 的 before 在拆 test 前重新采一次）。

## 3. Gates（验收标准，不绿不许报完成）

在仓库根目录执行；每个 commit 时点全部通过：

1. `go build ./...` 且 `go build -o /tmp/codex-orchestrator-split-check ./cmd/codex-orchestrator` 通过
2. `go vet ./...` 通过
3. `go test ./...` 全绿，且 `go test -list '.*' ./cmd/... > /tmp/tests-after.txt` 与基线 `diff` 为空（完整名称清单，不是数量）
4. **AST manifest 奇偶校验**：`diff /tmp/manifest-before.txt /tmp/manifest-after.txt` 为空（覆盖方法声明、块内 spec、doc comment hash、var initializer——grep 版本已被 review 否决，不许退回 grep）
5. `gofmt -l cmd/codex-orchestrator/` 输出为空
6. `git diff --check` 无空白错误
7. `go run ./cmd/codex-orchestrator help` 与 `/tmp/help-before.txt` diff 为空（同机同 Go 版本，无允许差异；如有差异先排查再判定，不许直接忽略）
8. 每个新文件 ≤ 2600 行
9. **自省约束静态检查**：`grep -l 'func cmdRunRoutine(' cmd/codex-orchestrator/main.go` 命中，且 main.go 内含 `case "docs-drift-checker"`（壳保留完整 case 表的机械证明）
10. `go test -run 'DocsDrift|RoadmapNextTask' ./cmd/...` 单独跑一次全绿（自省相关测试聚焦回归）

manifest 工具源码、before/after 两份 manifest、tests 名称清单随 handoff 提交为证据（文件放 /tmp 引用即可，不入库）。

## 4. 任务契约要点（派发时展开成完整 Dispatch Prompt）

- 分类：vertical-completion（一次完成整个拆分，不做浅切片）
- Minimum-change rationale：18782 行单文件的认知负荷无法靠配置/删除/文档解决；同包物理拆分是最小充分改动，比 internal/ 化小 4-6 倍；main.go 壳方案使自省代码零改动（对比修改扫描逻辑需连锁改 evidence 文案 + 测试期望 main_test.go:4292）
- 边界：只动 `cmd/codex-orchestrator/` 下 .go 文件；禁改 go.mod、SKILL.md、docs/、scripts/、.github/
- worktree 隔离，分支 `build/split-main-go`；禁二级 subagent
- Restart policy：manifest 校验反复不过、或 import 修补循环 → 停止，报告后从契约重启
- Handoff：分支、commit hash ×2、文件清单及各自行数、全部 10 个 gate 的实际命令输出、边界模糊声明归位清单（每条带理由）

## 5. 风险与回滚

- 行为零变化由 gate 1-4、7、9、10 机械保证；测试同包，覆盖不削弱。
- 回滚 = 丢弃分支，main 不受影响。
- 已排除风险（测绘+核实）：无 init()、无 embed、无 build tag、无 cgo、无 reflect 按名查找、子命令显式 switch、2 个包级 var 均无副作用。
- 已识别并规避的坑：运行时自省 main.go（壳方案）、const 块 iota（整块搬）、goimports 缺失（gate 0）、测试内嵌源码字符串（随函数整体移动）。
- 遗留维护债（记录不修）：mentionsCentralDocsImpact 关键词列表不含新文件名，未来 docs-drift-checker 对新文件的 central impact 识别有盲区——属既有机制限制，非本次回归；后续若做 internal/ 化一并处理。
