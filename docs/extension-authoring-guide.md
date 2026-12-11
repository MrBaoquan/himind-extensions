# HiMind 扩展 AI 开发规范

更新：2026-12-12。本规范用于普通创作者通过 HiMind 对话或 Codex 等外部 AI 客户端，在自己选定的源码仓库中开发、验证和交付扩展。

**实现状态：**本文依据 Agent 0.3.95 开发源码、内置扩展开发工具契约 1.6.0、扩展创作 Skill 1.3.1 的当前工作树整理。生成物、发布合同与 plugin/skill/workflow Help v2 源仓门禁已有源码实现与定向验证；三类 Candidate 链已有任务专用实例的真实 stdio 协议验收。尚未完成安装审批、目标模型对话及全部客户端现场验收。运行时以连接实例实际返回的构建身份、Capability Schema、权限和报告为准，不能凭本文件或相同版本号推定已经可用。

## 1. 从 AI 对话开始

核心创作入口是 AI 对话。创作者说明问题、使用场景、所选源码仓库和验收结果，AI 通过扩展创作 Skill 与 Agent 工具完成开发闭环。帮助中心负责介绍能力、适用条件和入口；帮助中的任务提示只生成可审阅草稿，不代替对话、执行或审批。

例如：

> 在当前源码仓库里制作一个读取工程状态的 HiMind 扩展。先读取仓库约定并说明类型和目录选择，再实现、定向验证和生成候选。先交付发布预览，不执行远端发布。

AI 先读取当前 Git 根、README、适用的 AGENTS.md、源码登记和现有扩展，再做决定。无论从 HiMind 对话还是外部客户端开始，都使用同一个已选源码根、扩展 ID、版本和 Candidate SHA-256。对话工具或技能尚不可用时，明确说明缺少的环节，完成仍能执行的本地检查，不伪造工具调用结果。

## 2. 先选类型，再选实现

Agent 开发台有五种工程类型；统一 MCP 创作预检与测试目前覆盖前三种。素材包是另一个独立资产体系。

| 类型 | 承载内容与典型文件 | 制作与生命周期边界 |
| --- | --- | --- |
| Plugin | 确定性操作、协议/格式处理、文件/设备/网络能力及领域 UI；plugin.json、程序、可选 ui/assets/help | 使用统一创作链与插件候选接口。需要新增实际能力时选择；可通过宿主已授权能力调用 AI。 |
| Skill | 按需触发的知识、判断、能力组合与降级方法；skill.json、SKILL.md、references/agents/assets | 使用统一创作链、技能候选与客户端投影。优先组合已有 Capability，不让模型模拟确定性工具。 |
| Workflow | 可复用步骤图、依赖、状态、审批、分支、循环与交付合同；workflow.json、schemas/prompts/ui | 使用统一创作链与 Workflow Candidate/lock。需要可恢复执行和明确交付语义时选择。 |
| Expert | 工作方法、角色指引、输出约定和引用；expert.json、EXPERT.md | 使用开发台和专家库专用路径；不增加工具、权限或执行器。统一 MCP preflight/test 与公开 Catalog 发布不覆盖它。 |
| Instruction | 指定全局、项目或目录范围的持续规则；instruction.json、INSTRUCTIONS.md | 使用规则库与专用工程路径。作用域、投影和本地发布单独核验，不套用前三类远端发布合同。 |
| Asset pack | 图片、模板、音频、字体等非执行素材及使用约定 | 使用 asset.pack.* 专用合同。可被扩展引用，但不是 Plugin、Skill 或 Workflow，不注册执行能力。 |

feature_pack 是协同安装的分发组合；connector/provider 是职责角色；readonly-tool/job-worker/ui-tool 是 Plugin 模板。它们不是新的工程种类。MCP、CLI、HTTP、桌面 UI 和外部 AI 客户端是入口或投影目标，也不构成新的扩展类型。

## 3. 源码仓库由创作者选择

聚合仓和单扩展仓都合法；仓库布局不改变每个扩展独立的 ID、版本、候选和制品。

| 布局 | 适用情形 | AI 应保留的约定 |
| --- | --- | --- |
| 聚合仓 | 多个扩展有共同 owner、维护权限和相近发布节奏 | 遵循已有 plugins/skills/workflows/experts 等目录和 extensions.json 登记；成员仍独立发布。 |
| 单扩展仓 | 需要独立访问控制、知识产权、维护者或交付生命周期 | 遵循根清单或仓库已声明的子目录，不擅自搬迁成聚合仓布局。 |

