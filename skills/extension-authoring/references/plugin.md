# 插件创作

## 运行数据

新插件清单必须包含脚手架生成的 `"storage": "managed-v1"`。从 `HIMIND_PLUGIN_DATA_ROOT` 读取设置根，从 `HIMIND_PLUGIN_SETTINGS_FILE`、`HIMIND_PLUGIN_DATA_DIR`、`HIMIND_PLUGIN_CACHE_DIR`、`HIMIND_PLUGIN_WORKSPACES_DIR` 和可选的 `HIMIND_PLUGIN_WORKSPACE_DATA_DIR` 读取用途对应的目录。用 `HIMIND_PLUGIN_PACKAGE_ROOT` 读取随包资源。运行时写入使用宿主传入的绝对目录。工程与制品包根的 `settings.json`、`data`、`cache`、`workspaces` 由校验器保留给运行时数据。

Go 插件可用 `sdk/storage.FromEnvironment()` 读取并验证这些路径。无 SDK 依赖的插件按同一环境变量契约读取。

项目素材和正式成品默认放在工作区。需要改选成品目录时，通过宿主的目录选择器保存目标，执行端直接使用返回的绝对路径。选择器对该位置的授权足以支持工作区外的项目输出。目录约定通过清单、脚手架、SDK、校验器和诊断落实，不对插件进程施加文件系统写入围栏。候选测试包含受管目录写入、用户选择目录写入、重启读回及缓存可重建性。

## 开发流程

1. 定义 Capability 的实际输入、输出、风险和最小权限。调用 `extension.plugin.scaffold`，传入 `output_dir`、`name`、`display_name`、`description`、`author`、`categories`、`release_notes` 和模板：只读工具选 `readonly-tool`，长任务选 `job-worker`，独立界面选 `ui-tool`。
2. JSON-RPC 2.0 走 stdin/stdout，脱敏日志走 stderr。核对清单的入口、平台、命名空间、存储声明、真实插件依赖和分发目标。不接受任意 Shell、任意 URL 或明文凭据。运行数据写入宿主注入的受管目录；项目输出通过工作区或用户选择的目录传入，显示实际路径。长任务额外验证进度、取消和失败行为。
   面向用户的任务入口可按 [帮助接入](../../../docs/plugin-help.md) 声明 `contributes.help`，把 Markdown 手册、任务模板、前置条件与能力引用随包分发。生成提示词不执行任务，不扩大权限。
3. 用 `extension.plugin.validate` 校验目录，`extension.plugin.build` 执行 Go 测试和编译，`extension.plugin.package` 传 `path` 和 `output` 生成 `.hmpkg`。用 `extension.plugin.candidate.save` 传 `package_path` 保存包，再执行共用候选测试。传输探针不能代替业务断言；使用真实 Capability 的典型和异常输入验证结果。
4. 按共用流程获得提审授权后，依次调用 `extension.plugin.candidate.confirm` 和 `extension.plugin.submission.submit`；提交成功后才查询 `extension.plugin.submission.status`。
