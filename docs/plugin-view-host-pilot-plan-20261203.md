# 插件多容器宿主试点

状态：首批源码已适配，定向验证通过；真实Agent业务及安装验收待完成，2026-12-03。本检出基于 `origin/main` 的 `b43c49499ff43bd509e28c80f8f61f2126df1071`，保留原角色开发工作树。未修改生产聚合仓库配置、插件安装副本、版本或发布清单。

权威宿主方案位于 Agent 仓库 `docs/plugin-view-host-plan-20261203.md`。本文件记录扩展侧试点范围与源码适配；安装版尚未包含本批能力。

| 插件 | 版本/view | 扩展侧适配与验收 |
| --- | --- | --- |
| tech-radar | 0.6.5 / tech-radar.archive | 阅读、期次/分组/页签和滚动；重入不刷新；保留受控link.open |
| work-log | 0.21.7 / work-log.timeline | 未保存日志/计划、日期/项目和dirty通知；关闭保护；持久业务数据不依赖窗口 |
| media-downloader | 0.2.12 / media.downloader.main | 草稿、任务ID、隐藏轮询、desktop.js浮层坐标；迁移不开始第二次下载 |
| media-library | 2.18.17 / media-library.browse | 选择/检索、媒体与编辑草稿、HiMindConversation、作业ID、文件对话框和AI去重 |

主线另有media-toolkit、media-studio两个UI插件，保留旧路径作为兼容对照。IOStudio无view；角色插件只存在原分支的未提交工作中，不混入主线试点结论。

Agent先负责H0同一个WebView的原生迁移验证、H1统一宿主/桥接，再按日志→下载→资源库验证复杂场景。若必须重建文档，需要明确checkpoint恢复，不能声称无损迁移。

扩展侧共同约定：

- 继续使用原UI entry与能力入口，不开发“内置版/窗口版”两套页面。
- 原HiMindView加载生命周期保留；新模式、可见性、尺寸、dirty与checkpoint使用可选SDK能力检测。
- 宿主迁移保留页面实例；插件草稿持久化仍归自身负责。UI隐藏停止无用轮询，不停止底座持有的下载/AI任务。
- 源码试点已加入presentation:{default:"embedded"}，Agent与tooling校验同步；版本、最低Agent版本和发布清单未改。发行前完成真实Agent业务验收，再按发行版本设定最低版本。
- 位置、quick_access与固定偏好只控制入口，不承载权限或展示能力。
- 修改后的plugin/tooling/schema与脚手架共同更新，复用现有验证和包流程，不增加独立发布管线。

可复用的现有回归入口：

- `plugins/work-log/ui_contract_test.go`、`planner_test.go`、`storage_lock_test.go`。
- `plugins/media-downloader/ui/app.test.mjs`；Agent现有插件外壳浏览器脚本。
- `plugins/media-library/ui_contract_test.go`、`ui_geometry_test.go`、`conversation_test.go`；`ui/generation.test.mjs`、`ui/image-editor.test.mjs`、`ui/intake.test.mjs`。
- `plugins/tech-radar/main_test.go`、`catalog_test.go`、`groups_test.go`。

本轮按实际改动运行Go/JS定向检查：工具链43项、四插件UI/合同筛选项及媒体JS35项通过；Agent浏览器验证4个试点，工作日志运行真实控制器与模拟能力桥接。原生样例验证20次同WebView往返、草稿/滚动/计时器、HWND父链/Z序、主窗口接口和原生dialog。均未调用真实插件后台业务、下载或模型；真实Agent业务链路仍需现场验收。原始日志保存在Agent长任务round46证据目录。

## 本批适配

- 四个view选择加入双模式；tech-radar无需维护第二套页面。
- work-log对日志、项目、待办、时间块编辑表单报告dirty，保存/明确取消后清除；不同编辑器dirty按source合并。
- media-downloader隐藏时暂停UI轮询，恢复只查询原任务，新增定向回归证明job_id与作业对象保留。
- media-library的生成、图片编辑与采集轮询响应宿主可见性；图片待应用编辑上报独立dirty来源。已有生成草稿存储与业务提交幂等保持原逻辑。
- Agent统一提供纯图标切换按钮；扩展不增加“弹出/收回”文字工具栏。SDK新增字段均用可选检测，旧宿主继续工作。
- tooling允许并严格校验presentation.default，脚手架零值继续保留旧模式，未静默给所有新插件启用。

接入细节见Agent仓库`integrations/plugin-view/README.md`和`docs/plugin-view-host-contract.md`。本批未发布插件包、未改生产扩展工作区，原角色开发分支保持原状。