仓库决策顺序：

1. 先采用用户明确选择的仓库和落点。
2. 读取 Git 根、分支、HEAD、未提交与新增文件，保护在途改动；再读 README、AGENTS.md、CI、清单和发布约定。
3. 核对扩展是否已存在、ID 是否被占用，以及当前仓库是否是上游镜像。镜像仓不作为新原创内容的默认落点。
4. 规则不足时，给出目录、类型、ID、依赖、发布目标和理由的可审阅方案，不静默创建、搬迁或重配远端仓库。
5. 分别确认工作区、仓库和分发目标；本地路径不能用来推断远端 owner 或发布权限。

extensions.json 是聚合源码登记；.himind/catalog.json 是由已发布制品事实生成的分发目录。未发布工程可以登记在前者而不在后者；Catalog 为空不等于源码仓没有扩展。当前 RepoCheck 支持 Plugin、Skill、Workflow 和 Expert 源码登记，不接受 Instruction 或 Asset pack 记录。

## 4. 工具、技能与宿主各负其责

com.himind.extension-development-tools 已随 Agent 内置发布，当前开发源码契约为 **1.6.0**。不要另造或安装同 ID 外置工具插件。Agent 版本、内置能力版本、创作 Skill 版本和业务扩展版本互相独立。

| 层 | 职责 |
| --- | --- |
| 扩展创作 Skill | 指导 AI 选型、理解仓库规则、复用、实现、验证与交付；见 [Skill 入口](../skills/extension-authoring/SKILL.md) 与 [清单](../skills/extension-authoring/skill.json)。 |
| Agent 内置工具 | 环境预检、三类 scaffold/validate/build/package，以及现有候选与激活能力。 |
| Agent 宿主 | 身份、Capability 注册/路由、审批、凭据 broker、受管数据、生命周期、工作流执行与分发台账。 |
| 源仓工具 | RepoCheck、类型 validator、ReleasePlan、构建打包和 Catalog 派生规则；不通过提示词重写一套。 |
| AI 客户端 | 加载 Skill、发现并调用真实工具，使用自己的工作区与权限机制；投影存在不等于对话已加载。 |

当前默认 Plugin 构建器会在目标插件工程运行 go test ./... 再 go build。这是目标工程测试，不是整个扩展聚合仓全测。非 Go 插件按已支持的运行协议与该工程真实构建合同处理；默认 Go 脚手架不代表运行协议只支持 Go。Skill 和 Workflow 的内核结构校验、打包不要求 Go。

内置能力缺失时先查 Agent 版本、注册与连接；编译缺 Go 时处理工具环境；缺 Skill 时处理安装或投影。不要统一解释成“安装扩展开发工具”。

## 5. 当前可调用范围

能力输入以 system.capability.describe 返回的 Schema 为准。下表是当前源码边界，实际客户端还需验证连接与激活。

| 环节 | Plugin | Skill | Workflow |
| --- | --- | --- | --- |
| extension.authoring.preflight / extension.environment.preflight | 支持 | 支持 | 支持 |
| 类型工具 | scaffold/validate/build/package；build 默认使用 Go | scaffold/validate/package | scaffold/validate/build/package |
| 冻结 Candidate | 类型 candidate.save，传 package_path | 类型 candidate.save，传 package_path | 从 source_root 冻结包和 lock |
| extension.test(kind,id,version) | 支持 | 支持 | 支持 |
| extension.revision.create | 支持 | 支持 | 不接受；使用 Workflow 现有版本路径 |
| 本地试用 | extension.plugin.candidate.activate | 工作区构建/技能投影路径，不猜同名 activate API | extension.workflow.candidate.activate |
| 分发预览/发布/状态 | 三类共用 extension.distribution.*；发布需确认候选并满足目标合同 | 同左 | 同左，额外绑定 extension-lock |

专家、规则和素材包不传入统一三类接口。开发台可以创建不代表统一 MCP 生命周期或跨客户端运行已齐备。专用入口不可用时列明限制，不编造能力 ID，也不直接修改生产客户端文件来代替生命周期。

## 6. 从源码到不可变候选

