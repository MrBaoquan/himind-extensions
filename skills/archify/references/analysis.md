# 代码分析怎么读

## 两种模式

- `mode=report`：生成分析 HTML + 摘要，适合讲解、评审和留档。
- `mode=findings`：只返回 findings JSON，适合快速体检和对比。

## 语言与前置

| language | 前置 |
|---|---|
| `ts`（含 JS） | Node |
| `py` | Node |
| `java` | Node；不需要 JDK |
| `go` | Go 1.18+，仓库根有 `go.mod` |
| `rust` | Cargo/rustc 1.71+，仓库根有 `Cargo.toml` |
| `c` / `cpp` | `compile_commands.json`、clang/libclang |

一次只用一个 adapter。混合语言仓库要显式指定 `language`，或者用 `scope` 缩小目录。

## 读结果

- `counts`：findings、error、warning、info 的数量。
- `verdict`：`attention` 表示有值得看的信号，不是“构建失败”。
- `leads`：排过序的阅读线索；每条有 `where`（文件:行）和 `message`。
- `upstream_status`：上游的 gate 状态；`failed` 常表示 findings 超过 `fail-on` 阈值，不等于分析没跑完。

## 表述边界

- 这些是静态事实和维护信号，不是运行时故障证明。
- 不要写“系统会挂”“必须重构”；写“这里复杂度 43，建议优先阅读/补测试”。
- 引用文件行号，方便用户核对。
- 没有源码证据的结论不要写。
- 交互式重分析需要常驻服务；当前版本只交付静态报告。
