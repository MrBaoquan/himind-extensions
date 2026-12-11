// Package helpproject provides the common, read-only Help topic for generators.
// Executable tasks must be deliberately authored against real capabilities.
package helpproject

import (
	"encoding/json"
	"fmt"
)

type Source struct {
	SchemaVersion int    `json:"schema_version"`
	Entry         string `json:"entry"`
}
type Contributions struct {
	Help *Source `json:"help,omitempty"`
}

func Template(kind, name, description string) (Contributions, map[string][]byte) {
	index := map[string]any{"schema_version": 2, "entries": []any{map[string]any{
		"id": "overview", "subject_kind": kind, "kind": "topic", "title": "使用场景与条件",
		"question": fmt.Sprintf("什么时候使用%s？", name), "scenario": description, "summary": "了解适用场景、前置条件和限制。",
		"content_path": "help/overview.md", "action": "read", "capability_refs": []string{}, "prerequisites": []string{},
		"limitations": []string{"此说明不代表客户端、账号或依赖已就绪；执行仍需正常权限检查。"},
	}}}
	data, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		panic(err)
	} // static JSON-compatible values only
	guide := fmt.Sprintf("# %s\n\n%s\n\n## 适用条件\n\n由作者补充所需客户端、输入和依赖。\n\n## 预期结果与限制\n\n由作者补充可验证结果及失败处理。阅读说明不会执行任务或授予权限。\n", name, description)
	return Contributions{Help: &Source{SchemaVersion: 2, Entry: "help/index.json"}}, map[string][]byte{"help/index.json": append(data, '\n'), "help/overview.md": []byte(guide)}
}