1. **定义结果。** 写清用户、触发和不适用场景、输入输出、持久数据、外部副作用、失败恢复、调用方与本轮结束条件。先查扩展、Capability 和 SDK，说明复用、扩充或新建的理由。
2. **发现工具与绑定。** 用 system.capability.search/describe，客户端需要时再 activate。给 extension.authoring.preflight 显式传 kind 和本轮绝对 workspace_root，核对返回工作区及 source=request；环境预检只传 Schema 支持的参数。按 blockers[].code、next_steps 等结构化字段处理。
3. **制作工程。** 在支持的调用中携带同一源码根；读回 ID、版本、namespace、分发目标与 Git 差异。模板只是起点，不交付占位文案、默认权限和空合同。沿用户选定的工作区及隔离策略执行，不自动建 worktree、换仓或改全局 HOME。
4. **运行源仓门禁。** 执行类型 validator、选定工程的必要测试/构建、RepoCheck 和对应 ReleasePlan。Plugin、Skill、Workflow 显式声明 distribution_targets；源仓门禁与内核校验都要通过。
5. **打包并冻结。** Plugin 生成 .hmpkg，Skill 生成 .hmskill，Workflow 生成 .hmwf 及独立 lock。按类型 API 保存候选，记录返回 ID、版本、路径、Candidate SHA-256 与 Agent 构建身份。
6. **测试同一候选。** 调用 extension.test(kind,id,version)，保存原始报告。发布内容变化需提升版本；本地重建也遵守该类型不可变规则。内容或哈希变化后，旧测试、确认和预览不能证明新候选。
7. **补业务验收。** 静态校验、替身、传输探针与真实执行分别记录。失败保留原件，定向修复受影响环节，不手改状态或报告。
8. **交付本地结果。** 默认交付源码、候选、测试与未覆盖项。本地安装/激活、组织提审和公开发布分别按已有授权与宿主审批执行。

Plugin/Workflow 激活核对 id、version、candidate_sha256 和来源 workspace_root。其作用可能影响整个 Profile，不能因为传工作区就推定只在该目录可见。Skill 使用 extension.workspace.build 时仅选择本次目标，如 `project_ids=["skill:<id>"]`；该能力会实际构建和投影，不是只读预览。回滚前核对当前活动哈希，避免撤销另一会话的新版本。

## 7. 类型合同与运行数据

### Plugin

先定义 Capability 输入 Schema、输出、风险、权限、可用性、超时与错误，再选择实现。ID 按现有 [命名与元数据规则](../tooling/metaguide/metaguide.go) 校验，多段插件前缀声明 capability_namespace。修改 ID 要分析调用方与历史锁。

遵循 process-jsonrpc-stdio：stdout 只输出协议，脱敏诊断写 stderr。长任务有可查询进度、取消和明确终态；会重复外部副作用的请求有幂等或对账策略。UI 使用宿主主题、桥接和视图生命周期，页面关闭不承担后端任务终止合同。后端跨能力调用声明 capability_dependencies；视图跨插件调用遵守能力声明，不从桥接对象推断权限。

plugin.json 声明 storage: managed-v1。包内资源从 HIMIND_PLUGIN_PACKAGE_ROOT 读取；设置、持久数据、缓存和工作区数据采用宿主注入的对应绝对路径，优先复用 [storage SDK](../sdk/storage)。包根不混入 settings.json/data/cache/workspaces 等运行数据。交付物进入选定工作区或已授权输出目录；受管目录规则不是进程文件系统沙箱。

AI 服务、业务凭据和工具环境复用宿主已有目录、选择、broker 与 environment 合同。不要复制全局服务注册表、静默换模型、读取上游密钥或再造工具安装器。

### Skill

SKILL.md 是短入口，详细知识按需放 references。写清正向触发、不触发、缺输入、必需能力缺失、可选降级和停止条件。能力依赖与正文一致，contents 包含必要引用、模板和说明；解包后链接仍可达。客户端副本不能依赖作者本机源码目录。

### Workflow

声明执行策略、入口、步骤依赖、Runtime、模型、工作区、超时、循环上限及退出条件。关键交付物有 Artifact/Schema 与验证方式；审批暂停、停止、恢复和正式终态复用宿主语义。权限遵从用户已选的只读、工作区开发或完全访问，不通过模板静默降级。Candidate SHA 与 extension-lock 的 root 身份、依赖版本及摘要保持一致。

### Expert、Instruction 与 Asset pack

专家引用方法和已有能力，不提供新执行器；规则声明范围与所有权，避免和按需 Skill 重复投影。素材包声明内容、许可证、兼容消费者与安装位置。三者使用各自验证及生命周期，不冒用 Plugin/Skill/Workflow 的制品格式、发布和审批。

## 8. 显式包内帮助

帮助由作者显式声明，Agent 从受支持的已安装来源读取；不从 README/SKILL.md 自动抽取。

