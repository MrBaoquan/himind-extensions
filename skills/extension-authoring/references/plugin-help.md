# 插件作者帮助内容

插件可在 plugin.json 中声明 contributes.help，把用途、任务模板、前置条件和参数展示在 Agent 帮助中心。帮助中心用于发现功能并解释使用条件；日常开发、构建、候选和发布主入口仍是 HiMind/Codex 等 AI 对话与扩展创作工具链。

使用前读取当前 HiMind Agent 源仓 docs/plugin-help.zh-CN.md、docs/help-contribution-v2.md、contracts/help/ 与真实插件样例。Plugin 兼容 v1，新三类模板使用 v2。正式作者合同属于 Agent 项目；本 Skill 只给最低提示：

- 内容、索引和参数 Schema 必须随插件包放置；入口是相对包路径，不引用本机源码仓的相邻目录或未登记的外链。
- 条目仅引用插件已声明或依赖声明中真实存在的 Capability；用户需要填写的文本参数收紧类型、长度和格式。
- “生成提示词”只渲染内容，不执行任务、不升级权限、不绕过调用审批。
- 最终由仓库 RepoCheck/插件校验器检查，再在真实 Agent 帮助入口验证触发词、前置状态、参数、不可用提示和包内路径。
- 不用本文件替代 Agent 的正式 Schema。连接实例未部署相应合同时，将本地适配标记为待现场核验，不向用户假称读回成功。
