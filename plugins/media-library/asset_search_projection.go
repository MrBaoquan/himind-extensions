package main

import (
	"database/sql"
	"fmt"
)

// A rebuildable projection keeps structured facts and normalized searchable
// text in SQLite columns. Full-file metadata is read only for the selected page.
const mediaSearchDocsSchema = `CREATE TABLE IF NOT EXISTS media_search_docs(
 entry_type TEXT NOT NULL,id TEXT NOT NULL,library_id TEXT NOT NULL,kind TEXT NOT NULL,
 title TEXT NOT NULL,relative_path TEXT NOT NULL,updated_at TEXT NOT NULL,
 search_text TEXT NOT NULL,tags TEXT NOT NULL,collection TEXT NOT NULL,folder TEXT NOT NULL,
 width INTEGER NOT NULL,height INTEGER NOT NULL,duration_ms INTEGER NOT NULL,probe_state TEXT NOT NULL,
 PRIMARY KEY(entry_type,id));
 CREATE INDEX IF NOT EXISTS media_search_recent ON media_search_docs(updated_at DESC,entry_type,id);
 CREATE INDEX IF NOT EXISTS media_search_scope ON media_search_docs(library_id,kind,updated_at DESC,id);
 CREATE INDEX IF NOT EXISTS media_search_dimensions ON media_search_docs(max(width,height),kind,updated_at DESC);
 CREATE INDEX IF NOT EXISTS media_search_duration ON media_search_docs(duration_ms,kind,updated_at DESC);
`

func mediaSearchDocSelect(table, condition string) string {
	if table == "library_items" {
		return `SELECT 'library',li.id,li.library_id,li.kind,li.title,li.relative_path,li.adopted_at,
 lower(li.title||' '||li.relative_path||' '||COALESCE(u.tags_json,json_extract(li.metadata_json,'$.tags'),'[]')||' '||COALESCE(json_extract(li.metadata_json,'$.collection'),'')||' '||li.license_name||' '||li.author),
 COALESCE(u.tags_json,json_extract(li.metadata_json,'$.tags'),'[]'),COALESCE(json_extract(li.metadata_json,'$.collection'),''),COALESCE(json_extract(li.metadata_json,'$.folder'),''),
 COALESCE(json_extract(li.metadata_json,'$.width'),0),COALESCE(json_extract(li.metadata_json,'$.height'),0),COALESCE(json_extract(li.metadata_json,'$.duration_ms'),0),COALESCE(json_extract(li.metadata_json,'$.probe_state'),'pending')
 FROM library_items li LEFT JOIN user_asset_state u ON u.asset_id=li.id WHERE li.deleted_at='' AND ` + condition
	}
	return `SELECT 'candidate',c.id,'',c.kind,c.name,c.relative_path,c.updated_at,
 lower(c.name||' '||c.relative_path||' '||COALESCE(u.tags_json,'[]')),COALESCE(u.tags_json,'[]'),'',c.folder,c.width,c.height,c.duration_ms,c.probe_state
 FROM candidates c LEFT JOIN user_asset_state u ON u.asset_id=c.id WHERE c.missing=0 AND ` + condition
}

func ensureMediaSearchProjection(tx *sql.Tx) error {
	if _, err := tx.Exec(mediaSearchDocsSchema); err != nil {
		return err
	}
	for _, spec := range []struct{ table, entry, alias string }{{"library_items", "library", "li"}, {"candidates", "candidate", "c"}} {
		for _, action := range []string{"INSERT", "UPDATE", "DELETE"} {
			body := fmt.Sprintf(`DELETE FROM media_search_docs WHERE entry_type='%s' AND id=OLD.id;`, spec.entry)
			if action == "INSERT" {
				body = ""
			}
			if action != "DELETE" {
				body += `INSERT OR REPLACE INTO media_search_docs ` + mediaSearchDocSelect(spec.table, spec.alias+`.id=NEW.id`) + `;`
			}
			statement := fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS media_doc_%s_%s AFTER %s ON %s BEGIN %s END`, spec.table, action, action, spec.table, body)
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO media_search_docs ` + mediaSearchDocSelect(spec.table, "1=1")); err != nil {
			return err
		}
	}
	for _, action := range []string{"INSERT", "UPDATE", "DELETE"} {
		ref := "NEW"
		if action == "DELETE" {
			ref = "OLD"
		}
		body := `DELETE FROM media_search_docs WHERE id=` + ref + `.asset_id;`
		body += `INSERT OR REPLACE INTO media_search_docs ` + mediaSearchDocSelect("library_items", "li.id="+ref+".asset_id") + `;`
		body += `INSERT OR REPLACE INTO media_search_docs ` + mediaSearchDocSelect("candidates", "c.id="+ref+".asset_id") + `;`
		if _, err := tx.Exec(fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS media_doc_user_%s AFTER %s ON user_asset_state BEGIN %s END`, action, action, body)); err != nil {
			return err
		}
	}
	return nil
}
