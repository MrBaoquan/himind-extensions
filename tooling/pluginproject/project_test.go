package pluginproject

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	validator "github.com/MrBaoquan/himind-extensions/tools/cmd/himind-plugin-validate"
)

// 视图落点要与 Agent 的安装校验对齐。脚手架曾写出 "tools"，产物在 Agent 侧
// 直接被拒（unsupported plugin view location），而仓库侧校验当时也拦不住。
func TestUIToolScaffoldUsesAgentAcceptedViewLocation(t *testing.T) {
	created, err := Create(Config{
		Name:         "ui-demo",
		DisplayName:  "界面示例",
		Description:  "示例插件。",
		Author:       "测试用户",
		Categories:   []string{"software-engineering"},
		ReleaseNotes: "首次创建。",
		Template:     "ui-tool",
		OutputDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(created.Root, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Contributes.Views) != 1 {
		t.Fatalf("ui-tool must contribute exactly one view: %+v", manifest.Contributes.Views)
	}
	if manifest.Contributes.Views[0].Location != "plugin_navigation" {
		t.Fatalf("view location must be plugin_navigation, got %q", manifest.Contributes.Views[0].Location)
	}
}

func TestScaffoldUsesManagedStorageAndRejectsPackagedRuntimeData(t *testing.T) {
	created, err := Create(Config{
		Name:         "storage-demo",
		DisplayName:  "存储示例",
		Description:  "示例插件。",
		Author:       "测试用户",
		Categories:   []string{"software-engineering"},
		ReleaseNotes: "首次创建。",
		OutputDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := validator.ReadManifest(created.Root)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Storage == nil || *manifest.Storage != validator.ManagedStorage {
		t.Fatalf("scaffold did not declare managed storage")
	}
	if err := os.Mkdir(filepath.Join(created.Root, "Cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := validator.ValidateDirectory(created.Root); err == nil {
		t.Fatal("validator accepted cache in the package root")
	}
}

// 名字里带连字符时，脚手架会把能力 ID 派生成多段前缀（media-toolkit → media.toolkit.run）。
// 这种前缀必须显式声明 capability_namespace，否则内核注册时可能与别的插件撞名而静默失效。
// 脚手架以前**根本不写这个字段** —— 它亲手产出不合规的清单，使用者照抄就跟着违规。
func TestScaffoldDeclaresNamespaceForHyphenatedName(t *testing.T) {
	created, err := Create(Config{
		Name:         "media-toolkit",
		DisplayName:  "媒体工具",
		Description:  "示例插件。",
		Author:       "测试用户",
		Categories:   []string{"video-post"},
		ReleaseNotes: "首次创建。",
		Template:     "readonly-tool",
		OutputDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	data, _ := os.ReadFile(filepath.Join(created.Root, "plugin.json"))
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Capabilities[0].ID != "media.toolkit.run" {
		t.Fatalf("能力 ID 派生改变: %q", manifest.Capabilities[0].ID)
	}
	if manifest.CapabilityNamespace != "media.toolkit" {
		t.Fatalf("多段前缀必须声明命名空间，实际 %q", manifest.CapabilityNamespace)
	}
}

func TestScaffoldNormalizesUnderscoresAndRejectsInvalidGeneratedCapabilityIDs(t *testing.T) {
	created, err := Create(Config{
		Name:         "media_toolkit",
		DisplayName:  "媒体工具",
		Description:  "示例插件。",
		Author:       "测试用户",
		Categories:   []string{"video-post"},
		ReleaseNotes: "首次创建。",
		Template:     "readonly-tool",
		OutputDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	data, _ := os.ReadFile(filepath.Join(created.Root, "plugin.json"))
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if got := manifest.Capabilities[0].ID; got != "media.toolkit.run" {
		t.Fatalf("underscore should become an ADR 0119 hierarchy separator, got %q", got)
	}
	if manifest.CapabilityNamespace != "media.toolkit" {
		t.Fatalf("multi-segment generated namespace should be declared, got %q", manifest.CapabilityNamespace)
	}

	for _, name := range []string{"3d-tool", "multi-word-plugin-name-test-extra"} {
		_, err := Create(Config{
			Name:         name,
			DisplayName:  "插件工具",
			Description:  "示例插件。",
			Author:       "测试用户",
			Categories:   []string{"video-post"},
			ReleaseNotes: "首次创建。",
			Template:     "readonly-tool",
			OutputDir:    t.TempDir(),
		})
		if err == nil {
			t.Errorf("scaffold must reject %q because its generated capability ID violates ADR 0119", name)
		}
	}
}

// 单段前缀（首段即插件 slug）无需声明 —— 写进去反而是噪音。
func TestScaffoldOmitsNamespaceWhenSlugIsEnough(t *testing.T) {
	created, err := Create(Config{
		Name:         "iostudio",
		DisplayName:  "示例工具",
		Description:  "示例插件。",
		Author:       "测试用户",
		Categories:   []string{"system-device"},
		ReleaseNotes: "首次创建。",
		Template:     "readonly-tool",
		OutputDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	data, _ := os.ReadFile(filepath.Join(created.Root, "plugin.json"))
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.CapabilityNamespace != "" {
		t.Fatalf("首段即 slug 时不应声明命名空间，实际 %q", manifest.CapabilityNamespace)
	}
}

// 脚手架必须在产出后自校验：它一旦产出不合规的工程，使用者照抄就跟着违规。
func TestScaffoldRejectsBannedDisplayName(t *testing.T) {
	_, err := Create(Config{
		Name:         "smart-gadget",
		DisplayName:  "媒体智能", // 规范禁用词
		Description:  "示例插件。",
		Author:       "测试用户",
		Categories:   []string{"video-post"},
		ReleaseNotes: "首次创建。",
		Template:     "readonly-tool",
		OutputDir:    t.TempDir(),
	})
	if err == nil {
		t.Fatal("显示名含禁用词时脚手架应拒绝产出")
	}
}

func TestPluginHelpV2AuthoredOverrideAndDefaultReadOnlyTopic(t *testing.T) {
	config := Config{Name: "help-demo", DisplayName: "指南工具", Description: "检查状态。", Author: "测试用户", Categories: []string{"software-engineering"}, ReleaseNotes: "增加指南。", OutputDir: t.TempDir()}
	config.Help = &HelpContribution{SchemaVersion: 2, Entry: "help/index.json"}
	config.HelpFiles = map[string][]byte{
		"help/index.json": []byte(`{"schema_version":2,"entries":[{"id":"overview","subject_kind":"plugin","kind":"topic","title":"使用指南","question":"怎样使用？","scenario":"初次使用工具时。","summary":"了解工具","content_path":"help/guide.md","action":"read","capability_refs":[]}]}`),
		"help/guide.md":   []byte("# 工具指南"),
	}
	created, err := Create(config)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(created.Root, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Contributes.Help == nil || manifest.Contributes.Help.SchemaVersion != 2 || manifest.Contributes.Help.Entry != "help/index.json" {
		t.Fatalf("lost Help v2 source: %+v", manifest.Contributes.Help)
	}
	if err := validator.ValidateDirectory(created.Root); err != nil {
		t.Fatal(err)
	}

	config.OutputDir = t.TempDir()
	config.Help = nil
	config.HelpFiles = nil
	created, err = Create(config)
	if err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(created.Root, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["contributes"].(map[string]any)["help"]; !ok {
		t.Fatal("default scaffold lacks Help source")
	}
	indexData, err := os.ReadFile(filepath.Join(created.Root, "help", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index struct {
		Entries []struct {
			Kind         string   `json:"kind"`
			Action       string   `json:"action"`
			Capabilities []string `json:"capability_refs"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(indexData, &index); err != nil {
		t.Fatal(err)
	}
	if len(index.Entries) != 1 || index.Entries[0].Kind != "topic" || index.Entries[0].Action != "read" || len(index.Entries[0].Capabilities) != 0 {
		t.Fatal("generator invented executable help")
	}
	if err := validator.ValidateDirectory(created.Root); err != nil {
		t.Fatal(err)
	}
}

func TestPluginHelpScaffoldRejectsMissingUnsafeAndReservedFiles(t *testing.T) {
	for _, test := range []struct{ name, entry, file string }{
		{"missing", "help/index.json", "help/guide.md"},
		{"traversal", "../index.json", "../index.json"},
		{"reserved", "plugin.json", "plugin.json"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := Create(Config{Name: "help-demo", DisplayName: "指南工具", Description: "检查状态。", Author: "测试用户", Categories: []string{"software-engineering"}, ReleaseNotes: "增加指南。", OutputDir: t.TempDir(), Help: &HelpContribution{SchemaVersion: 2, Entry: test.entry}, HelpFiles: map[string][]byte{test.file: []byte(`{}`)}})
			if err == nil {
				t.Fatal("accepted invalid Help package files")
			}
		})
	}
}
