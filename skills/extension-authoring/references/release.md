# 候选、预览与发布

本地开发、远端发布是两个授权动作。用户同意编辑代码不等于同意创建远程 GitHub Release、更新公共 Catalog、提交工作台审核或安装本地候选。保留已有仓库权限配置；AI 不要索取或读出密钥、OAuth token 或 HIMIND_EXTENSION_SIGNING_PRIVATE_KEY_PATH 内容。

## Candidate 闭环

1. 查询 system.capability.search 并激活 Schema 实际列出的类型能力；对 extension.authoring.preflight 传 kind 和本轮绝对仓库路径。标准在已登记可信工作区内执行普通创作操作零弹窗，新增影响超出现有授权时才申请一次精确范围。
2. 新工程使用类型 scaffold 并核对清单与模板。已有 ID 有发布历史时遵守该仓版升版本方式，不能用已发布版本覆盖新制品；所有内容都来自用户所选仓。
3. 运行内核 validate；插件运行 Agent 的 build（当前会调用 Go test/build），技能/Workflow 根据实际 package/build Schema 执行。随后在同一源码仓运行 RepoCheck、对应单工程 validator 和 ReleasePlan。源仓检查不替代 Candidate 测试。
4. 插件和技能 candidate.save 使用 Schema 中的 package_path；Workflow 用 source_root 冻结包和 lock。记录 returned id/version/Candidate SHA、Agent 版本和原始报告。
5. `extension.test(kind,id,version,workspace_root,candidate_sha256)` 对不可变 Candidate 执行。报告、确认、本地运行和发布始终引用同一 SHA-256；源目录或 Candidate 内容改变后重建、重测、重新确认。分别说明结构检查、依赖/客户端安装或 JSON-RPC transport probe、Workflow static dry-run 与真实 Capability/运行时验收，不能把未覆盖项目涂绿。
6. 本地试用与发布分开。三类使用各自 candidate.activate，绑定 workspace_root、ID、版本和 Candidate SHA，并核查激活收据。Skill 测试中的临时投影会恢复；workspace.build 不安装、激活或留下投影。已有测试并启用授权可复用，缺范围只确认新增影响；旧实例缺入口时准确报告。
7. 查阅活动/上个版本状态；需要回滚时以当前活动 SHA 和同一来源工作区调用 rollback/deactivate。已有工作态不可被其它会话覆盖。

## 发布预览与授权

1. extension.distribution.target.get({kind,id}) 读取清单允许范围、生效本机覆盖和分发单元来源；AI 不把本机目标设成超出扩展清单上限。与用户确认最终接收者、仓库、公共/组织可见范围、版本和 Candidate SHA。
2. extension.distribution.preview({kind,id,version}) 是只读预览，并返回 `preview_revision` 与 Candidate SHA。审阅仓库/分支/源码 commit、规范 Tag 和制品名、候选 SHA-256、测试/确认、依赖 pin、Workflow extension-lock、GitHub Contents 写权限、Catalog 路径/同版本冲突、签名 Key ID 与目标安装信任策略。Preview 中的 authorized、can_push 或 signature 只是事实摘要，不是授权用户发布。
3. GitHub 目标必须签名；预览未确认签名材料时停止，不创建 Tag 或 Release。只由 Agent 内受控签名逻辑或仓库原有签名环境使用私钥。绝不为排错放宽策略、让 AI 读取私钥或改信任根。目标安装环境还必须信任对应 Key ID。
4. 任何远端副作用之前，校验 publish 输入带回同一 `candidate_sha256` 与 `preview_revision`。检查是否已有明确任务/自动化范围覆盖该 Candidate、仓库和目标；覆盖时复用该范围，缺少时只取得一次针对确切目标的授权。本机完全放行本身不授予远端发布范围。随后调用 extension.distribution.publish；签名、候选身份和实时账号权限属于执行条件，无需另做对话确认。
5. 逐目标读取 extension.distribution.state.get。GitHub 路径应先固定 Tag/Release 和制品，再按发布清单核对包、内嵌签名、Workflow lock SHA/根 Candidate SHA、源码 commit；随后幂等更新选定源码仓 `.himind/catalog.json` 并读回 blob SHA、提交 SHA 与精确条目。分发台账只有在两阶段都核验后才能标 `published`；Release 已在而 Catalog 失败时是可重试的 `catalog_pending`，不是发布完成。工作台路径另行验证其提交/审核状态。
6. released、awaiting_review、partially_published 语义不同。部分成功逐目标记录结果；同 SHA、同 Tag、同资产摘要按正式发布器幂等重试失败目标，遇到同名不同摘要或未知状态先停下对账。不得静默覆写不可变版本。
7. 最终报告源码 commit、Candidate SHA、测试报告、分发预览和各目标实际状态。安装资格至少需要目标目录/Release 能找到精确版本、摘要正确且该安装环境信任对应签名；安装本身仍是另一个明确动作。

MCP/API unavailable、账号尚未授权或缺少本机签名配置时，仍完成所有本地可执行检查和审阅预览，并精确标注剩余人工现场步骤。不要改账号/密钥配置，不要在旁路中 push、创建 Release 或重写 Catalog。

当前主源码已有 plugin/skill/workflow Help v2 校验与目录读取，Plugin 兼容 v1；其它类型尚无目录适配。发布后还需在目标安装实例核验说明、版本、载荷摘要和状态；不能以本地源码/夹具通过冒称目标用户已可看到。Help 元数据本身不授予发布、安装或执行权限。
