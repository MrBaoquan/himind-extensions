package archify

import (
	"encoding/json"
	"os"
)

func projectPointer(root, id, name string) *ProjectInfo {
	project := ProjectFor(root, id, name)
	return &project
}

func candidateMetadata(workspace, path string) (*FileRef, *CommitInfo, map[string]any) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, nil
	}
	var candidate map[string]any
	if err := json.Unmarshal(data, &candidate); err != nil {
		return nil, nil, nil
	}
	var candidateFile *FileRef
	if ref, err := fileRef(workspace, "candidate", path); err == nil {
		candidateFile = &ref
	}
	var commit *CommitInfo
	if meta := mapValue(candidate, "meta"); meta != nil {
		if repository := mapValue(meta, "repository"); repository != nil {
			if revision := stringValue(repository, "revision"); revision != "" {
				commit = &CommitInfo{Revision: revision}
			}
		}
	}
	counts := map[string]any{}
	for _, key := range []string{"components", "connections", "boundaries", "entities", "relationships", "participants", "messages", "steps", "nodes", "edges", "events", "items"} {
		if values, ok := candidate[key].([]any); ok {
			counts[key] = len(values)
		}
	}
	if len(counts) == 0 {
		counts = nil
	}
	return candidateFile, commit, counts
}
