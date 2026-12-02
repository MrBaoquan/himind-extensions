package main

import (
	"encoding/json"
)

func mediaMaintenanceJobs() (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	items := []map[string]any{}
	for _, spec := range []struct{ table, column, kind string }{{"media_transfers", "plan_json", "transfer"}, {"media_backup_jobs", "job_json", "backup"}, {"media_analysis_jobs", "job_json", "analysis"}} {
		rows, e := db.Query(`SELECT ` + spec.column + ` FROM ` + spec.table + ` ORDER BY updated_at DESC LIMIT 100`)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			var data string
			if e = rows.Scan(&data); e != nil {
				rows.Close()
				return nil, e
			}
			var item map[string]any
			if spec.kind == "transfer" {
				var p mediaTransferPlan
				if e = json.Unmarshal([]byte(data), &p); e != nil {
					rows.Close()
					return nil, e
				}
				item = transferPublic(&p).(map[string]any)
			} else if spec.kind == "analysis" {
				var j mediaAnalysisJob
				if e = json.Unmarshal([]byte(data), &j); e != nil {
					rows.Close()
					return nil, e
				}
				item = map[string]any{"job_id": j.ID, "state": j.State, "library_id": j.Input.LibraryID, "completed": j.Next, "total": len(j.Targets), "error": j.Error}
			} else {
				var j mediaBackupJob
				if e = json.Unmarshal([]byte(data), &j); e != nil {
					rows.Close()
					return nil, e
				}
				item = map[string]any{"job_id": j.ID, "state": j.State, "action": j.Action, "library_id": j.Input.LibraryID, "result": j.Result, "error": j.Error}
			}
			item["kind"] = spec.kind
			items = append(items, item)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return nil, e
		}
	}
	return map[string]any{"items": items, "limit_per_kind": 100}, nil
}
