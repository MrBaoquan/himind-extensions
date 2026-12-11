---
name: archify
description: "把仓库、系统或流程做成可交互架构图、代码诊断和可交付 SVG；用户要画图、梳理模块关系或做架构体检时使用。"
---

# 架构图与诊断

## 适用范围

当前版本提供：

- 10 类交互式图：architecture、workflow、sequence、dataflow、lifecycle、erd、tree、class、timeline、waterfall
- 仓库代码分析：结构、耦合、复杂度和依赖问题
- README 用双主题 SVG
- 产物索引：查看、复查之前生成的 HTML

暂未开放：讲解页（explainer）、Story/视频、PR 评审包。用户提到这些时说明后续版本，不要用别的图冒充。

## 先检查运行时

首次调用、任何失败、或用户问“为什么不能用”时，先调用 `archify.runtime.status`。

插件安装到 Agent 后，进程 cwd 是插件包目录，不是用户项目。所有工作区能力都必须传 `workspace_root`（当前项目根目录）；不传会返回 `workspace_root is required`。

- Node 缺失：返回 `blocked`。把 `next_steps` 原样告诉用户，不要伪造图。
- 浏览器缺失：图仍可渲染，但 `browser-check` 会标记 `skipped`，SVG 导出不可用。
- Go/Rust 代码分析分别需要 Go 1.18+、Cargo/rustc 1.71+；TS/Py/Java 只需要 Node。

## 产物目录

每次请求新建一个目录：

```text
.archify/<type>-<slug>-<YYYYMMDD-HHMMSS>/
  candidate.json
  <slug>.html
  <slug>.finalize.json
  <slug>.browser-check.json
  artifact.json
```

不要手写 HTML，也不要把图写到 `.archify` 之外。SVG 导出可以写到 `docs/` 或项目根，但登记信息仍在 `.archify/export-*`。

## 工作流

### 1. 选型

调用 `archify.catalog.list`，按 `when` 字段选类型：

| 用户意图 | 类型 |
|---|---|
| 系统由哪些模块/服务/边界组成 | architecture |
| 步骤、审批、CI/CD、工具调用 | workflow |
| 请求链路、调用顺序、异步回调 | sequence |
| 数据从哪来、经过谁、落到哪 | dataflow |
| 订单/发布/任务的状态迁移 | lifecycle |
| 表、字段、主外键、基数 | erd |
| 仓库、模块、能力、组织分解 | tree |
| 类、接口、继承/组合/依赖 | class |
| 事故复盘、发布历史 | timeline |
| 一次请求各阶段耗时 | waterfall |

不确定时用 `archify.spec.get` 看示例，不要凭记忆猜字段。

### 2. 取证

- 代码库图：读入口、配置、manifest、import 和调用点；每个节点/边都要有源码出处，写进 `sources`。
- 纯描述图：只画用户给出的步骤、组件和关系；缺失事实先问，不要补。
- 需要更细的仓库取证规则时，调用 `archify.spec.get`：
  `{ "type": "architecture", "section": "reference", "reference": "repository-authoring.md" }`

### 3. 取规范

先看示例：

```json
{ "type": "architecture", "section": "example" }
```

复杂图再看 schema：

```json
{ "type": "erd", "section": "schema" }
```

候选必须满足 `schema_version`、`diagram_type`、`meta.title`、`meta.output`。`meta.output` 与最终 `output_path` 保持一致（工作区相对路径）。架构图用 `"layout": { "mode": "auto" }`，不要手排坐标；ERD 用表格优先布局。

### 4. 写候选

用普通文件工具写 `.archify/<type>-<slug>-<timestamp>/candidate.json`。不要在聊天里贴大 JSON。

### 5. 校验与渲染

复杂图先校验：

```json
{
  "type": "architecture",
  "candidate_path": ".archify/architecture-demo-20261201/candidate.json",
  "repo_root": ".",
  "workspace_root": "F:\\WebProjects\\my-app"
}
```

再渲染：

```json
{
  "type": "architecture",
  "candidate_path": ".archify/architecture-demo-20261201/candidate.json",
  "output_path": ".archify/architecture-demo-20261201/diagram.html",
  "repo_root": ".",
  "workspace_root": "F:\\WebProjects\\my-app",
  "browser_check": "auto"
}
```

读取返回的 `artifact`、`gates`、`diagnostics`。交付时用 `artifact.primary.path` 的绝对路径。

### 6. 修复

按 `diagnostics` 修改候选，最多两轮。不要为了过校验删掉用户要表达的关系。仍然失败就说明原因，不交付坏图。

### 7. 交付

- 先给绝对链接，再给 1–2 条关键结论。
- 只有 `visual_review=done` 才能说做过视觉检查；否则说“自动校验通过，未做视觉复核”。
- 不 recap 命令、哈希、回执。

## 代码分析

调用 `archify.analysis.prepare`：

```json
{
  "repo_root": ".",
  "workspace_root": "F:\\WebProjects\\my-app",
  "language": "auto",
  "mode": "report"
}
```

- `mode=report`：产出分析 HTML + 摘要，适合讲解和评审。
- `mode=findings`：产出 findings JSON，适合快速体检。
- `language`：auto、ts、py、java、go、rust、c、cpp；TS/Py/Java 只需 Node，Go 需 Go 1.18+，Rust 需 Cargo/rustc。
- 读返回的 `counts`、`leads`；引用 `where` 的文件和行号。
- 静态信号不是运行时故障证明，不要写成“系统坏了”。
- 交互式重分析需要常驻服务，当前版本不提供；只交付静态报告。

## 查看历史产物

- 当前工作区：`archify.artifact.list` 扫描 `.archify/`。
- 跨项目：`archify.library.list` 读取全局索引；`archify.library.reindex` 传入项目根目录，把已有 `.archify/*/artifact.json` 补进索引。
- 管理扫描目录：`archify.library.sources` 查看，`archify.library.sources.update` 用 add/remove/replace 维护。
- 打开或定位：`archify.library.open`，`action=open|reveal`。
- 移除索引：`archify.library.remove`，只删索引，不删项目里的文件。
- 索引在插件数据目录，产物仍在各项目；`missing=true` 说明文件已被移动或删除。
- Workbench 里也可以直接打开「架构产物库」视图。

## SVG

`archify.diagram.export` 的 `theme=both` 会生成明暗两份 SVG。给 README 优先用 SVG：

```json
{
  "type": "architecture",
  "candidate_path": ".archify/architecture-demo-20261201/candidate.json",
  "output_path": "docs/architecture.svg",
  "workspace_root": "F:\\WebProjects\\my-app",
  "theme": "both"
}
```

## 失败处理

- `blocked`：把 `next_steps` 原样告诉用户；只有用户接受时才降级为 Mermaid 文本。
- 类型不支持：只承诺 10 类图；explainer、Story、PR 说明后续版本。
- 浏览器缺失：用 `browser_check=off` 或 `auto`，并明确 `browser-check=skipped`。
- 分析超时：把 `repo_root` 指向子模块根（需有 `go.mod`、`Cargo.toml` 或 `package.json`），或改用 `mode=findings`；`scope` 只在 PR/base/head 模式可用。

## 参考

- `references/artifact-types.md` — 10 类图的选型与边界
- `references/authoring.md` — 取证、节点/边、布局与常见诊断
- `references/delivery.md` — 产物契约、回执、可视复核与链接
- `references/analysis.md` — 代码分析的读法与限制
