# 图类型与选型

先用 `archify.catalog.list` 取当前可用类型，再按下面的边界选。

## 十类可用图

| 类型 | 适合 | 不适合 |
|---|---|---|
| `architecture` | 模块、服务、边界、部署拓扑；主路径和依赖 | 逐步操作流程；数据库字段细节 |
| `workflow` | 步骤、审批、CI/CD、工具调用、条件分支 | 服务之间长期存在的静态依赖 |
| `sequence` | 请求链路、调用顺序、异步回调、返回 | 没有时序关系的组件清单 |
| `dataflow` | 数据从哪来、经过谁、落到哪；ETL、血缘 | 控制流或状态迁移 |
| `lifecycle` | 订单/发布/任务状态、重试、终态 | 多角色消息往返（用 sequence） |
| `erd` | 表、字段、主外键、基数 | 只关心服务调用（用 architecture/sequence） |
| `tree` | 单亲包含：仓库、模块、能力、组织分解 | 多对多依赖或循环关系 |
| `class` | 类、接口、成员、继承/组合/依赖 | 运行时调用链（用 sequence） |
| `timeline` | 事故复盘、发布历史、带时间戳的事件 | 各阶段耗时占比（用 waterfall） |
| `waterfall` | 一次请求/任务各阶段耗时、重叠、嵌套 | 非时间维度的结构关系 |

## 容易混的三组

- **architecture vs tree**：architecture 允许任意连接和边界；tree 只有一个父节点，适合分解，不适合依赖网。
- **workflow vs sequence**：workflow 画“谁在什么条件下做什么”；sequence 画“谁先调用谁、返回什么”。
- **architecture vs dataflow**：architecture 画组件和依赖；dataflow 画数据载体和流向。

## 暂未开放

- `explainer`：一页讲解/分享页
- `story`：给已有图加讲解、双主题 SVG、舞台、视频
- `pr`：分支/PR 变更评审包

用户明确要这些时，说明当前版本只提供十类图、代码分析和 SVG，不要用 `architecture` 冒充讲解页。
