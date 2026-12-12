# 业务本人签批与 Agent 执行边界

Agent 的标准/完全放行只决定本机能力是否需要人工审核。业务系统指定的本人签批不使用 Agent `approval_required` 表达，不再在 submit 外层叠加等价本机确认。

扩展应拆分可委托的 prepare、submit、query 与系统指定的本人办理入口。prepare 返回单据 ID、版本、内容摘要；submit 使用幂等键提交并返回业务运行 ID。query 从业务系统读取当前状态、单据版本、进度及办理入口。等待结果用普通结构化数据表达，例如：

```json
{"state":"waiting_for_business_signoff","run_id":"run-42","document_id":"doc-7","revision":3,"content_sha256":"<64 hex>","action":{"type":"open_business_url","url":"https://business.example/requests/run-42"},"next_poll_after_seconds":30}
```

本人入口由业务系统认证，并核对签批人、单据、版本及摘要。不能相信模型生成的 approved、URL 查询串、会话用户身份或本机审批事实；即使会话用户恰为签批人，工具调用也不代替其本人决定。扩展只接受业务系统经认证查询/验证的有效结果，错人、旧版本、过期、伪造结果均保持等待或拒绝。

Agent 只展示等待原因、办理入口和进度，用户自行办理。定时查询或回调经原运行 ID、版本和幂等键恢复；获得有效签批结果后继续尚未完成的步骤。撤回、拒绝和内容修订需要明确终态；内容变化使原签批失效。不得将批准按钮藏在通用工具内，也不得把完全放行解释成业务批准。

验证至少覆盖：自动 prepare/submit/query；本人签批前无业务执行；有效签批后只续跑一次；错人、旧版本和伪造结果拒绝；重复提交/查询幂等。测试替身仅证明合同，真实业务系统的身份与签名验证必须单列现场证据。
