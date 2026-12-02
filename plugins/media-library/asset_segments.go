package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

type mediaSegment struct {
	ID        string         `json:"id,omitempty"`
	StartMS   int64          `json:"start_ms"`
	EndMS     int64          `json:"end_ms"`
	Text      string         `json:"text,omitempty"`
	Latitude  *float64       `json:"latitude,omitempty"`
	Longitude *float64       `json:"longitude,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}
type mediaSegmentInput struct {
	Ref      *mediaAssetRef `json:"ref"`
	Revision string         `json:"analysis_revision"`
	Segments []mediaSegment `json:"segments"`
	Query    string         `json:"query"`
	MinLat   *float64       `json:"min_lat,omitempty"`
	MaxLat   *float64       `json:"max_lat,omitempty"`
	MinLon   *float64       `json:"min_lon,omitempty"`
	MaxLon   *float64       `json:"max_lon,omitempty"`
	After    string         `json:"after,omitempty"`
	Limit    int            `json:"limit"`
}

func mediaSegmentOperation(write bool, in mediaSegmentInput) (any, error) {
	if in.Ref == nil || strings.TrimSpace(in.Revision) == "" || len(in.Revision) > 200 {
		return nil, fmt.Errorf("固定版本和 analysis_revision 必填")
	}
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	record, err := getAssetRecord(db, assetAccessInput{Ref: in.Ref})
	if err != nil {
		return nil, err
	}
	if write {
		return recordMediaSegments(db, record, in)
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 60
	}
	if limit > 200 {
		limit = 200
	}
	where := `version_id=? AND analysis_revision=? AND id>?`
	args := []any{record.Ref.VersionID, in.Revision, in.After}
	if in.Query != "" {
		where += ` AND instr(lower(json_extract(metadata_json,'$.text')),lower(?))>0`
		args = append(args, in.Query)
	}
	if in.MinLat != nil || in.MaxLat != nil || in.MinLon != nil || in.MaxLon != nil {
		if in.MinLat == nil || in.MaxLat == nil || in.MinLon == nil || in.MaxLon == nil || *in.MinLat < -90 || *in.MaxLat > 90 || *in.MinLon < -180 || *in.MaxLon > 180 || *in.MinLat > *in.MaxLat || *in.MinLon > *in.MaxLon {
			return nil, fmt.Errorf("空间过滤需要完整有效经纬度边界；跨日界线请分两次查询")
		}
		where += ` AND json_extract(metadata_json,'$.latitude') BETWEEN ? AND ? AND json_extract(metadata_json,'$.longitude') BETWEEN ? AND ?`
		args = append(args, *in.MinLat, *in.MaxLat, *in.MinLon, *in.MaxLon)
	}
	args = append(args, limit+1)
	rows, err := db.Query(`SELECT id,start_ms,end_ms,metadata_json FROM media_segments WHERE `+where+` ORDER BY id LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, data string
		var start, end int64
		if err = rows.Scan(&id, &start, &end, &data); err != nil {
			return nil, err
		}
		var metadata any
		if err = json.Unmarshal([]byte(data), &metadata); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"id": id, "ref": record.Ref, "start_ms": start, "end_ms": end, "metadata": metadata})
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = items[len(items)-1]["id"].(string)
	}
	return map[string]any{"items": items, "after": next, "coverage": "specified_version_and_analysis_revision", "spatial_model": "segment_representative_point", "semantic": false, "approximate": false}, nil
}

func recordMediaSegments(db *sql.DB, record *assetRecord, in mediaSegmentInput) (any, error) {
	if len(in.Segments) == 0 || len(in.Segments) > 10000 {
		return nil, fmt.Errorf("每批需要1到10000个片段")
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for i, segment := range in.Segments {
		if segment.StartMS < 0 || segment.EndMS <= segment.StartMS || len(segment.Text) > 10000 {
			return nil, fmt.Errorf("片段区间或文本无效")
		}
		if (segment.Latitude == nil) != (segment.Longitude == nil) {
			return nil, fmt.Errorf("经纬度必须同时提供")
		}
		if segment.Latitude != nil && (math.IsNaN(*segment.Latitude) || math.IsInf(*segment.Latitude, 0) || math.Abs(*segment.Latitude) > 90 || math.IsNaN(*segment.Longitude) || math.IsInf(*segment.Longitude, 0) || math.Abs(*segment.Longitude) > 180) {
			return nil, fmt.Errorf("经纬度无效")
		}
		metadata := map[string]any{"text": segment.Text, "metadata": segment.Metadata, "provenance": "caller_asserted"}
		if segment.Latitude != nil {
			metadata["latitude"], metadata["longitude"] = *segment.Latitude, *segment.Longitude
		}
		if err = validatePortableManifest(metadata); err != nil {
			return nil, err
		}
		data, _ := json.Marshal(metadata)
		id := firstNonEmpty(segment.ID, stableID("segment", fmt.Sprintf("%s|%s|%d", record.Ref.VersionID, in.Revision, i)))
		var prior string
		var start, end int64
		if e := tx.QueryRow(`SELECT metadata_json,start_ms,end_ms FROM media_segments WHERE id=? AND version_id=? AND analysis_revision=?`, id, record.Ref.VersionID, in.Revision).Scan(&prior, &start, &end); e == nil {
			if prior != string(data) || start != segment.StartMS || end != segment.EndMS {
				return nil, fmt.Errorf("ANALYSIS_REVISION_CONFLICT: 已有分析修订不可覆盖")
			}
			continue
		} else if e != sql.ErrNoRows {
			return nil, e
		}
		if _, err = tx.Exec(`INSERT INTO media_segments VALUES(?,?,?,?,?,?)`, id, record.Ref.VersionID, segment.StartMS, segment.EndMS, in.Revision, string(data)); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{"state": "recorded", "segments": len(in.Segments), "analysis_revision": in.Revision, "paid_models": false, "provenance": "caller_asserted"}, nil
}