| 内容 | 当前状态 |
| --- | --- |
| Plugin contributes.help v1 | 既有 Agent 读取路径，继续兼容；见 [Plugin Help v1](plugin-help.md)。 |
| Plugin / Skill / Workflow Help v2 | 源码已实现包内校验、只读目录适配与默认 topic 模板，生成物通过 RepoCheck/ReleasePlan 与打包门禁。真实安装与目标客户端模型会话仍单独验收。 |
| Expert / Instruction / Asset pack Help | 只有共同 Schema 和语义设计，尚无目录 adapter；枚举不是已接入声明。 |

Agent 仓库正式合同为 contracts/help/v2/help-source.schema.json 与 help-contribution.schema.json。清单指针 schema_version=2 指向同版本 index，subject_kind 与宿主类型一致；局部 ID 不重复，正文路径在包内且存在，能力引用来自宿主声明的能力（Plugin 可引用声明依赖）。Skill 还须把索引和正文列入 contents。topic/action=read 不含任务参数和提示词；task/action=draft 具备参数、模板和预期结果，模板变量必须已声明。

条目写明用户问题、场景、条件、限制和结果。版本、载荷摘要、来源状态和能力缺失由宿主解析，作者不能写 ready 或借帮助跳过审批。开发覆盖层显示 development，不冒称正式安装；载荷摘要也不冒充 Release 归档 SHA。需要扩展开发能力的任务必须核对绑定工作区与实际会话根，外部 MCP Prompt 不提供无法证明此绑定的任务。其它未接入类型不擅自生成可用目录声明。

## 9. 发布合同与授权

扩展使用 extension.distribution.*。它不同于普通制品上传能力 distribution.release.publish.github；后者只上传资产，不替代扩展 Catalog、签名、Workflow lock 和安装资格合同。

三类扩展当前开发源码采用 himind_extension_release.v1：

| 发布事实 | 规范 |
| --- | --- |
| Tag | `<kind>/<id>@<version>` |
| 主制品 | `<id>-<version>.hmpkg`、`.hmskill` 或 `.hmwf` |
| 发布清单 | `<id>@<version>.json`；记录摘要、大小、来源 commit、依赖 pin、兼容性和内嵌签名 |
| Workflow lock | `<id>-<version>.extension-lock.json`，绑定同一 Candidate；上传 Release 并记录在 Catalog |
| 可选品牌图标 | 同次 Release 的 sidecar，带大小、摘要和 MIME |
| 公开目录 | 目标仓库 .himind/catalog.json，从同一发布事实派生并读回 |

对应实现：[ReleasePlan](../tooling/releaseplan/plan.go)、[发布清单](../tooling/distribution/release.go)、[Catalog](../tooling/catalog/catalog.go)、[目录写入](../tooling/commands/catalog_upsert.go) 和 [维护者发布脚本](../tools/release/publish-extension.ps1)。Agent 发布器采用同一合同；入口不同，格式相同不代表远端已经更新。

发布流程：

1. 读取 extension.distribution.target.get，核对清单允许范围与本机覆盖。workbench/github 声明是上限，不能扩大目标。
2. 对已测试、确认的同一 Candidate 调用 extension.distribution.preview。审阅接收者、仓库/分支/源码 commit、ID/版本/SHA、依赖 pin、签名、Catalog 身份与冲突、Workflow lock、工作台上下文及账号权限。
3. GitHub 新发布要求本机受控签名材料 HIMIND_EXTENSION_SIGNING_PRIVATE_KEY_PATH 和 HIMIND_EXTENSION_SIGNING_KEY_ID；缺失或签名失败即阻断。AI 不读取、展示或记录私钥。Workbench-only 提审不要求 GitHub 签名。
4. 展示确切 Candidate 和目标，取得本次远端动作授权。开发授权、账号已配置或预览 authorized=true 不等于发布授权；同时遵守宿主 R3/network-write 审批、适用 scope、仓库白名单和 Contents 写权限。
5. 授权后调用发布器。GitHub 路径先预检，再投递不可变 Release 与资产，下载核验字节，最后幂等更新 Catalog 并读回；工作台单独提审。仓库脚本会创建 Release、提交 Catalog，默认还推送，不能当只读预览；不要为本地开发启动它的默认全仓测试。
6. 读取 extension.distribution.state.get，逐目标核验。只有 Release 与 Catalog 阶段均通过才报告 GitHub published；工作台 submitted/awaiting_review 仍是待审核。

