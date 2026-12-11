# HiMind Extensions

马宝全维护的 HiMind Agent 插件、Skill 与 Workflow 源码仓库。仓库统一版本控制和协作入口，每个扩展仍独立版本化、构建、测试和发布。

本仓只维护一个 [扩展创作 Skill](skills/extension-authoring/SKILL.md)，包内按需读取插件、技能、工作流指南及共用规范。三类创作共用候选和提审流程，仍按类型校验和测试。执行工具 `com.himind.extension-development-tools` 随 Agent 内置发布，不作为外置依赖安装。

创作者从 AI 对话开始，按[扩展 AI 开发规范](docs/extension-authoring-guide.md)选择源码仓、类型和验证路径。Help v2 的三类源码支持与客户端现场验收分开标注，不凭相同版本号推断已部署。

仓库校验的字段长度以 `tooling/metaguide` 为准；命名、分类、依赖和分发规则见包内[共用规范](skills/extension-authoring/references/conventions.md)。`extension.environment.preflight` 检查所选类型的工具链就绪状态。原四个创作 Skill 已退役，`extensions.json` 的 `retired_skill_ids` 防止其历史 Release 被重建进公开目录。

## 内置插件与外部扩展

每个插件 ID 只有一个家，不能同时存在「内置」和「外置」两套实现：

- **内置插件**：源码在 HiMind-Agent，随 Agent 发布，注册表可见但不可卸载；外部同 ID 副本不会被加载，安装入口会拒绝。当前的扩展开发工具 `com.himind.extension-development-tools` 和软件分发工具 `com.himind.software-distribution` 都属于这一类。
- **外部扩展**：源码在本仓或项目扩展仓，按本仓的构建、签名和发布流程独立演进。只有真正需要独立发布节奏、独立维护者或项目私有交付的能力才放在这里。
- **创作用 Skill**：统一的扩展创作技能由本仓发布，按类型读取包内指南并调用 Agent 内置 `extension.*` 能力；历史拆分的四个创作技能已退役。

注册表条目按语义分为三类：`plugin`（本地能力包）、`connector`（凭据、本机进程等特权集成）和 `provider`（控制面契约适配）。插件列表只展示 `plugin` 与 `connector`，避免把纯控制面 provider 当成可安装插件。

## 目录

- `plugins/<name>`：可独立构建和安装的插件工程。
- `skills/<name>`：可独立校验和打包的 Skill 工程。
- `workflows/<name>`：可独立生成 `.hmwf + extension-lock` 的 Workflow 工程。
- `sdk`：插件共用的最小运行时 SDK。
- `tooling`：脚手架、校验和打包实现。
- `tools/cmd`：仓库维护命令。
- `extensions.json`：扩展 ID 与源码子目录的权威清单。

## 两个扩展仓的分工

本仓只收通用能力：换一个项目、换一个客户仍然成立的功能放这里。

