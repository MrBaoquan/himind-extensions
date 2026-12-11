# 源码仓与工作区选择

先沿用用户本轮明确选择的目录/仓库，或当前 AI 客户端明确绑定的工作目录；不按习惯、盘符、仓库名或 AI 推测切换源码仓。没有清楚的活动项目时，扫描当前工作目录，读取 Git 根、README、适用的 AGENTS.md、extensions.json、目录结构、已有扩展、远端和分发合同，再决定布局。不得搬移、重建或静默绑定其他来源。

## 检查顺序

1. 确认当前工作目录；从那里运行 git rev-parse --show-toplevel，读取 git status --short --branch、README、适用的 AGENTS.md，以及 package/manifests 和现有扩展。不要只看项目列表或上次对话里提到的路径。
2. 检查仓库是否已有 extensions.json、插件/技能/工作流/专家目录、tools/cmd/himind-repo-check、发布脚本、extensions.json 引用的 dependency_catalogs 与 .himind/catalog.json。读取实际内容再确认工作流。
3. 若仓库含 extensions.json，遵守其 extensions[].path 和 default_distribution_targets；这是源码工程登记，不能据此断定公开目录已发布。
4. 若活动目录自身已有 plugin.json、skill.json 或 workflow.json，优先把它视作独立扩展工程的根，先检查父 Git 根及仓库合同；不自动把它搬入聚合仓。
5. 若为单扩展仓且用户要求该仓自己发布，核对该产品版本的 RepoCheck 是否要求单成员 extensions.json 和 .himind/catalog.json。先交付新增/修改计划；不静默重构远端仓或新建远端。
6. 仍有多个合理工作区时，列出候选、维护者/访问权限、已有资产和发布方式，先问一个最小必要问题；独立的选型尚未解决时不写入目标外路径。

## 何时聚合、何时单独

多个扩展由同一维护者、同一访问权限、同一代码评审和同一批量维护/发布节奏负责，且 extensions.json 可以清楚登记时，聚合仓通常更易统一依赖、仓库门禁和目录生成。

只有确实需要独立访问控制/知识产权、独立维护者、独立客户交付或明显不同的版本与发布周期时，才建议单独仓。一个仓可以只维护一个扩展；“独立仓”不等于绕过 RepoCheck、签名或市场 Catalog。

每个扩展无论仓库布局如何，都有自己稳定的 kind、ID、版本、清单、源码目录、不可变候选、SHA-256、测试报告和制品。共享仓库或 feature pack 不能把多个成员压成一个身份。

公共原创通常放产品通用扩展仓。上游/ECC 镜像只按上游同步策略维护，不当成本项目新原创默认仓。与业务无关的 ECC 内容不复制或重命名成原创资产。

## 登记与分发的分离

| 文件/记录 | 所属生命周期 | AI 应检查什么 |
| --- | --- | --- |
| extensions.json | 源码仓工程清单 | ID 和 path 对应；kind 受支持；仓库默认 targets 与 dependency catalog 有效 |
| 单扩展 plugin.json / skill.json / workflow.json | 扩展自身语义版本 | identity、依赖、分发允许上限、Agent 最低版本、包含文件和权限合同 |
| .himind/catalog.json | 已公开制品的派生市场目录 | tag、版本、签名清单、制品摘要、来源和 Workflow lock 一致 |
| GitHub Release / 工作台提交 | 远端分发目标事实 | 目标分别成功、失败、待审核或部分完成 |

不能因为源登记存在就说“已发布”；Release 已创建也不能单独证明 Catalog 更新或可安装。

生成新工程后先按所选仓规则登记 extensions.json，再调用 extension.distribution.target.get（省略 kind/id）触发当前实例的正常发现，核对返回的 kind、ID、project_id 与目标。接着按 kind/id 读取确切项目。没有登记的候选可能沿旧行为回落 workbench；这不代表创作者已选好发布仓库。先修复源码登记或使用 Agent 已有 UI/CLI 登记及来源关联入口，不直接修改项目数据库。
