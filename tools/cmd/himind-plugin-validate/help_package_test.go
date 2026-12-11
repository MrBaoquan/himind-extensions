package validate

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestTypedPackageHelpSharesV2Contract(t *testing.T) {
	for _, kind := range []string{"skill", "workflow"} {
		t.Run(kind, func(t *testing.T) {
			_, files := helpV2Fixture()
			mutateHelpV2(t, files, func(_ map[string]any, entry map[string]any) { entry["subject_kind"] = kind })
			capabilities := any([]string{"demo.status"})
			if kind == "skill" {
				capabilities = []map[string]string{{"id": "demo.status"}}
			}
			manifest := map[string]any{"capabilities": capabilities, "contributes": map[string]any{"help": map[string]any{"schema_version": 2, "entry": "help/index.json"}}}
			check := func() error {
				data, _ := json.Marshal(manifest)
				return ValidatePackageHelp(data, kind, func(path string) ([]byte, error) {
					data, ok := files[path]
					if !ok {
						return nil, fmt.Errorf("missing %s", path)
					}
					return data, nil
				})
			}
			if err := check(); err != nil {
				t.Fatal(err)
			}
			manifest["capabilities"] = []any{}
			if check() == nil {
				t.Fatal("accepted undeclared capability")
			}
			manifest["capabilities"] = capabilities
			manifest["contributes"].(map[string]any)["ready"] = true
			if check() == nil {
				t.Fatal("accepted unknown runtime contribution")
			}
			delete(manifest["contributes"].(map[string]any), "ready")
			content := files["help/guide.md"]
			delete(files, "help/guide.md")
			if check() == nil {
				t.Fatal("accepted missing content")
			}
			files["help/guide.md"] = content
			mutateHelpV2(t, files, func(_ map[string]any, entry map[string]any) { entry["subject_kind"] = "plugin" })
			if check() == nil {
				t.Fatal("accepted wrong host")
			}
			mutateHelpV2(t, files, func(_ map[string]any, entry map[string]any) {
				entry["subject_kind"] = kind
				entry["content_path"] = "../escape.md"
			})
			if check() == nil {
				t.Fatal("accepted escaped content")
			}
		})
	}
}
