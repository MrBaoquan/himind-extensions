# 产物与交付

## 返回的 Artifact

`archify.diagram.render`、`archify.diagram.export`、`archify.analysis.prepare` 成功时返回：

```json
{
  "artifact": {
    "id": "diagram-architecture-20261201-141000",
    "family": "diagram",
    "type": "architecture",
    "title": "...",
    "primary": { "path": "F:\\...\\.archify\\...\\diagram.html", "format": "html", "bytes": 931850, "sha256": "..." },
    "sidecars": [{ "role": "receipt", "path": "..." }],
    "gates": { "validate": "pass", "deliver": "pass", "check": "pass", "browser-check": "pass" },
    "visual_review": "not-requested"
  }
}
```

- `primary.path` 是绝对路径，直接给用户做 Markdown 链接。
- `sidecars` 是回执、浏览器证据、SVG、摘要；不要把它们当主产物。
- `gates` 说明自动校验通过情况；`browser-check` 可能是 `skipped`。
- `visual_review` 只有 `done` 才代表做过视觉复核。

## 浏览器

- `browser_check=auto`：有 Chrome/Chromium/Edge 就走完整 `finalize`；没有则退回 `deliver + check`，浏览器门禁标 `skipped`。
- `browser_check=on`：没有浏览器直接 `blocked`。
- `browser_check=off`：不跑浏览器门禁，适合 CI 或极简环境。
- 浏览器缺失不影响 HTML 打开，但 SVG 导出和 Story/视频不可用。

## 产物索引

- `archify.artifact.list`：按 family、时间列出 `.archify/*/artifact.json`。
- `archify.artifact.check`：对已有 HTML 重新跑完整性检查；`browser_check=true` 时再跑真实浏览器。
- 不要把 `artifact.json` 当用户产物；它是索引。

## 交付文案

- 第一行给链接：`[打开架构图](F:\...\diagram.html)`。
- 用 1–2 句话给关键结论：主路径、最值得注意的耦合或风险。
- 自动校验通过但未视觉复核时，明确说“自动校验通过，未做视觉复核”。
- 不 recap 命令、SHA-256、回执路径；只有用户问可复现性时再给。
- 失败时说明 `status`、`error` 和 `next_steps`；不要贴大段 stderr。

## SVG

- `theme=both` 生成明暗两份；README 优先用 SVG，交互页留给需要探索的场景。
- 输出可写 `docs/architecture.svg`；登记信息在 `.archify/export-*`，不影响文件位置。
