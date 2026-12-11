---
name: extension-authoring
description: 为 HiMind 插件、技能、工作流及相关扩展撰写场景、开发、验证不可变候选，并在明确授权后预览和发布。按用户选定源码仓的规则执行；不用于普通软件开发或运行已有工作流。
version: 1.3.1
---

# HiMind 扩展创作

AI 对话是主创作入口；帮助中心只发现技能和工作流。使用当前用户选定的工作区，不把普通任务模板送进未绑定源码的项目对话。创建前先检查当前仓库、已有工程和 Agent Capability，决定修改现有工程还是新建。

## 开工前

1. 读取 Git 根、README、适用的 AGENTS.md、聚合工程清单和发布合同，按 references/repository-strategy.md 判断布局。不要移仓或发往其它来源。
2. 用 system.capability.search/describe 核对当前可用的 Agent API；客户端需要时再 activate。把同一个绝对 workspace_root 传入 preflight。确认返回路径是本次请求，不依赖他会话遗留绑定。
3. 只在 plugin、skill、workflow 三类调用统一 MCP preflight/test；expert、instruction 和 asset_pack 严格遵守架构矩阵里的专用边界。
4. 按需求选择类型，再读类型参考；复用已有能力而不是先造重复插件。先定可验证输出、适用范围、失败恢复和所需权限。
5. 如要加入用户场景说明，先读 references/help-contribution.md。当前源码为 plugin/skill/workflow 提供 Help v2 校验和目录适配，Plugin 仍兼容 v1；先核对连接实例的实际构建和 Schema，再生成显式包内说明。不从 README/SKILL.md 抽取，也不把提示词当权限。expert/instruction/asset_pack 的共同字段仅为设计边界，当前没有目录适配。
6. 对扩展仓使用当前仓库提供的 scaffold、validator、RepoCheck 和 ReleasePlan；对现有扩展保留原 ID 与发布版本，修改发布内容前正确升语义版本。

## 开发到候选

1. 缺项目时调用对应 scaffold，并读回新清单、ID、版本、targets 与仓库 Git 状态；模板值只是默认，必须符合当前仓库的正式 gate。按仓库合同将工程登记进 extensions.json（单扩展仓也可用单成员清单），再用 extension.distribution.target.get 的无 kind/id 查询刷新并核对该工程；无法发现时先解决正常源码登记，不让默认 workbench 目标掩盖未绑定仓库。
2. 使用对应 validate；插件执行 extension.plugin.build；技能/Workflow 使用当前 Agent API 做 validate/package/build。失败时根据结构化错误定向修复。
3. 插件和技能 Candidate 保存 package_path，Workflow 从 source_root 冻结。测试必须指向保存后返回的 id/version/Candidate SHA，不接受未落在同一源码根的报告。
4. extension.test(kind,id,version)，保存原始测试结果与 Candidate SHA。插件 JSON-RPC transport、Skill 客户端可读取和 Workflow 静态 dry-run 都不能冒称业务端到端通过。
5. 本地激活要单独确认类型路径：plugin/workflow 用匹配 SHA 的候选激活；skill 仅当 project_ids 明确含 skill:<id> 时用 extension.workspace.build 完成实际客户端投影并核对。禁止对单一技能误传全工作区构建。

## 交付与远端分发

默认交付源修改、仓库检查结果、不可变 Candidate ID/version/SHA、测试原件及未覆盖范围，不自行操作远端。

需要发布时，先调用 extension.distribution.target.get 和 extension.distribution.preview，只读审阅仓库、分支、目标、摘要、依赖锁、签名和账号资格。准备好展示同一 Candidate 和确切远端目标后，先从用户取得本次发布授权，再调用 extension.distribution.publish；最后调用 extension.distribution.state.get，并逐目标核验 GitHub Release、Catalog 和/或工作台审核记录。失败/partial 保留原记录，对未完成目标做有证据的幂等重试；遇到同名不同摘要先停止。

若 MCP/账号/签名/客户端 projection 不可用，完成仍可进行的本地 gate，明确列出现场步骤；不改账号、production client、私钥或组织策略。详细合同见 references/release.md。
