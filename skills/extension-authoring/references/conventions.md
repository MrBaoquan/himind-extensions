# 扩展开发规范

插件、技能、工作流三类扩展共用的判断规则。类型专属流程见包内指南。扩展仓检查以当前仓库 `tooling/commands/repo_check.go`、`tooling/metaguide` 与对应 package validator 为准；字段长度不在技能中重复维护。

## 工作边界

1. 本规范给出仓库布局、类型、依赖、权限、生成、候选与分发判断。可确定的校验、构建和打包由选定仓库/Agent 的真实工具执行。
2. 确定性操作由 Agent 工具链执行；本规范不替代校验和打包。
3. 规则冲突时按此顺序取舍：目标产品已有约定 → 本规范 → 个人偏好。冲突要在交付说明里写出来，不静默选一边。
4. 长度上限以校验器报错为准，建议值只作提示。
5. 术语：**工作台（workbench）**＝项目看板的浏览器控制台与 `dashboard-api`/`ai-control` 控制面，三者是同一个系统。能力 ID 与分发目标只用 `workbench`；`dashboard` 仅是实现名，不进入能力 ID 与用户文案。

## 一、先选对类型

| 类型 | 承载什么 | 不该放什么 |
| --- | --- | --- |
| 插件 | 确定性文件处理、进程调用、专业格式解析、设备与网络操作 | 对话式操作知识、流程编排 |
| 技能 | 触发条件、操作知识、Capability 编排、降级策略 | 确定性解析、构建、设备操作 |
| 工作流 | 跨步骤执行、审批、Artifact、交付状态、Loop | 插件实现、一次性操作知识 |
| 专家 | 可组合的工作方法、角色指引与输出约定 | 新增工具、权限或独立执行器 |
| 项目规则 | 按全局/项目/目录作用域持续应用的指引 | 按需触发的 Skill、可执行能力 |
| 素材包 | 多消费者可引用的版本化非执行资源 | 扩展工程、Capability 或脚本执行 |
| 工作流 | 跨步骤执行、审批、Artifact、交付状态、Loop | 插件实现、一次性操作知识 |
| 专家 | 可组合的工作方法、角色指引与输出约定 | 新增工具、权限或独立执行器 |
| 项目规则 | 按全局/项目/目录作用域持续应用的指引 | 按需触发的 Skill、可执行能力 |
| 素材包 | 多消费者可引用的版本化非执行资源 | 扩展工程、Capability 或脚本执行 |

判定顺序：能写成确定性函数或命令的做插件；需要模型判断下一步的做技能；需要状态、审批和交付物的做工作流。同一个需求命中两类时，拆成插件提供能力、技能或工作流负责编排，不要在一类里硬塞另一类的职责。

## 二、命名