只对单个项目或交付现场有效的功能放独立仓，例如 [MrBaoquan/himind-ext-projects](https://github.com/MrBaoquan/himind-ext-projects.git)。项目仓通过 `extensions.json` 的 `dependency_catalogs` 引用本仓目录，依赖仍然 pin 到本仓的发布版本；发布链路只有一份实现，项目仓的 `tools/` 用 `replace` 指回本仓，规则不会在两个仓之间漂移。

判断标准：离开该项目就没有意义的功能，不放公共目录。

Agent 工作台绑定同一个仓库地址，并为每个工程保存自己的仓库内目录。例如：

```text
仓库：https://github.com/MrBaoquan/himind-extensions.git
分支：main
仓库内目录：skills/extension-authoring
源码版本：提交审核时对应的 commit SHA
```

Agent 不执行 Git 操作。开发者自行 clone、建分支、提交和发起 PR，随后在 Agent 中打开对应的插件、Skill 或 Workflow 子目录，完成构建和提审。

## 一份源码仓库，多套 Agent Profile

在同一台电脑同时运行 production Agent 和 development Agent 时，不要为两个 profile 分别 clone 仓库。两者共享一个聚合仓库配置文件：

```text
%LOCALAPPDATA%\\HiMindAgent\\extension-workspace.json
```

配置内容只记录聚合仓库根目录，例如 `F:\\WebProjects\\himind-extensions`。在 Agent 的“扩展”页面选择一次包含 `extensions.json` 的目录即可；Agent 会校验清单并自动发现其中的插件和 Skill。命令行的 `HIMIND_EXTENSIONS_ROOT` 仅用于临时调试覆盖，不应作为日常配置。

共享的是源码和 `extensions.json`，以下内容仍按 profile 隔离：

- 插件运行时副本和二进制缓存；
- Skill 安装目录；
- 草稿、候选包和测试结果；
- Agent 状态、连接和控制面会话。

因此 development 可以直接在共享源码上构建和验证，production 不会因为源码变化自动加载开发中的二进制。生产发布仍应使用已审核的不可变包；开发者只需维护这一份 Git 工作副本。

推荐流程：

1. 开发者在聚合仓库中切换分支、编辑、提交和发起 PR。
2. 在 Agent 面板选择一次聚合仓库，打开目标插件、Skill 或 Workflow 子目录。
3. 在 development profile 完成预检、构建、校验、打包和候选测试。
4. 需要组织审核或发布时对接 AI 工作台并提交；未对接时本地开发能力完整，只是不显示控制面操作。
5. production profile 只安装审核发布版本，不把共享源码目录直接当作生产运行时。

## 与 AI 工作台的关系

扩展工程、插件 Capability 和 Skill 客户端适配属于 Agent 通用能力，与组织控制面解耦。对接 AI 工作台后在此基础上增加组织清单、协作、审核、发布和受管策略；未对接时本地能力完整可用，只隐藏控制面操作。

因此新插件应把 Capability 声明为 `local`、`network_service` 或 `control_plane`。本地检查和确定性处理放在 `local`，组织发布、审核和调度放在 `control_plane`，不要为两种形态复制两套实现。

## 本地验证

```powershell
go test ./...
go run ./tools/cmd/himind-repo-check
```

将仓库中的全部扩展注册到本机 Agent 工作台：

```powershell
$env:HIMIND_AGENT_PROFILE = "development"
go run ./tools/cmd/himind-agent-workspace-sync -commit (git rev-parse HEAD)
```

插件、Skill 和 Workflow 构建产物、`checksums.sha256`、`extension-lock.json` 和 Agent 草稿状态不进入 Git。构建产物由 Agent 生成并作为不可变审核制品提交。

## 发布规则

1. 从 `main` 创建功能分支，通过 Pull Request 合并。
2. 修改某个扩展时，只提升该扩展自己的语义版本。
3. 每个新版本必须更新 `release_notes`，已发布版本不得覆盖。
4. 作者和已授权贡献者都可以从 Agent 提交审核；GitHub 仓库权限和代码评审由 GitHub 管理。
5. Dashboard 只审核最新提交，并保存仓库、分支、子目录和 commit 快照。

## 扩展分发

源码仓库和运行时分发目录彼此独立：`extensions.json` 用于本地多项目开发，`.himind/catalog.json` 用于 Agent 的 GitHub 扩展源。生产安装只使用签名制品，不直接运行源码目录或仓库 ZIP。

### 分发落点由清单声明

每个扩展在自己的清单里用 `distribution_targets` 声明允许分发到哪里，缺这个字段仓库校验会直接报错，避免「忘了写」被当成「按默认发」。取值只有两个：

| 取值 | 含义 | 发布动作 |
| --- | --- | --- |
| `workbench` | 面向组织内审核与安装 | 生成签名制品，由 Agent 扩展工作区提交审核后对内分发 |
| `github` | 对外公开发布 | 创建不可变 GitHub Release，并更新 `.himind/catalog.json` |

两个都写就是双落点：先创建 GitHub Release，再走工作台提审。声明是硬约束，不只是默认值——Agent 侧的项目设置只能在声明范围内收窄（例如声明了两个、本机只发工作台），不能扩权；越界的选择会被拒绝并提示先改清单。

`extensions.json` 里的 `default_distribution_targets` 是新建扩展时的脚手架默认值，不参与运行时分发判断：实际落点只认各扩展清单的声明，且 `go run ./tools/cmd/himind-repo-check` 会拒绝缺少该字段的清单。

### 能力包由托管仓声明

能力包（`feature_packs`）记录「哪个仓托管了这一组协同安装的扩展」，只能由托管这些扩展的仓在自己的 `extensions.json` 里声明，全量重建索引（`himind-catalog-sync`）会原样落盘。跨仓声明能力包没有意义：消费侧合并多个来源时会把同 id 的包判成来源冲突。仓库校验同时卡两件事——能力包引用的扩展必须在本仓，以及索引里的能力包必须与本仓声明一致。

```json
"feature_packs": [
  {
    "id": "com.himind.feature.extension-authoring",
    "name": "扩展创作",
    "plugin_ids": [],
    "skill_ids": [
      "com.himind.skill.extension-authoring"
    ]
  }
]
```

### 扩展品牌图标

插件、技能和 Workflow 清单都可以在顶层声明可选 `icon`，值必须是包内相对
路径，例如 `"icon": "assets/icon.png"`。v1 只接受 PNG/WebP，文件不超过
256 KB、尺寸 64–1024px。发布时会多上传一个
`<id>-<version>-icon.<png|webp>` sidecar；发布清单记录其大小与 SHA-256，
Catalog 再生成同源下载地址。没有图标或图片损坏时，Agent 回退到扩展类型图标；
用户仍可在市场详情用本机图片覆盖，恢复默认不会修改发布包。

### 发布命令

每个扩展按自己的语义版本单独发布，不跟随 Agent 版本。仓库维护者在本机运行 `tools/release/publish-extension.ps1`，传入 `plugin`、`skill` 或 `workflow` 及仓库内路径。脚本按清单声明执行，完成测试、打包、RSA-PSS/SHA-256 签名、Release 创建和公共目录更新，不依赖 GitHub Actions。Workflow 发布还会生成并上传 `extension_lock.v1`，声明品牌图标时同时上传图标 sidecar，Catalog 写入制品、Lock 与图标事实。

示例：

```powershell
$env:HIMIND_EXTENSION_SIGNING_PRIVATE_KEY_PATH = 'C:\keys\himind-extension-private.pem'
$env:HIMIND_EXTENSION_SIGNING_KEY_ID = 'himind-production-2026'
./tools/release/publish-extension.ps1 -Kind skill -ExtensionPath skills/software-distribution
./tools/release/publish-extension.ps1 -Kind workflow -ExtensionPath workflows/software-release
```

只声明 `workbench` 的扩展不会创建 Release，也不会写入 Catalog——公开目录条目的定位信息就是 Release 资产，没有 Release 就没有可写入的条目。脚本会输出 JSON 说明下一步（在 Agent 扩展工作区提审）。

签名材料通过进程环境变量提供：`HIMIND_EXTENSION_SIGNING_PRIVATE_KEY_PATH` 指向 PKCS#8/PEM 私钥文件，`HIMIND_EXTENSION_SIGNING_KEY_ID` 是该密钥在 Agent 受信公钥目录中的稳定 key ID。私钥只属于本仓库发布流水线，不得交给 Agent、Dashboard 或扩展开发者。对应公钥及同一个 key ID 还必须配置到 `himind-dashboard` 的正式 Agent 安装包构建流程，安装器会把它写入本机 `trusted-keys`；开发环境通过用户级 `HIMIND_TRUSTED_SIGNING_KEYS_DIR` 注入测试公钥。

发布脚本用的是 `HIMIND_EXTENSION_SIGNING_*` 这一组变量，和 Agent 运行时的 `HIMIND_SIGNING_PRIVATE_KEY_PATH` / `HIMIND_SIGNING_KEY_ID` 不是同一组，改一组不会影响另一组。上传 Release 用的 GitHub App 私钥（`*.private-key.pem`）也不能拿来签制品：它的 key ID 不在 Agent 的受信公钥目录里，用它签出来的清单装不上。本机生产私钥固定放在 `%LOCALAPPDATA%\HiMind\signing\private\himind-production-2026.key.pem`，同名公钥在 `%LOCALAPPDATA%\HiMind\signing\trusted\`。

Release 创建后如果只需要修复目录，应在同一源提交上重跑同一命令；脚本会下载并复用不可变 Release 资产。若主分支已经前进，必须先恢复对应源提交或提升扩展版本，禁止用新提交伪装旧制品来源。

新建 Release 必须有签名材料：缺 `HIMIND_EXTENSION_SIGNING_PRIVATE_KEY_PATH` 或 `HIMIND_EXTENSION_SIGNING_KEY_ID` 时脚本直接失败，不会产出未签名制品。复用已存在的 Release 时才不需要私钥。

### Agent 内置发布器

扩展开发者不走本仓库时，可以在 Agent 的扩展开发工作区直接发布。命名、资产和签名口径与这里一致：Tag 为 `<kind>/<id>@<version>`，制品为 `<id>-<version>.<hmpkg|hmskill|hmwf>`，发布清单为 `<id>@<version>.json`（Workflow 再加 `<id>-<version>.extension-lock.json`），签名内嵌在发布清单的 `signature` 字段，不产独立的 `.signature.json`；共享 `contracts/agent-core/v1/extension-release-manifest.schema.json` 与签名环境变量。GitHub Release 目标必须签名。Agent 先核验 Release 资产，再幂等更新并读回所选源码仓的 `.himind/catalog.json`；Release 已创建但 Catalog 未完成时台账显示 `catalog_pending`，同一冻结签名清单可重试补目录。本仓脚本只写本仓 Catalog，且默认提交并推送目录更新。Workbench-only 目标走组织审核，不要求 GitHub 签名。

### 安装侧

无论 Agent 是否对接 AI 工作台，都可以在扩展源面板一键添加 HiMind 扩展源，也可手动填写 `MrBaoquan/himind-extensions`、`main`、`.himind/catalog.json`。GitHub 目录项始终是用户可选、用户管理；组织必装、推荐、禁用和退出范围策略只由 Dashboard 控制面声明。目录中每个版本都必须提供完整签名元数据，且 key ID 必须已被本机信任，否则整个来源会显示为不可用而不会进入安装列表。

按 Tag 直装（不走目录清单）时口径相同：发布清单里出现 `signature` 就必须验签通过，否则安装失败并回滚；没有签名时由 `HIMIND_REQUIRE_SIGNED_EXTENSIONS` 决定是否放行，默认与 Agent 更新一致——内嵌了生产公钥就要求签名。

工作日志现已直接消费 Agent 会话服务，独立工作日志采集器退役。新候选为 work-log 0.19.1 / work-log skill 0.7.2 / daily-work-log 0.9.1；来源配置与工作区归属由 Agent 管理，日志插件只负责素材整理、日志和报表。迁移边界与验证见 [集成说明](docs/work-log-agent-session-integration.md)。退役插件历史制品不再纳入活动市场目录，历史工作流依赖锁仍保留。
