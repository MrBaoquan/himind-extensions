package main

import (
	"database/sql"
	"fmt"
	"strings"
)

// The legacy item remains a browsing projection. Identity and immutable file
// bindings live separately, so neither a mount point nor a digest is an asset ID.
const assetPlatformSchema = `
CREATE TABLE IF NOT EXISTS media_catalog (
 singleton INTEGER PRIMARY KEY CHECK(singleton=1), id TEXT NOT NULL UNIQUE,
 revision INTEGER NOT NULL DEFAULT 0, portable_revision INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS media_assets (
 id TEXT PRIMARY KEY, kind TEXT NOT NULL, origin_type TEXT NOT NULL, created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS media_files (
 id TEXT PRIMARY KEY, sha256 TEXT NOT NULL DEFAULT '', bytes INTEGER NOT NULL, storage_scope TEXT NOT NULL DEFAULT '',
 hash_state TEXT NOT NULL CHECK(hash_state IN ('pending','verified')),
 identity_hint TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL,
 CHECK(hash_state!='verified' OR (length(sha256)=64 AND sha256 NOT GLOB '*[^a-f0-9]*'))
);
CREATE INDEX IF NOT EXISTS media_files_content ON media_files(sha256,bytes) WHERE hash_state='verified';
CREATE TRIGGER IF NOT EXISTS media_files_immutable BEFORE UPDATE ON media_files WHEN OLD.hash_state='verified'
 BEGIN SELECT RAISE(ABORT,'immutable verified media file'); END;
CREATE TABLE IF NOT EXISTS media_versions (
 id TEXT PRIMARY KEY, asset_id TEXT NOT NULL REFERENCES media_assets(id),
 file_id TEXT NOT NULL REFERENCES media_files(id), created_at TEXT NOT NULL
);
CREATE TRIGGER IF NOT EXISTS media_versions_immutable BEFORE UPDATE ON media_versions
 BEGIN SELECT RAISE(ABORT,'immutable asset version'); END;
CREATE TABLE IF NOT EXISTS media_members (
 entry_id TEXT PRIMARY KEY REFERENCES library_items(id), library_id TEXT NOT NULL,
 asset_id TEXT NOT NULL REFERENCES media_assets(id), version_id TEXT NOT NULL REFERENCES media_versions(id)
);
CREATE INDEX IF NOT EXISTS media_members_asset ON media_members(asset_id,version_id,library_id);
CREATE TABLE IF NOT EXISTS media_aliases (
 namespace TEXT NOT NULL, legacy_id TEXT NOT NULL, asset_id TEXT NOT NULL, version_id TEXT NOT NULL,
 PRIMARY KEY(namespace,legacy_id)
);
CREATE TABLE IF NOT EXISTS media_storages (
 id TEXT PRIMARY KEY, root_path TEXT NOT NULL, kind TEXT NOT NULL DEFAULT 'local', priority INTEGER NOT NULL DEFAULT 100
);
CREATE TABLE IF NOT EXISTS media_locations (
 id TEXT PRIMARY KEY, file_id TEXT NOT NULL REFERENCES media_files(id), storage_id TEXT NOT NULL REFERENCES media_storages(id),
 relative_path TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'registered', verified_at TEXT NOT NULL DEFAULT '',
 UNIQUE(file_id,storage_id,relative_path)
);
CREATE TABLE IF NOT EXISTS media_origins (
 id TEXT PRIMARY KEY, asset_id TEXT NOT NULL, version_id TEXT NOT NULL, producer TEXT NOT NULL,
 occurrence_key TEXT NOT NULL, manifest_json TEXT NOT NULL, created_at TEXT NOT NULL,
 UNIQUE(producer,occurrence_key)
);
CREATE TABLE IF NOT EXISTS media_ingests (
 id TEXT PRIMARY KEY, producer TEXT NOT NULL, idempotency_key TEXT NOT NULL, request_digest TEXT NOT NULL,
 request_json TEXT NOT NULL, asset_id TEXT NOT NULL, version_id TEXT NOT NULL, entry_id TEXT NOT NULL,
 state TEXT NOT NULL, receipt_json TEXT NOT NULL DEFAULT '{}', error TEXT NOT NULL DEFAULT '', inspected_sha256 TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(producer,idempotency_key)
);
CREATE TABLE IF NOT EXISTS media_events (
 revision INTEGER PRIMARY KEY AUTOINCREMENT, event_id TEXT NOT NULL UNIQUE, library_id TEXT NOT NULL,
 payload_json TEXT NOT NULL, delivered INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS media_uses (
 id TEXT PRIMARY KEY, consumer TEXT NOT NULL, occurrence_key TEXT NOT NULL, asset_id TEXT NOT NULL,
 version_id TEXT NOT NULL, receipt_json TEXT NOT NULL, created_at TEXT NOT NULL, UNIQUE(consumer,occurrence_key)
);
CREATE TABLE IF NOT EXISTS media_materializations (
 id TEXT PRIMARY KEY, consumer TEXT NOT NULL, occurrence_key TEXT NOT NULL, request_digest TEXT NOT NULL,
 receipt_json TEXT NOT NULL, created_at TEXT NOT NULL, UNIQUE(consumer,occurrence_key)
);
CREATE TABLE IF NOT EXISTS media_analysis (
 version_id TEXT NOT NULL, analysis_type TEXT NOT NULL, recipe TEXT NOT NULL,
 state TEXT NOT NULL, payload_json TEXT NOT NULL DEFAULT '{}', updated_at TEXT NOT NULL,
 PRIMARY KEY(version_id,analysis_type,recipe)
);
CREATE TABLE IF NOT EXISTS media_segments (
 id TEXT PRIMARY KEY, version_id TEXT NOT NULL, start_ms INTEGER NOT NULL, end_ms INTEGER NOT NULL,
 analysis_revision TEXT NOT NULL, metadata_json TEXT NOT NULL DEFAULT '{}', CHECK(start_ms>=0 AND end_ms>start_ms)
);
CREATE INDEX IF NOT EXISTS media_segments_version ON media_segments(version_id,start_ms);
CREATE TABLE IF NOT EXISTS media_query_clock (singleton INTEGER PRIMARY KEY CHECK(singleton=1),revision INTEGER NOT NULL DEFAULT 0);
INSERT OR IGNORE INTO media_query_clock(singleton) VALUES(1);
`

