# 用户场景说明与帮助目录

帮助中心是“扩展能解决什么、何时适用、需要什么条件、会得到什么结果”的发现目录。AI 对话仍是扩展创作、修改和任务执行的主入口；不要把 Help Center 设计成独立向导，也不要为了它新建一个只搬运提示词的可安装工具插件。

## 先核对当前 Agent 合同

1. 在所选 Agent 源码仓读取 `src/help.rs`、`contracts/help/`、对应协议说明和已接入的现有包样例。
2. 当前源码支持 Plugin `contributes.help` v1/v2，以及 Skill/Workflow `contributes.help` v2；三类均有显式目录读取与构建校验。连接实例可能仍是旧构建，相同 Agent 版号不能证明已部署此合同；先核对实际 build 与工具返回。不要从 README 或 SKILL.md 推测/自动抽取。
3. v2 合同为 `contracts/help/v2/help-contribution.schema.json`，清单指针为 `{"schema_version":2,"entry":"help/index.json"}`。Skill 要把索引与正文列入 `contents`；Workflow 正文随完整包复制。默认脚手架生成 `topic/read` 示例，作者需完善前置、限制和结果；不凭模板虚构执行型 task。expert/instruction/asset_pack 尚无目录适配，不因 Schema 枚举包含它们就声称可见。

## 作者要说明的事实

v2 条目要求稳定的包内局部 ID、所属扩展类型、用户会问的问题、适用场景、说明正文相对路径和能力引用。再写清前置条件、限制、预期结果。topic 只阅读；task 只渲染待用户检查的对话草稿。能力引用必须是已登记且对该用例有意义的稳定 ID。引用只说明意图，不能证明当前会话、账号、Runtime 或设备已就绪。

| 类型 | 可说明的用户价值 | 允许引导的现有动作 | 不可暗示 |
| --- | --- | --- | --- |
| plugin | 确定性能力、输入、影响及前置条件 | 之后经对话调用已声明 Capability | 已获权限或无需审批 |
| skill | 适用的 AI 知识、决策流程和边界 | 让对话按 Skill 规则起草/处理请求 | Skill 自己执行外部副作用 |
| workflow | 输入、交付结果、人工审批节点 | 通过既有 Workflow 对话入口提出运行请求 | 自动启动、已审批或已完成 |
| expert | 工作方法、职责和适用领域 | 在支持的对话入口请求使用该专家 | 专家赋予新工具或权限 |
| instruction | 规则生效范围与影响 | 阅读规则/适配建议 | 静态规则已激活或可授权 |
| asset_pack | 资产内容、格式、兼容消费者 | 到已有消费者中查看/使用资源 | 素材包能执行脚本或独立完成业务动作 |

## 安全导航与来源状态

- 扩展包是帮助正文的事实源。路径必须包内相对且通过当前 Agent 路径门禁。不要放用户本地绝对路径、凭据或无法审阅的外部说明 URL。
- Help Center 展示宿主观察的来源、版本、包摘要与状态。`installed_payload` 是当前载荷目录摘要，并非 Release 归档 SHA；开发覆盖层明确显示 development / development_payload。禁用/卸载/更新后刷新或移除旧来源；坏包、重复 ID、坏路径和当前缺少 Capability 要阻止使用或明确 blocked。任务最多标成 needs_check，不能凭静态声明标 ready。
- 作者不能写 `ready`、来源 ID、发布状态、运行状态、风险等级、签名信任或批准结果；这些只能由宿主从安装来源与当时能力目录导出。静态 Capability 声明不能冒充实时就绪。
- 草稿不发送，用户确认发送后才进入原有 AI 对话与审批。 HiMind 导航必须绑定正确的扩展开发 workspace；Codex 等 MCP 客户端只有在会话确有同一绑定和能力时才导航，否则明确给出复制/适配步骤与限制。
- Help 读取/搜索不安装扩展、不登录、不调用业务 Capability。执行仍经当前对话、Gateway、审批和不可变 Candidate 生命周期。

## 验证

使用所选源码仓的正式 RepoCheck、ReleasePlan、类型 validator 及 Agent 的 package-time/安装时 Help validator。测试路径穿越、损坏正文、重复局部 ID、未登记 Capability、disabled/uninstalled/update source、version/SHA 变化和 task 参数失败。区分源码/夹具通过、真实 stdio 通过、模型对话通过和已安装客户端通过，不相互替代。没有该类型适配时标“未接入”；源码已完成但尚无客户端现场验收时准确标“待部署/验收”。
