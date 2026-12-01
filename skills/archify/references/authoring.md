# 候选图写作规则

## 先取证，再画

- 代码库图：从入口、配置、manifest、import、调用点取证。每个组件和关系都要能指回文件。
- 纯描述图：只画用户给出的步骤、角色和关系；缺日期、金额、规则时先问，不要补。
- 不要把“常见架构”当成事实。没有证据的节点宁可省略，并在交付时说明省略了什么。

## 基本结构

```json
{
  "schema_version": 1,
  "diagram_type": "architecture",
  "meta": { "title": "...", "output": ".archify/.../diagram.html", "quality_profile": "showcase" },
  "layout": { "mode": "auto" },
  "components": [
    { "id": "api", "type": "backend", "label": "API", "sublabel": "HTTP", "sources": [{ "path": "src/api.go", "line": 12 }] }
  ],
  "connections": [
    { "from": "api", "to": "db", "label": "SQL" }
  ]
}
```

- `id` 稳定、唯一、短；不要用中文或空格。
- `label` 面向读者；`sublabel` 放技术细节。
- `type` 用 schema 枚举：frontend、backend、database、cloud、security、messagebus、external。
- `sources` 最多 3 条，每条 `{ path, line?, end_line?, label? }`，路径相对仓库根。
- 只要写了 `sources` 并传 `repo_root`，`meta.repository` 就必须存在：`{ url, provider: "github"|"gitee"|"gitlab", revision: <40 位 commit> }`；否则校验会报 `repository-evidence/repository-required`。
- 架构图用 `layout.mode=auto`；只有用户明确给了坐标才手排。

## 关系

- 只画真实存在的关系；不确定方向时写进交付说明，不要猜。
- 标签写“做了什么”（`SQL`、`publish event`、`POST /checkout`），不要写“依赖”这类空词。
- 条件分支、返回、失败路径要在 label 或说明里写清楚。

## ERD / 类图 / 时序图

- ERD：表格优先，字段用 `attributes`，保留 SQL 类型和 key 角色；多域用 `tag` + `row/col` 排成矩形带。
- 类图：只列与问题相关的成员，不要把所有 getter/setter 都放进去。
- 时序图：participants 用语义角色；消息按真实顺序；异步/返回要区分。

## 质量档位

- 默认 `showcase`；节点多、字段密的 ERD 可用 `standard`。
- 不要为了“好看”删掉条件、返回或证据。

## 常见诊断

| 诊断 | 修法 |
|---|---|
| missing `components` | 顶层字段名必须是 `components`，不是 `nodes` |
| additional property | 删除 schema 里没有的字段 |
| duplicate id | 每个 id 唯一 |
| label overflow | 缩短 label，把细节放 sublabel 或说明 |
| unknown type | 用 schema 枚举值 |
| route/label clearance | 调整布局或减少交叉；必要时读 `architecture-layout-repair.md` |

修复只改必要范围；最多两轮。不要为了过校验改变用户要表达的事实。
