package archify

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"himind-plugin/archify/internal/runtime"
)

// DiagramType is one artifact family the extension can render.
type DiagramType struct {
	ID        string `json:"id"`
	Family    string `json:"family"`
	Label     string `json:"label"`
	When      string `json:"when"`
	Schema    string `json:"schema,omitempty"`
	Example   string `json:"example,omitempty"`
	Requires  string `json:"requires,omitempty"`
	Available bool   `json:"available"`
}

// Catalog is the static routing table returned by archify.catalog.list.
type Catalog struct {
	SchemaVersion int           `json:"schema_version"`
	Upstream      string        `json:"upstream_version"`
	Types         []DiagramType `json:"types"`
	Families      []string      `json:"families"`
	Runtime       []string      `json:"runtime_requirements"`
}

// Types is ordered by expected frequency, not alphabetically.
var Types = []DiagramType{
	{ID: "architecture", Family: "diagram", Label: "架构图", When: "系统由哪些模块/服务/边界组成，主路径怎么走", Schema: "architecture.schema.json", Example: "web-app.architecture.json", Requires: "node", Available: true},
	{ID: "workflow", Family: "diagram", Label: "工作流", When: "步骤、审批、CI/CD、工具调用和分支条件", Schema: "workflow.schema.json", Example: "agent-tool-call.workflow.json", Requires: "node", Available: true},
	{ID: "sequence", Family: "diagram", Label: "时序图", When: "请求链路、调用顺序、异步回调和返回", Schema: "sequence.schema.json", Example: "cache-miss-request.sequence.json", Requires: "node", Available: true},
	{ID: "dataflow", Family: "diagram", Label: "数据流", When: "数据从哪来、经过谁、落到哪，ETL 与血缘", Schema: "dataflow.schema.json", Example: "product-analytics.dataflow.json", Requires: "node", Available: true},
	{ID: "lifecycle", Family: "diagram", Label: "状态机", When: "订单、发布、任务的状态与迁移，重试和终态", Schema: "lifecycle.schema.json", Example: "deployment-release.lifecycle.json", Requires: "node", Available: true},
	{ID: "erd", Family: "diagram", Label: "ERD", When: "表、字段、主外键和表之间的基数", Schema: "erd.schema.json", Example: "orders.erd.json", Requires: "node", Available: true},
	{ID: "tree", Family: "diagram", Label: "树", When: "单亲包含关系：仓库、模块、能力、组织分解", Schema: "tree.schema.json", Example: "payment-platform.tree.json", Requires: "node", Available: true},
	{ID: "class", Family: "diagram", Label: "类图", When: "类、接口、成员和继承/组合/依赖关系", Schema: "class.schema.json", Example: "payments.class.json", Requires: "node", Available: true},
	{ID: "timeline", Family: "diagram", Label: "时间线", When: "事故复盘、发布历史、带时间戳的事件", Schema: "timeline.schema.json", Example: "payment-incident.timeline.json", Requires: "node", Available: true},
	{ID: "waterfall", Family: "diagram", Label: "瀑布图", When: "一次请求/任务各阶段耗时、重叠与嵌套", Schema: "waterfall.schema.json", Example: "checkout-request.waterfall.json", Requires: "node", Available: true},
	{ID: "explainer", Family: "explainer", Label: "讲解页", When: "把结论、原因、范围做成一页可分享的页面", Schema: "explainer.schema.json", Example: "delivery.explainer.json", Requires: "node", Available: false},
	{ID: "story", Family: "story", Label: "Story / 视频", When: "给已有图加讲解、做双主题 SVG、舞台或视频", Schema: "story-choreography.schema.json", Example: "", Requires: "node+browser", Available: false},
	{ID: "pr", Family: "pr", Label: "PR 评审包", When: "解释分支/PR 改了什么、影响到哪里", Schema: "pr-pack.schema.json", Example: "checkout-ledger.pr-pack.json", Requires: "node+git", Available: false},
}