catalog_pending 表示 Release 已存在而目录未完成。保留不可变资产与原始失败，核对同一候选、Tag、源事实和冻结签名后，只重试未完成阶段。同名不同摘要、同版本不同来源或未知远端状态先对账，不覆写、不删 Release 来“回滚”。目标间部分成功逐项报告；撤回、下架和已安装版本回滚是独立动作。

发布完成也不等于已安装。安装资格需确认目录/Release 有精确版本、摘要一致、Workflow lock 合法，且满足安装环境的签名信任策略。旧无签名制品是否允许由安装策略决定，不为排错放宽组织策略。安装和客户端投影仍按另一个已授权动作执行。

## 10. 验证与跨客户端证据

开发默认定向验证：变更模块、调用方、拒绝路径和失败恢复，按仓库规则执行必要门禁。目标工程构建、源仓校验、Agent 全测和部署是不同范围；不使用 Skip 或手改收据伪造正式发布覆盖。

| 类型 | 候选测试主要证明 | 仍需按交付目标现场补证 |
| --- | --- | --- |
| Plugin | 清单、包、依赖、冲突、开发登记和 JSON-RPC 传输探针 | Capability 真实结果、数据位置、取消/恢复、副作用和 UI |
| Skill | 内容、依赖、客户端注册/渲染与清理恢复 | 对话实际加载、正向触发、不触发、缺能力处理和版本读回 |
| Workflow | Candidate/lock、图与入口、Loop、Artifact Schema、静态 dry run | 真实 Runtime、连接器、审批暂停/恢复、迭代和交付 |
| Expert/Instruction/Asset pack | 各自内容与专用合同 | 引用可用、规则范围、资源消费者、投影和撤销 |

HiMind 原生对话与外部 Codex/MCP 分别验收：技能加载；当前会话发现/激活工具；源码根绑定；相同 Candidate SHA、测试和发布状态；清晰的失败恢复。文件已同步、工具名可见、预检成功不替代真实调用。

证据至少包含源码 HEAD 与工作树身份、Agent 构建/客户端版本、Profile、能力输入或命令、Candidate/lock SHA、原始输出、匹配数、结果、耗时和未覆盖原因。Loopback fake-server 证明本地故障路径，不是实际 GitHub 发布。Transport closed 不能当作全部源码不可推进的理由；缺部署、账号或授权条件时准确列门槛，并继续独立可做项。

## 11. 当前修复与尚未交付的边界

此前 1.0.0 审计发现的“仅本地候选、无仓库决策、工具 1.5.0、包外引用、Agent 无 Catalog/Workflow lock 发布”等结论属于历史基线。当前源码已整理为 Skill 1.3.1 入口与包内参考，旧 1.2.0 不可变包保留；内置工具 1.6.0 修正生成物命名、分发和三类 Help 模板，发布器补签名、权限预检、Workflow lock、Catalog 和部分完成状态。定向原件由实施任务记录保存。

这些修复是工作树源码与定向证据，不是已部署产品承诺。三类完整的真实模型对话、远端发布及安装资格按目标现场验收；另外三类 Help adapter 尚未交付。不能以规范更新、Schema 通过、真实 stdio 协议程序或 Skill 磁盘投影一致宣称模型已完成跨客户端闭环。

## 12. 继续阅读与实现定位

- [仓库选择](../skills/extension-authoring/references/repository-strategy.md)、[资产架构](../skills/extension-authoring/references/architecture.md)、[共用规范](../skills/extension-authoring/references/conventions.md)
- [Plugin](../skills/extension-authoring/references/plugin.md)、[Skill](../skills/extension-authoring/references/skill.md)、[Workflow](../skills/extension-authoring/references/workflow.md) 类型指引
- [发布与候选](../skills/extension-authoring/references/release.md)、[Help Contribution](../skills/extension-authoring/references/help-contribution.md)
- [Plugin validator](../tools/cmd/himind-plugin-validate/help.go)、[源仓门禁](../tooling/commands/repo_check.go)、[Plugin 生成器](../tooling/pluginproject/project.go)

Agent 仓库对应定位：src/extension_projects.rs（五类工程）、src/extension_toolchain.rs（内置工具）、src/capability/service.rs（Schema 与权限）、src/app/distribution_publish.rs / github_publisher.rs / distribution_state.rs（发布和恢复）、src/help.rs 与 contracts/help/v2/（帮助解析和边界）。在所选源码仓与真实 Agent 构建中定位这些文件，不依赖作者个人磁盘路径。
