---
name: extension-authoring
description: 为 HiMind 插件、技能、工作流及相关扩展撰写场景、开发、验证不可变候选，复用已有范围或在新增远端影响时授权后发布。按用户选定源码仓的规则执行；不用于普通软件开发或运行已有工作流。
version: 1.4.1
---

# HiMind 扩展创作

AI 对话是主创作入口；帮助中心只发现技能和工作流。使用当前用户选定的工作区，不把普通任务模板送进未绑定源码的项目对话。创建前先检查当前仓库、已有工程和 Agent Capability，决定修改现有工程还是新建。

## 本机审批与执行边界

- 本机只使用「标准」和「完全放行」两个档位。标准在已登记的可信扩展工作区内允许日常读取、修改、构建、测试、打包和保存候选零弹窗；超出工作区、能力或完整参数范围的新影响只创建一次精确范围授权，并由 ApprovalManager 记录、过期和撤销。
- 完全放行是本机实例的明确策略。生效期间来源审核、安装、激活、工作流、定时任务和已有待审请求按 `full_access_profile_auto_approved` 自动继续；撤销、过期、身份变化或策略读取失败后，尚未执行的操作重新按标准判定。不能把待审状态或 Skill 文案当作授权。
- 审批策略设置与待审决议由受信宿主管理入口办理；受信 AI/MCP 会话可申请、查询或撤销精确范围，但申请不是批准。插件 WebView、插件会话和业务扩展不能调用宿主管理命令。业务系统的本人签批见 references/business-signoff.md，不能由本机完全放行或工具调用代替。

## 开工前

1. 读取 Git 根、README、适用的 AGENTS.md、聚合工程清单和发布合同，按 references/repository-strategy.md 判断布局。不要移仓或发往其它来源。
2. 用 system.capability.search/describe 核对当前可用的 Agent API；客户端需要时再 activate。把同一个绝对 workspace_root 传入 preflight。确认返回路径是本次请求，不依赖他会话遗留绑定。
3. 标准模式下，先核对 `workspace.registry.project.list` 中是否把本次 `workspace_root` 作为 exact root、manual 来源登记。扩展开发台的“添加工作区”只登记创作目录，不自动授予标准模式的工作区信任；需要时由用户明确选择根目录，再通过工作区登记 UI 或 `workspace.registry.project.upsert` 的 `add_paths` 按 `role=root`、`source=manual`、`confidence=exact` 绑定。不要将 scan/import 推断、父目录或相似路径当作信任。扩展聚合根和单扩展根按本轮传入的实际 workspace_root 分别核对。
4. 只在 plugin、skill、workflow 三类调用统一 MCP preflight/test；expert、instruction 和 asset_pack 严格遵守架构矩阵里的专用边界。构建只测试、打包并冻结候选，不安装、激活或投影。
5. 按需求选择类型，再读类型参考；复用已有能力而不是先造重复插件。先定可验证输出、适用范围、失败恢复和所需权限。
6. 如要加入用户场景说明，先读 references/help-contribution.md。当前源码为 plugin/skill/workflow 提供 Help v2 校验和目录适配，Plugin 仍兼容 v1；先核对连接实例的实际构建和 Schema，再生成显式包内说明。不从 README/SKILL.md 抽取，也不把提示词当权限。expert/instruction/asset_pack 的共同字段仅为设计边界，当前没有目录适配。
7. 对扩展仓使用当前仓库提供的 scaffold、validator、RepoCheck 和 ReleasePlan；对现有扩展保留原 ID 与发布版本，修改发布内容前正确升语义版本。

## 开发到候选

1. 缺项目时调用对应 scaffold，并读回新清单、ID、版本、targets 与仓库 Git 状态；模板值只是默认，必须符合当前仓库的正式 gate。按仓库合同将工程登记进 extensions.json（单扩展仓也可用单成员清单），再用 extension.distribution.target.get 的无 kind/id 查询刷新并核对该工程；无法发现时先解决正常源码登记，不让默认 workbench 目标掩盖未绑定仓库。
2. 使用对应 validate；插件执行 extension.plugin.build；技能/Workflow 使用当前 Agent API 做 validate/package/build。失败时根据结构化错误定向修复。
3. 插件和技能 Candidate 保存 package_path，Workflow 从 source_root 冻结。测试与确认必须携带保存后返回的 id/version、workspace_root 和完整 Candidate SHA；Agent 会重新读回并拒绝同版本不同摘要。
4. `extension.test(kind,id,version,workspace_root,candidate_sha256)` 保存原始测试结果与 Candidate SHA。插件 JSON-RPC transport、Skill 客户端可读取和 Workflow 静态 dry-run 都不能冒称业务端到端通过。
5. 本地试用使用对应 `extension.<plugin|skill|workflow>.candidate.activate`，携带同一 id/version、workspace_root 和 Candidate SHA；读回激活收据与类型实际效果。已有明确测试并启用的授权或有效范围可直接复用，缺范围时仅确认新增影响。`extension.workspace.build` 只构建、测试和冻结候选，不激活或投影。先 describe 核对当前实例合同；旧版缺 Skill 激活入口时报告限制，不以构建代替激活。

## 交付与远端分发

默认交付源修改、仓库检查结果、不可变 Candidate ID/version/SHA、测试原件及未覆盖范围，不自行操作远端。

需要发布时，先调用 extension.distribution.target.get 和 extension.distribution.preview，只读审阅仓库、分支、目标、Candidate SHA、依赖锁、签名和账号资格。发布调用必须带回该预览的 `preview_revision` 与 Candidate SHA，Agent 会在副作用前重新核对并拒绝漂移。已有明确任务发布范围覆盖该候选和目标时复用；缺范围才取得一次授权。本机完全放行不扩大任务的远端发布范围，签名、哈希、来源和账号权限是执行条件，不是额外对话确认。随后调用 extension.distribution.publish 和 extension.distribution.state.get，并逐目标核验 GitHub Release、Catalog 和/或工作台审核记录。失败/partial 保留原记录，对未完成目标做有证据的幂等重试；遇到同名不同摘要先停止。

若 MCP/账号/签名/客户端 projection 不可用，完成仍可进行的本地 gate，明确列出现场步骤；不改账号、production client、私钥或组织策略。详细合同见 references/release.md。
