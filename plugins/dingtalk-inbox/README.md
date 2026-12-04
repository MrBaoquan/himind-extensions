# 钉钉待办清单工具

把钉钉里「与我相关、可能需要我处理」的信息挖出来，压成一份可读清单；顺便把登录授权和环境自检也做在插件界面里。

## 它解决什么

钉钉把需要我的事散在群聊 @我、待办、审批、听记、日志收件箱和日程里，靠人一个个翻。
这个插件把六类信息拉齐、归一化、分诊，产出一份 `inbox.md`，并在界面里直接看。

## 界面

`contributes.views` 注册一个内嵌视图（`presentation.default = embedded`），位置在插件导航：

1. **登录授权**：一键拉起钉钉 CLI 的 OAuth，界面给出一次性授权链接，授权后自动收敛状态。
2. **环境自检**：Node / dws / 登录态一目了然；缺什么直接给可复制的安装命令。
3. **清单浏览**：按「今天该回 / 本周跟进 / 超期未回 / 机器通知 / 上下文碎片」分组。

界面通过 `HiMindView.callCapability` 调能力，旧宿主回落到 `invoke_plugin_view_capability`。

## 能力

| Capability | 风险 | 说明 |
| --- | --- | --- |
| `dingtalk.identity.get` | read_only | 读当前登录身份与组织 |
| `dingtalk.environment.status` | read_only | 检查 Node、dws 与登录态，给出下一步 |
| `dingtalk.auth.status` | read_only | 登录态 + 进行中的授权流程 |
| `dingtalk.auth.start` | local_write | 拉起授权流程，返回一次性链接 |
| `dingtalk.auth.cancel` | local_write | 取消进行中的授权 |
| `dingtalk.mention.list` | read_only | 拉取 @我 并判定是否已回 |
| `dingtalk.inbox.list` | local_write | 六源聚合 + 分诊，产出清单 |

## 环境依赖

```json
"environment": [
  { "id": "node", "required": true, "fallback": "degrade" },
  { "id": "dws",  "required": true, "fallback": "degrade",
    "probe": { "binaries": ["dws.exe","dws.cmd","dws"], "version_args": ["--version"] } }
]
```

`dws` 自带 `probe` 是因为 **Agent 不再内置工具清单**：插件声明探活方式，底座按声明解析并注入
`HIMIND_ENV_DWS` / `HIMIND_ENV_NODE`。`fallback: degrade` 让缺失时不阻断全部能力——否则界面里的
「登录」「自检」也会被一起拦掉，用户就没有补救入口了。

## 分诊规则

- `now` 近两天，或带明确时间压力（今天/上午/尽快/截止…）
- `week` 待办性质，但不急于今天
- `stale` 超过 7 天未回，可能已线下解决，需要确认后关闭
- `notify` 机器通知，不需要逐条回
- `fragment` 去掉 @ 与媒体占位后正文不足 12 字（「可以了」「不是」）
- `done` 回查会话历史确认已回（直接引用回复，或 10 分钟内紧接着回了）

## 产物与降级

AI 调用时传 `workspace_root`，产物写到 `<workspace>/.himind/dingtalk-inbox/<日期>/`；
插件界面没有工作区，产物写到插件数据目录。**写不出产物不会让采集失败**：先换目录重试，
仍不行就只返回内存结果并在 `summary.warnings` 里说明。

## 边界

- 只读挖掘，不发消息、不建待办、不表态。
- 不读 token、不存 token；登录由 dws 自己完成。
- 不跨工作区写文件，不接受任意 URL 或 Shell。