1. 显示名用名词短语，只说是什么，不写用途、不写动词短语、不叠领域限定。「微信小程序交付工具」合格，「微信小程序一键上传体验版」不合格。
2. 类型词要真实反映形态：插件提供确定性能力，用「工具」；技能承载操作知识，用「助手」或知识本身的名字（规范、摘要、反馈）；工作流用交付物名词（发布、日报、上传）。不要为了整齐给不相干的名称套同一种后缀。
3. 同一领域跨类型时用类型词区分。插件「软件分发工具」和技能「软件分发助手」是一对；两条都叫「软件分发」，用户在能力列表里无从判断该用哪个。
4. 不用承诺词和岗位词：智能、自动、一键、全能、极致、管家、专家、大师。
5. 用户可见文案用中文或通用缩写（Git、SVN、MCP、UNIHPer）；稳定 ID、目录名、frontmatter `name` 用小写 ASCII 连字符。
6. 显示名分散在 `skill.json.name`、`SKILL.md` 的 H1、`agents/openai.yaml` 的 `display_name`、`workflow.json.name`、`ui/workflow-view.json.title`。改名必须一次改全，否则「我的能力」和 Workflow 详情会同时显示两套名字。
7. **Capability ID** 遵循 ADR 0119：`边界[.资源路径].动作[.限定]`，全小写、层级用 `.`、词内复合用 `-`，2–5 段、≤ 48 字符；版本与本地/远程差异由 `version`、`availability` 等元数据表达，**不进 ID**。首段必须是领域注册表里的边界（`media`、`workbench`、`business`、`workspace`、`extension`…）。规则事实源是 `himind-agent/contracts/capability-naming-rules.json`，内核门禁与插件校验器读同一份；本规范只写判断口径，不重抄词表。
8. **能力命名空间**：插件能力必须以 `plugin.json.capability_namespace` 声明的前缀开头。留空时按插件 ID 末段 slug 推导；有两种情况必须显式声明——多个插件共用同一命名空间（如 work-log 与 work-log-collector），或前缀是多段（如 `wechat.miniprogram`）。未声明时首段只允许内核领域注册表里的共享域（如 `extension.*`）或插件自身的 slug。
9. **能力 ID 全局唯一，且不得占用内核内置 ID**。内核按「先到者胜」注册，后到的同名能力会被跳过，变成装了却调不到的幽灵能力——这是缺陷，不是风格问题。同名在创作期就会被 `extension.test` 拦下；运行期撞名只会隔离冲突的那条能力，插件其余能力照常可用，并在我能力里带出冲突原因。
10. **改 ID 是破坏性变更**：已发布插件的 Capability ID 一改，调用方、技能 `capabilities` 和工作流依赖锁都会断。改名必须提升版本、同步全部引用，并按 ADR 0119 的别名策略处理调用侧。

## 三、说明与文案

1. 用途说明写「做什么 + 什么时候用」一句，不复述需求、不列功能清单、不写实现细节。
2. SKILL.md 的 frontmatter `description` 同时承载用途和触发场景，用「用户要求……时使用」收尾，让 AI 能凭这句话判断要不要加载。
3. 更新说明只写本次变化。功能没变就不改这条，不写累积功能清单。
4. 不用无法验收的词：一站式、全方位、赋能、助力、强大、领先、生态。也不用「第一次使用」「常见问题」这类填充语。
5. Capability 说明写清它做什么，用短句，不写它属于哪个实现或哪个版本。
6. 同一件事在一份扩展里只写一处。用户可见文案不重复出现在 `description`、正文和 `default_prompt` 里。

## 四、分类

从固定能力分类里选至少一个：`software-engineering`、`visual-design`、`video-post`、`3d-animation`、`content-production`、`audio-sound`、`data-automation`、`docs-knowledge`、`testing-quality`、`collaboration-delivery`、`system-device`。

分类描述能力领域，不写岗位、部门、权限或客户端名称。跨领域就多选，不新增自造分类。

## 五、依赖

1. 优先依赖稳定 Capability ID；只有必须绑定某个具体实现或资源时才写 `plugin_dependencies`，并给出真实的 `min_version`。
2. 只声明运行时真实依赖。扩展开发工具由 Agent 内置提供，本技能负责创作编排；二者均不是业务扩展的运行时依赖，不写进业务扩展的 `plugin_dependencies`。
3. 缺失必需运行时依赖要报 `blocked` 并给出补救步骤；可选依赖按声明的降级策略处理。创作工具只检查当前所选类型，不因其他类型缺少工具而阻断。不自动安装业务依赖，也不伪造 Capability 或平台状态。
4. 工作流依赖分 `skills`、`plugins`、`connectors`、`runtimes` 四类；凭据只通过 `credential_handles` 引用。以实际 Agent 合同冻结候选、生成锁并完成候选测试。

## 六、分发目标

`distribution_targets` 是硬约束，只有两个取值：

| 取值 | 含义 |
| --- | --- |
| `workbench` | 面向组织内审核与安装 |
| `github` | 对外公开：创建不可变 Release 并写入 `.himind/catalog.json` |

