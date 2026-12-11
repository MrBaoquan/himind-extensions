# Archify 插件

把 Archify 3.3.3 的渲染、SVG 导出和代码分析封装成 HiMind 本地能力。插件只做运行时定位、参数校验、进程调用和产物登记，不重写上游算法。

## 运行时

| 依赖 | 用途 | 缺失时 |
|---|---|---|
| Node.js ≥18 | 所有渲染 | 能力返回 `blocked` |
| Chrome / Chromium / Edge | 浏览器门禁、SVG | 图仍可交付，`browser-check=skipped` |
| Go 1.18+ | Go 代码分析 | 仅 Go 分析 `blocked` |
| Cargo / rustc 1.71+ | Rust 代码分析 | 仅 Rust 分析 `blocked` |

Node 通过 `HIMIND_NODE_PATH`、`ARCHIFY_NODE`、插件内 `runtime/node/node.exe` 或 PATH 查找。浏览器可用 `ARCHIFY_CHROME` 指定。

插件安装到 Agent 后，进程 cwd 是插件包目录，不是用户项目。所有工作区能力（render/export/analysis/artifact/library.reindex）都必须传 `workspace_root`，否则返回 `workspace_root is required`。直接命令行开发时可用 `ARCHIFY_WORKSPACE_ROOT` 作为回退。

## 能力

- `archify.runtime.status`
- `archify.catalog.list`
- `archify.spec.get`
- `archify.diagram.validate`
- `archify.diagram.render`
- `archify.diagram.export`
- `archify.analysis.prepare`
- `archify.artifact.list`
- `archify.artifact.check`

## 产物库

每次成功渲染/分析会写一条全局索引到：

```text
HIMIND_PLUGIN_DATA_ROOT/archify/library/records/
```

产物文件仍在各项目的 `.archify/` 下，索引只保存元数据和绝对路径。Workbench 中的「架构产物库」视图提供概览统计、按项目分组、搜索/排序/门禁筛选、详情与打开/定位；`archify.library.reindex` 用于把已有项目补进索引，`archify.library.sources` / `archify.library.sources.update` 管理扫描目录。

## 运行时包

`runtime/archify-3.3.3.zip` 是固定版本的上游 skill 包，SHA-256 记录在 `runtime/manifest.json`。首次调用时解压到：

```text
HIMIND_PLUGIN_DATA_ROOT/archify/runtime/3.3.3/
```

没有 `HIMIND_PLUGIN_DATA_ROOT` 时使用用户缓存目录下的 `himind-archify/`。

## 构建与测试

```powershell
cd plugins/archify
go test ./...
go build -o bin/archify.exe .
```

手工冒烟（PowerShell）：

```powershell
$env:ARCHIFY_WORKSPACE_ROOT = (Resolve-Path ../..).Path
'{"jsonrpc":"2.0","id":1,"method":"archify.runtime.status","params":{}}' | .\bin\archify.exe
```

打包：

```powershell
go run ./tools/cmd/himind-plugin-stage -path plugins/archify -output .tmp/stage-archify -entry bin/archify.exe
go run ./tools/cmd/himind-plugin-package -path .tmp/stage-archify -output .tmp/archify.hmpkg
```

## 长任务

Rust 代码分析第一次使用会编译 Archify 的 helper，并可能下载 `syn` / `proc-macro2` / `quote` / `serde_json` 等锁定依赖；大仓库可能超过 900 秒。超时会返回 `timed_out=true`、`detail` 和 `next_steps`，不会返回半成品。建议先预热 helper，或把 `repo_root` 指向子 crate，而不是整个 Tauri 仓库。

## 许可证与升级

上游 Archify 为 Apache-2.0，许可证和 NOTICE 在 `LICENSES/archify/`。版本固定在 `runtime/manifest.json`，不自动升级；升级时替换 zip、更新 SHA-256 和 commit，并跑完十类图的回归冒烟。
