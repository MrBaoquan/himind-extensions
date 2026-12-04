# 插件使用指南接入

插件可用 `contributes.help` 把手册和任务模板提供给 Agent 帮助中心。未接入的插件保持原行为；不要把自动生成的能力描述当成已经验证的用户指南。

```json
{"contributes":{"help":{"schema_version":1,"entry":"help/index.json"}}}
```

接入示例：`plugins/work-log/help/`、`plugins/media-downloader/help/`、`plugins/iostudio/help/`。目录文件相对插件根目录，索引中的正文路径同样相对插件根目录。文件随插件包分发，不能依赖本机源码的绝对路径或在线页面。

统一契约和作者说明由 HiMind-Agent 的 `contracts/help/v1/help-index.schema.json`、`docs/plugin-help.zh-CN.md` 维护。v1 只提供任务、手册和文本参数，不允许插件注入界面代码或自报“已就绪”。引用能力必须已经声明，读目录或生成提示词都不会执行这些能力。

开发顺序：编写用户场景与 Markdown → 声明最少能力引用 → 使用生产 Agent 的 `extension.plugin.validate` / `extension.plugin.build` → 检查包内文件与校验和 → 在真实帮助入口检查来源、参数、预览、不可用说明和空态。生成结果放入空草稿，用户检查后发送；不依靠帮助模板绕过审批。

首批指南使用独立补丁版本，保留原版本下已有开发候选。对外分发前按正常候选审核和签名流程发布，不能把本地候选冒充已发布制品。
