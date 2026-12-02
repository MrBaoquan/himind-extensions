package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

type exactSearchCursor struct {
	Fingerprint string `json:"fingerprint"`
	Revision    int64  `json:"revision"`
	Score       int    `json:"score"`
	UpdatedAt   string `json:"updated_at"`
	EntryType   string `json:"entry_type"`
	EntryID     string `json:"entry_id"`
}

// Keyset pages bind to a catalog revision. Concurrent writes explicitly expire
// the cursor; no result offsets shift silently and no complete result is copied.
func searchExactResources(db *sql.DB, in resourceSearchInput, limit int) (any, error) {
	normalized := in
	normalized.Cursor = ""
	normalized.Limit = 0
	normalized.Mode = "exact"
	sort.Strings(normalized.Kinds)
	normalized.AssetIDs = append([]string(nil), in.AssetIDs...)
	sort.Strings(normalized.AssetIDs)
	payload, _ := json.Marshal(normalized)
	sum := sha256.Sum256(payload)
	fingerprint := hex.EncodeToString(sum[:])
	cursor := exactSearchCursor{Fingerprint: fingerprint}
	hasCursor := in.Cursor != ""
	if hasCursor {
		data, err := base64.RawURLEncoding.DecodeString(in.Cursor)
		if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.EntryID == "" || cursor.Fingerprint != fingerprint {
			return nil, fmt.Errorf("INVALID_CURSOR: 游标与当前查询条件不匹配")
		}
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var revision int64
	if err = tx.QueryRow(`SELECT revision FROM media_query_clock WHERE singleton=1`).Scan(&revision); err != nil {
		return nil, err
	}
	if hasCursor && cursor.Revision != revision {
		return nil, fmt.Errorf("CURSOR_EXPIRED: 素材目录已更新，请重新检索")
	}
	cursor.Revision = revision
	where := []string{"(d.entry_type='candidate' OR EXISTS(SELECT 1 FROM libraries l WHERE l.id=d.library_id AND l.status='active'))"}
	if in.Scope == "library" {
		where = append(where, "d.entry_type='library'")
	} else if in.Scope == "sources" {
		where = append(where, "d.entry_type='candidate'")
	}
	args := []any{}
	if len(in.AssetIDs) > 0 {
		marks, values := placeholders(in.AssetIDs)
		where = append(where, "d.id IN ("+marks+")")
		args = append(args, values...)
	}
	if in.PreferredOnly {
		where = append(where, `EXISTS (SELECT 1 FROM json_each(d.tags) WHERE value=?)`)
		args = append(args, editingPriorityTag)
	}
	var folders []string
	if in.SourceFolder != nil {
		where = append(where, `d.id IN (SELECT id FROM candidates WHERE source_id=? AND missing=0 AND folder=?)`)
		args = append(args, in.SourceID, *in.SourceFolder)
		if !hasCursor {
			folders, err = sourceChildFolders(tx, in.SourceID, *in.SourceFolder)
			if err != nil {
				return nil, err
			}
		}
	}
	if in.LibraryID != "" && in.Scope != "sources" {
		where = append(where, "(entry_type='candidate' OR library_id=?)")
		args = append(args, in.LibraryID)
	}
	if len(in.Kinds) > 0 {
		marks, values := placeholders(in.Kinds)
		where = append(where, "kind IN ("+marks+")")
		args = append(args, values...)
	}
	filters := assetFilters{Folder: in.Folder, MinDimension: in.MinDimension, MinDurationMS: in.MinDurationMS, MaxDurationMS: in.MaxDurationMS}
	clauses, values := filters.where("")
	where = append(where, clauses...)
	args = append(args, values...)
	if in.MaxDurationMS > 0 {
		where = append(where, "(probe_state='ready' OR probe_state='probed' OR duration_ms>0)")
	}
	// Literal substring matching has complete Chinese recall, including a single
	// character, and treats %/_ as text rather than accidental SQL wildcards.
	for _, term := range strings.Fields(in.Query) {
		where = append(where, "instr(search_text,lower(?))>0")
		args = append(args, term)
	}

	base := `WITH matched AS (SELECT d.*,CASE WHEN ?!='' AND instr(lower(title),lower(?))>0 THEN 0 WHEN ?!='' AND instr(lower(tags||' '||collection),lower(?))>0 THEN 1 WHEN ?!='' AND instr(lower(relative_path),lower(?))>0 THEN 2 ELSE 3 END score FROM media_search_docs d WHERE ` + strings.Join(where, " AND ") + `) `
	if in.Query == "" {
		base = `WITH matched AS (SELECT d.*,3 score FROM media_search_docs d WHERE ` + strings.Join(where, " AND ") + `) `
	}
	// Collapse only a candidate's explicit adopted/curated representation. Equal
	// names, sizes or even bytes do not merge independent production occurrences.
	// Apply this before COUNT and keyset paging so every page has the same domain.
	if in.Scope == "all" && !in.PreferredOnly && len(in.AssetIDs) == 0 {
		base = strings.Replace(base, "WITH matched AS", "WITH raw_matched AS", 1)
		base += `, represented_candidates AS (SELECT DISTINCT COALESCE(json_extract(li.metadata_json,'$.selection_asset_id'),json_extract(li.metadata_json,'$.manifest.candidate_id'),'') candidate_id FROM raw_matched r JOIN library_items li ON r.entry_type='library' AND li.id=r.id), matched AS (SELECT * FROM raw_matched WHERE entry_type='library' OR id NOT IN (SELECT candidate_id FROM represented_candidates WHERE candidate_id!='')) `
	}
	valuesWithRank := []any{in.Query, in.Query, in.Query, in.Query, in.Query, in.Query}
	if in.Query == "" {
		valuesWithRank = nil
	}
	valuesWithRank = append(valuesWithRank, args...)
	var total int
	if err = tx.QueryRow(base+`SELECT COUNT(*) FROM matched`, valuesWithRank...).Scan(&total); err != nil {
		return nil, err
	}
	pageWhere := "1=1"
	if hasCursor {
		pageWhere = `(score>? OR (score=? AND updated_at<?) OR (score=? AND updated_at=? AND entry_type>?) OR (score=? AND updated_at=? AND entry_type=? AND id>?))`
		valuesWithRank = append(valuesWithRank, cursor.Score, cursor.Score, cursor.UpdatedAt, cursor.Score, cursor.UpdatedAt, cursor.EntryType, cursor.Score, cursor.UpdatedAt, cursor.EntryType, cursor.EntryID)
	}
	valuesWithRank = append(valuesWithRank, limit+1)
	query := base + `SELECT m.entry_type,m.id,m.library_id,m.kind,m.title,m.relative_path,COALESCE(li.local_path,c.path,''),COALESCE(li.bytes,c.bytes,0),m.updated_at,m.folder,m.width,m.height,m.duration_ms,
 COALESCE(c.fps,json_extract(li.metadata_json,'$.fps'),0),COALESCE(c.bit_depth,json_extract(li.metadata_json,'$.bit_depth'),0),COALESCE(c.codec,json_extract(li.metadata_json,'$.codec'),''),COALESCE(c.hdr,json_extract(li.metadata_json,'$.hdr'),''),COALESCE(c.captured_at,json_extract(li.metadata_json,'$.captured_at'),''),m.probe_state,COALESCE(c.thumb_state,json_extract(li.metadata_json,'$.thumb_state'),'pending'),COALESCE(li.license_name,''),COALESCE(li.source_url,''),COALESCE(li.source_provider,'local-folder'),m.tags,m.collection,COALESCE(li.metadata_json,'{}'),COALESCE(l.kind,''),m.score,COALESCE(sc.id,'')
 FROM (SELECT * FROM matched WHERE ` + pageWhere + ` ORDER BY score,updated_at DESC,entry_type,id LIMIT ?) m
 LEFT JOIN library_items li ON m.entry_type='library' AND li.id=m.id
 LEFT JOIN candidates c ON m.entry_type='candidate' AND c.id=m.id
 LEFT JOIN libraries l ON l.id=m.library_id ORDER BY m.score,m.updated_at DESC,m.entry_type,m.id`
	query = strings.Replace(query, " LEFT JOIN libraries l", ` LEFT JOIN candidates sc ON sc.id=COALESCE(json_extract(li.metadata_json,'$.selection_asset_id'),json_extract(li.metadata_json,'$.manifest.candidate_id'),'') AND sc.missing=0
 LEFT JOIN libraries l`, 1)
	rows, err := tx.Query(query, valuesWithRank...)
	if err != nil {
		return nil, err
	}
	type ranked struct {
		item  resourceSearchItem
		score int
	}
	results := []ranked{}
	for rows.Next() {
		var item resourceSearchItem
		var tags, metadata string
		var score int
		if err = rows.Scan(&item.EntryType, &item.ID, &item.LibraryID, &item.Kind, &item.Title, &item.RelativePath, &item.Path, &item.Bytes, &item.UpdatedAt, &item.Folder, &item.Width, &item.Height, &item.DurationMS, &item.FPS, &item.BitDepth, &item.Codec, &item.HDR, &item.CapturedAt, &item.ProbeState, &item.ThumbState, &item.LicenseName, &item.SourceURL, &item.Source, &tags, &item.Collection, &metadata, &item.LibraryKind, &score, &item.CandidateID); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal([]byte(tags), &item.Tags)
		item.AlsoLocal = in.Scope == "all" && item.CandidateID != ""
		results = append(results, ranked{item, score})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	hasMore := len(results) > limit
	if hasMore {
		results = results[:limit]
	}
	items := []resourceSearchItem{}
	for _, result := range results {
		item := result.item
		if info, e := os.Stat(item.Path); e == nil && info.Mode().IsRegular() {
			item.Availability = "available"
		} else {
			item.Availability = "missing"
		}
		items = append(items, item)
	}
	next := ""
	if hasMore {
		last := results[len(results)-1]
		cursor.Score = last.score
		cursor.UpdatedAt = last.item.UpdatedAt
		cursor.EntryType = last.item.EntryType
		cursor.EntryID = last.item.ID
		data, _ := json.Marshal(cursor)
		next = base64.RawURLEncoding.EncodeToString(data)
	}
	return map[string]any{"query": in.Query, "scope": in.Scope, "items": items, "total": total, "returned_count": len(items), "total_mode": "exact", "coverage": "all", "has_more": hasMore, "fts_available": true, "next_cursor": next, "catalog_revision": revision, "folders": folders}, nil
}

func sourceChildFolders(tx *sql.Tx, sourceID, folder string) ([]string, error) {
	prefix := folder
	if prefix != "" {
		prefix += "/"
	}
	rows, err := tx.Query(`SELECT DISTINCT folder FROM candidates WHERE source_id=? AND missing=0 AND substr(folder,1,length(?))=? ORDER BY folder`, sourceID, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var folders []string
	last := ""
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		name, _, _ := strings.Cut(strings.TrimPrefix(path, prefix), "/")
		if name != "" && name != last {
			folders = append(folders, name)
			last = name
		}
	}
	return folders, rows.Err()
}