// CatalogFor returns the static catalog.
func CatalogFor(bundle *runtime.Bundle) Catalog {
	version := ""
	if bundle != nil {
		version = bundle.Manifest.UpstreamVersion
	}
	return Catalog{
		SchemaVersion: 1,
		Upstream:      version,
		Types:         Types,
		Families:      []string{"diagram", "explainer", "story", "pr", "analysis", "compare"},
		Runtime:       []string{"node>=18", "chrome-or-edge (browser gates, svg, video)", "go>=1.18 (go analysis)", "cargo+rustc>=1.71 (rust analysis)", "git (pr)", "gh (pr attach)"},
	}
}

// SpecResult is the bounded schema/example/reference payload used by agents.
type SpecResult struct {
	Type      string `json:"type"`
	Schema    string `json:"schema,omitempty"`
	Example   string `json:"example,omitempty"`
	Reference string `json:"reference,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

const specLimit = 40000

// SpecFor reads a schema, example and optional reference from the extracted
// upstream bundle. It never leaves the runtime directory.
func SpecFor(bundle *runtime.Bundle, kind, section, reference string) (SpecResult, error) {
	entry, ok := findType(kind)
	if !ok {
		return SpecResult{}, fmt.Errorf("unsupported type: %s", kind)
	}
	if bundle == nil || bundle.VersionDir == "" {
		return SpecResult{}, fmt.Errorf("Archify runtime is not ready; call archify.runtime.status first")
	}
	result := SpecResult{Type: entry.ID}
	if section == "" {
		section = "all"
	}
	wantSchema := section == "all" || section == "schema"
	wantExample := section == "all" || section == "example"
	wantReference := section == "reference" || reference != ""

	if wantSchema && entry.Schema != "" {
		content, err := readBounded(filepath.Join(bundle.VersionDir, "schemas", entry.Schema), specLimit)
		if err != nil {
			return SpecResult{}, err
		}
		result.Schema = content.text
		result.Truncated = result.Truncated || content.truncated
	}
	if wantExample && entry.Example != "" {
		content, err := readBounded(filepath.Join(bundle.VersionDir, "examples", entry.Example), specLimit)
		if err != nil {
			return SpecResult{}, err
		}
		result.Example = content.text
		result.Truncated = result.Truncated || content.truncated
	}
	if wantReference && reference != "" {
		content, err := readReference(bundle.VersionDir, reference)
		if err != nil {
			return SpecResult{}, err
		}
		result.Reference = content.text
		result.Truncated = result.Truncated || content.truncated
	}
	return result, nil
}

func findType(kind string) (DiagramType, bool) {
	for _, entry := range Types {
		if entry.ID == kind {
			return entry, true
		}
	}
	return DiagramType{}, false
}

var referenceAllowlist = map[string]bool{
	"authoring-defaults.md":         true,
	"authoring-contract.md":         true,
	"architecture-layout-repair.md": true,
	"repository-authoring.md":       true,
	"delivery-contract.md":          true,
	"explainer-authoring.md":        true,
	"story-authoring.md":            true,
	"pr-review.md":                  true,
	"brand-marks.md":                true,
	"viewer-runtime.md":             true,
	"update-awareness.md":           true,
}

func readReference(versionDir, name string) (boundedText, error) {
	base := filepath.Base(strings.TrimSpace(name))
	if !referenceAllowlist[base] {
		return boundedText{}, fmt.Errorf("unsupported reference: %s", name)
	}
	return readBounded(filepath.Join(versionDir, "references", base), specLimit)
}

type boundedText struct {
	text      string
	truncated bool
}

func readBounded(path string, limit int) (boundedText, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return boundedText{}, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	text := string(data)
	if len(text) <= limit {
		return boundedText{text: text}, nil
	}
	return boundedText{text: text[:limit] + "\n… (truncated)", truncated: true}, nil
}