func ensureAssetPlatformSchema(db *sql.DB) error {
	var applied int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE name='media_asset_platform_v1'`).Scan(&applied); err != nil {
		return err
	}
	if applied > 0 {
		return nil
	}
	// Remove only the legacy byte-dedup constraint. Keep every column, index,
	// trigger and row, including fields added by other migrations.
	if _, err := db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer db.Exec(`PRAGMA foreign_keys=ON`)
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var createSQL string
	if err = tx.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='library_items'`).Scan(&createSQL); err != nil {
		return err
	}
	if strings.Contains(createSQL, "UNIQUE(library_id, sha256)") {
		rows, err := tx.Query(`SELECT sql FROM sqlite_master WHERE tbl_name='library_items' AND sql IS NOT NULL AND type IN ('index','trigger')`)
		if err != nil {
			return err
		}
		var extras []string
		for rows.Next() {
			var s string
			if err = rows.Scan(&s); err != nil {
				rows.Close()
				return err
			}
			extras = append(extras, s)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		next := strings.Replace(createSQL, "library_items", "library_items_next", 1)
		next = strings.Replace(next, ",\n  UNIQUE(library_id, sha256)", "", 1)
		next = strings.Replace(next, ",\r\n  UNIQUE(library_id, sha256)", "", 1)
		if strings.Contains(next, "UNIQUE(library_id, sha256)") {
			return fmt.Errorf("unrecognized legacy uniqueness schema")
		}
		for _, s := range []string{next, `INSERT INTO library_items_next SELECT * FROM library_items`, `DROP TABLE library_items`, `ALTER TABLE library_items_next RENAME TO library_items`} {
			if _, err = tx.Exec(s); err != nil {
				return err
			}
		}
		for _, s := range extras {
			if _, err = tx.Exec(s); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec(assetPlatformSchema); err != nil {
		return err
	}
	if err = ensureMediaSearchProjection(tx); err != nil {
		return err
	}
	for _, table := range []string{"candidates", "library_items", "libraries", "user_asset_state"} {
		for _, action := range []string{"INSERT", "UPDATE", "DELETE"} {
			if _, err = tx.Exec(fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS media_query_%s_%s AFTER %s ON %s BEGIN UPDATE media_query_clock SET revision=revision+1 WHERE singleton=1; END`, table, action, action, table)); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec(`INSERT OR IGNORE INTO media_catalog(singleton,id) VALUES(1,?)`, randomID("catalog")); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO schema_migrations(name,applied_at) VALUES('media_asset_platform_v1',?)`, nowRFC3339()); err != nil {
		return err
	}
	return tx.Commit()
}
