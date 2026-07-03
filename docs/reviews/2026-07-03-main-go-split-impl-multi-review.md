# Multi-Review：main.go 拆分 IMPL（2026-07-03）

对象：`docs/impl/2026-07-03-main-go-file-split-IMPL.md`（初稿）
Reviewer：Codex/GPT（C，stdin-only）、Pi/DeepSeek（P，可读仓库）、Kimi/K2.7（K，可读仓库）
主对话已对关键声称做代码核实（标 ✓）。

## Findings（合并，按严重度）

| # | 级别 | 来源 | Finding | 处置 |
|---|---|---|---|---|
| 1 | P1 | P+K | 生产代码两处硬编码读取 `cmd/codex-orchestrator/main.go` 源文件（main.go:10145 `runDocsDriftCheckerRoutine`、11234 `runRoadmapNextTaskSuggesterRoutine` ✓），`extractRunnableRoutineIDs`(15464 ✓) 按 `func cmdRunRoutine(` 文本提取 routine ID。删除 main.go → 两个 routine 运行时崩，8 个 gate 全检不出（测试用 t.TempDir 自建 fixture）。 | 采纳 K 方案：保留 main.go 为只含 `cmdRunRoutine` 的薄壳 + 约束注释。P 的"改为扫描全部 *.go"方案会连锁改 evidence 文案和测试期望（main_test.go:4292），留作后续可选 |
| 2 | P1 | C | gate 4 的 grep 符号校验漏方法声明 `func (r T) ...`、const/type/var 块内条目、多行签名、注释——不能声称"机械保证零变化" | 采纳：改为 AST manifest（go/parser 一次性小工具，含 receiver、GenDecl 每个 spec 名、doc comment hash），拆前后 diff 为空 |
| 3 | P1 | C | const 块部分搬动会重置 iota / 破坏隐式值继承；初稿"两个 const 块中属于全局的部分"的表述是危险指令 | 采纳：const 块只许整块搬。22 行块 → types.go；16144 行块（policy 规则 ID，K 核实）→ policy_audit.go，与规则函数同文件（同时解决 K-high 的归属矛盾） |
| 4 | P1 | C | 包级 var 初始化顺序跨文件可能变化，副作用初始化器有风险 | 核实后降级为验证项：全文件仅 2 个包级 var（28 行函数引用、30 行字符串字面量 ✓），均无副作用、互不依赖。manifest gate 顺带枚举 var initializer 兜底 |
| 5 | P2(high) | P+K | 环境无 goimports（✓ which 为空），2.3 的 import 收敛步骤会直接卡死，触发"补丁摞补丁"重启条件 | 采纳：加前置步骤 gate 0 |
| 6 | P2 | C+K | 测试计数 gate 不可靠：`grep -c "^=== RUN"` 混入 t.Run 子测试（K）、只比数量删一加一也过（C） | 采纳：改用 `go test -list '.*' ./cmd/...` 完整名称清单拆前后 diff |
| 7 | P2 | C | `go build -o /dev/null ./...` 多包时不通用 | 采纳：`go build ./...` + 单独 `go build -o /tmp/… ./cmd/codex-orchestrator` |
| 8 | P2 | C | 注释/指令保真无 gate（Deprecated:、nolint 等） | 采纳：并入 manifest 的 doc comment hash |
| 9 | P2 | C | "import 循环整理"不是同包拆分的坑；真实坑是每文件 import 完整性、误删 side-effect import | 采纳：改写 2.3 措辞 |
| 10 | P2 | P | 边界函数 `validateRoutineSpec`(18277)/`printRoutineValidationReport`(18337) 无归属 | 采纳：归 routine_dispatch.go |
| 11 | P2 | K | `stringList`(122) 及方法、`RuleSource`/`RuleProposal`、`githubReleaseView`/`Asset` 无归属 | 采纳：stringList→cli.go；Rule*→routine_dispatch.go；githubRelease*→routines.go |
| 12 | P3 | C+K | 小 util 文件过多成"杂物抽屉"（C：禁止"无法判断就丢 util"；K：建议合并小文件） | 采纳：budget_coverage 并入 task_inspect、map_status 并入 print_util（-2 文件）；边界声明必须写归位理由，不许默认丢 util |
| 13 | P3 | C | types.go 堆 60+ struct 固化全局粘合 | 部分采纳：局部 request/report/spec 类型允许归实现文件，核心域类型留 types.go；不强求（本轮是物理拆分不是类型所有权重构） |
| 14 | P3 | C | main.go 保留薄入口更符合 Go 惯例 | 与 #1 的修复自然一致（main.go 保留壳） |
| 15 | P3 | C+K | 第三方案记录不足（C：渐进抽 leaf 包）；mentionsCentralDocsImpact 关键词维护债（K，main.go:10290） | 记录：IMPL 非目标节补充渐进抽包路径；#1 保留 main.go/main_test.go 文件名后关键词继续有效，新文件未列入是既有限制非本次回归 |
| 16 | P2 | P | gate 7 help 字节比较的假阳性预案缺失 | 采纳：备注同机同 Go 版本执行、无允许差异 |

**多家共识（高可信）**：同包拆文件方向三家均认可成立、internal/ 化推迟的决策三家均未推翻；gate 需从"grep+计数"升级为"AST manifest + 名称清单"（C+K+P 各自从不同角度指向）。

**跨模型价值实证**：C（stdin-only）贡献了全部机械校验类 P1；P/K（可读仓库）贡献了 stdin 视角原理上抓不到的运行时自省 P1。