1. 声明是上限。Agent 侧只能在声明范围内收窄，不能扩权；越界选择会被拒绝并提示先改清单。
2. 缺字段仓库校验直接报错，不允许靠默认值兜底。`extensions.json` 里的 `default_distribution_targets` 只是脚手架默认值，不参与运行时判断。
3. 只声明 `workbench` 的扩展不创建 Release，也不写 Catalog——公开目录条目的定位信息就是 Release 资产。
4. 只对单个项目、客户或交付现场有效的功能，可放同产品仓或独立仓；按可审阅的权限和维护生命周期决策，不因聚合/单体仓名称推断分发权限。
5. 专家走 Agent 工作台专家目录（`/api/agent/experts/catalog`），不使用普通插件/技能/工作流 GitHub Catalog；其清单不接受 `distribution_targets`。项目规则发布到本机规则库，远程扩展分发尚未接入。素材包使用专用 `.hmpack` / `asset.pack.*` 生命周期。

## 七、风险与权限

1. Capability 声明 `local`、`network_service` 或 `control_plane`，本地检查留在 `local`，组织发布与调度归 `control_plane`，不为两种形态复制两套实现。
2. 最小权限：只申请真实用到的权限，不申请「以后可能用」的权限。
3. 不读取或传递 Token、Cookie、私钥和 Agent credential，不直接改 Distribution 数据库，不接受任意 Shell 或任意 URL。插件运行设置、持久数据和缓存使用宿主注入的 `managed-v1` 目录；项目源码写入用户选定的工作区，交付输出遵守工作区或目录选择授权。`workspace_root` 不是完全访问模式下的 OS 文件沙箱。
4. 高风险写操作先出计划再执行。Agent 本机只按标准或完全放行判定，明确范围和有效期间复用既有授权。业务本人签批用业务系统的 prepare、submit、query 和办理入口，不写成 Agent `approval_required`。
5. **命名边界与可见性必须一致**：`media.*` ⇒ `availability: local`；`workbench.*` ⇒ `availability: control_plane`。为两种形态复制两套实现、或让边界与可见性对不上，校验会拒绝。

## 八、版本、兼容与提审

1. 语义版本，按影响面提升。已发布版本不得覆盖，也不得同版本替换；内容变了就提版本并更新 `release_notes`。
2. `min_agent_version` 只写真实依赖的下限，不写「当前版本」这类无意义的高位。
3. 声明支持哪些客户端时，通用技能用可移植的 `agent-skills`；只有明确依赖某个客户端的私有行为时才写具体客户端 ID。
4. 候选、确认、本地激活、提审、签名、远程发布、撤回属于不同权限层。测试、确认和发布必须传递同一 Candidate SHA。发布还必须带回 preview_revision，Agent 会在副作用前重新核对。先 `extension.distribution.target.get` 和 `extension.distribution.preview`，核对仓库、目标、SHA、依赖锁、签名与授权。已有明确任务范围覆盖候选和目标时复用，缺范围时只确认一次。随后用 `extension.distribution.state.get` 与目标目录验证每个落点。遇到失败/`partially_published` 按目标报告和幂等重试，不把 Release 成功冒充全目标发布。

## 交付前自检

- 类型选对了：确定性能力在插件，操作知识在技能，状态与交付在工作流。
- 显示名是名词短语、类型词真实，且五个字段已经同步。
- 用途说明、触发说明和更新说明各写一处，没有重复描述和空词。
- 分类来自固定列表，没有自造分类。
- 能力 ID 合规且全局唯一：首段在领域注册表或声明的命名空间内，没有重名、没有占用内核内置 ID。
- 依赖只有运行时真实依赖，没把创作工具链写成业务依赖。
- 分发目标与功能性质匹配：项目定制不进公共目录。
- 权限最小，凭据走 Agent，运行数据使用宿主管理的目录，项目写入使用工作区或用户选定的位置。
- 版本已提升，`release_notes` 只描述本次变化。
