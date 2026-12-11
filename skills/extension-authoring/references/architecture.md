# 架构与客户端支持矩阵

AI 对话是创作主入口。分工是：AI 负责需求澄清、仓库理解、类型判断和修改；插件/工作流清单保存执行合同；Agent 提供 Capability Gateway、权限审批、工具、候选存储、激活与分发；选定 Git 仓保存源代码和源码门禁。帮助中心只帮助发现这些能力。

## 开发资产类型

| 类型 | 主职责 | 当前可确认的入口/边界 |
| --- | --- | --- |
| 插件 | 确定性 Capability、数据/设备/网络处理，可选领域 UI | 内核 scaffold/validate/build/package；候选 save/test/confirm；MCP 本地 activate/rollback。默认插件模板目前为 Windows x64 Go + JSON-RPC stdio；extension.plugin.build 执行 Go test ./... 和 go build。 |
| 技能 | AI 触发条件、步骤、判断、已登记 Capability 的编排与降级 | 内核 scaffold/validate/package；候选 save/test/confirm。本机客户端投影在 candidate test 中临时同步并恢复。通过 extension.workspace.build(project_ids:["skill:<id>"]) 经内核测试、确认和本机 activation；当前没有独立的 Skill candidate activate 操作。 |
| 工作流 | 步骤图、持久运行、审批、Loop、依赖 Lock 和 Artifact | 内核 scaffold/validate/build/package；候选 save/test/confirm；MCP activate/rollback。工作流静态报告明确列出 Runtime、副作用、审批恢复和平台交付等未覆盖场景；真实运行仍需验收。 |
| 专家 | 可组合的工作法与输出约定，不授予工具权限 | 开发台可建立/构建/测试/激活；MCP 的专家 list/install/retire 是消费管理接口，统一创作预检/候选测试与普通分发发布当前不覆盖。 |
| 项目规则 | 客户端/项目/目录作用域的持续约定 | 开发台专用工程及本机规则库；统一 MCP candidate lifecycle 和公开扩展分发当前未接通。不要将规则文件当 Skill 或权限来源。 |
| 素材包 | 由消费者读取/解释的固定数据资源 | 独立 .hmpack 与 asset.pack.* 校验/安装；不注册 Capability、不执行包内脚本，不是上表的可执行工程类型。 |

当前 Agent 主源的统一 extension.authoring.preflight / extension.test 接受 plugin/skill/workflow；所有创作工具/能力必须依据会话中现有的 Schema 与 version，而不是把开发台五个 kind 推断成 MCP 五类。Help v2 的源码适配覆盖 plugin/skill/workflow，Plugin 兼容 v1；其余三类尚无 Help adapter。连接实例是否已部署、包是否安装和模型会话是否加载仍分别核验，不能只看同一个 Agent 版号。

## 对话客户端支持

| 对话来源 | 创作入口 | 能力发现和边界 |
| --- | --- | --- |
| HiMind 对话 | Agent UI 在扩展工作区启动时准备扩展创作 Skill，并请求绑定源码路径 | 使用当前 Agent 会话可见的 Capability。每次对话仍显式读取目标、preflight 并检查候选报告。 |
| Codex / 其它 MCP AI 客户端 | 客户端自己加载 agent-skills Skill，并连接 HiMind Agent MCP | 从 Bootstrap 的 system.capability.search/describe/activate 发现并激活本轮工具。工具 Schema 是事实源。若同一 MCP 会话不能动态刷新工具表，使用 system.capability.invoke。 |
| 不支持 HiMind MCP 的客户端 | 可用其原生 Skill/agent 文件能力读取 skill 包，也可在所选 Git 根用其原生文件和终端工具开发 | 有 Skill 文件并不等于拥有 Agent 候选、审批、受管凭据或分发能力；缺少 MCP 能力就停在本地/仓库合同验证，准确标记不能完成的 Agent 阶段。 |

Help Center 与创作 Skill 也要按真实客户端区分：Help 只说明已发现扩展能力。HiMind 对话可暂存任务草稿的前提是当前会话绑定了目标扩展开发 workspace；外部 MCP 客户端若缺绑定，不得复用普通项目对话入口，显示复制/适配方式和限制即可。

不能把“技能安装成功”“MCP 服务器在设置中存在”或“工具出现在列表”当成当前会话已加载/激活，也不能把离线夹具当成 Codex 真实对话验收。

## 生命周期

选定源码仓 / 检查规则 → 决定类型并复用 → scaffold/改源码 → 仓库门禁 → Agent build/package → Candidate 保存并固定 SHA → extension.test → confirm →（按类型本地激活与读回）→ 分发目标预览 → 用户明确授权 → 发布各目标 → 逐目标回读 Release/Catalog/审核台账/安装资格。

Candidate SHA 是开发、测试、本地激活和发布之间的身份。内容变化后重跑受影响步骤；不把不同 SHA 的报告拼成“测试通过”。Workflow 需同时校验 Candidate SHA 和 extension-lock SHA。取消/回滚/重试采用各自类型真实生命周期，不额外创造同 ID 工具插件或客户端私有项目 DB。
