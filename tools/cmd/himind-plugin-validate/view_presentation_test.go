package validate

import (
	"encoding/json"
	"os"
	"testing"
)

func TestViewPresentationOptInAndLegacy(t *testing.T) {
	source, err := os.ReadFile("../../../plugins/tech-radar/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err = json.Unmarshal(source, &manifest); err != nil {
		t.Fatal(err)
	}
	view := manifest["contributes"].(map[string]any)["views"].([]any)[0].(map[string]any)
	for _, mode := range []string{"embedded", "detached", "", "floating"} {
		view["presentation"] = map[string]any{"default": mode}
		payload, _ := json.Marshal(manifest)
		_, err = ParseManifest(payload)
		valid := mode == "embedded" || mode == "detached"
		if (err == nil) != valid {
			t.Fatalf("mode %q: %v", mode, err)
		}
	}
	delete(view, "presentation")
	payload, _ := json.Marshal(manifest)
	if _, err = ParseManifest(payload); err != nil {
		t.Fatalf("legacy manifest: %v", err)
	}
	view["presentation"] = map[string]any{"default": "embedded", "url": "https://invalid.test"}
	payload, _ = json.Marshal(manifest)
	if _, err = ParseManifest(payload); err == nil {
		t.Fatal("unknown presentation field accepted")
	}
}
