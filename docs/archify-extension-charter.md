# Archify 扩展章程

## 目标

把 [Archify](https://github.com/tt-a1i/archify) 作为 HiMind 扩展交付：用户在工作区里说“画架构图 / 梳理依赖 / 做架构体检”，即可得到可交互 HTML、双主题 SVG 或代码分析报告，并能被其他 Agent 客户端通过能力调用。

扩展的职责是 **能力网关 + 产物层**，不是重写 Archify。

## 非目标

- 不重写渲染器、解析器、诊断算法
- 不做常驻 HTTP 服务、不做 Docker
- 不做在线绘图编辑器、图表/仪表盘
- v1 不做 PNG/PDF、讲解页、Story/视频、PR 评审包
- 不自动升级上游

## 架构

```text
Agent / Workbench
  └─ Skill  com.himind.skill.archify        知识：选型、取证、调用、修复、交付
       └─ Plugin  com.himind.archify        确定性：运行时、渲染、校验、分析
            ├─ runtime/archify-3.3.3.zip   固定版本 + SHA-256 + Apache-2.0 NOTICE
            ├─ runtime/manifest.json
            └─ node（PATH / HIMIND_NODE_PATH / 可选内置）
```

- 插件通过 stdio JSON-RPC 暴露能力，一次调用起一个 Node 子进程。
- 上游 skill 包 5.5 MB / 448 个文件 / 解压约 22 MB，无 node_modules。
- 产物写入 `<workspace>/.archify/`，每个目录带 `artifact.json` 索引。

## 能力范围

M1（当前）：

- runtime.status、catalog.list、spec.get
- diagram.validate、diagram.render、diagram.export（10 类图）
- analysis.prepare（report / findings）
- artifact.list、artifact.check
- 产物库 L1：全局索引、library.list/open/remove/reindex/sources、Workbench 视图

M2：explainer、story、产物库缩略图与对比。
M3：PR 评审包、architecture compare、analysis drift、品牌标记。

## 产物契约

每次成功返回 `artifact`：

- `primary`：绝对路径、格式、大小、SHA-256
- `sidecars`：回执、浏览器证据、SVG、摘要
- `gates`：validate / deliver / check / browser-check
- `visual_review`：`not-requested` / `skipped` / `done`

产物路径必须位于工作区的 `.archify/`；SVG 可写 `docs/`，登记信息仍在 `.archify/export-*`。

## 运行时策略

| 依赖 | 策略 |
|---|---|
| Node ≥18 | v1 依赖外部 Node；缺失时 `blocked`，技能降级为 Mermaid 文本 |
| Chrome/Edge | 自动探测；缺失时跳过浏览器门禁，SVG/视频不可用 |
| Go / Cargo | 仅代码分析对应语言需要 |
| `gh` | M3 PR attach 才需要 |

固定上游 3.3.3，`--no-update-notice`，不联网更新。

## 验收

- `go test ./...`（插件 + 工具链）通过
- `himind-repo-check` 通过
- 干净安装后能渲染 architecture，四道门禁通过
- 坏候选返回可修复诊断，不产坏图
- 缺 Node 返回 `blocked` + `next_steps`
- `.hmpkg` 约 8 MB，含许可证与固定 zip

## 已知限制

- 上游 `code-analysis prepare` 的交互式重分析需要常驻服务，当前只交付静态报告。
- 产物库 L1 已提供概览、项目分组、筛选/排序、数据源、打开和定位；缩略图、收藏复制和跨项目对比在 M2/M3。
- 视频和 Story 依赖 Chrome 的 H.264 编码能力。
- Rust 首次分析会编译 helper，完整 Tauri 仓库可能超过 900 秒；当前返回 `timed_out`，M2 需要 job 模式或预热流程。
