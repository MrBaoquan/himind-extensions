package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type mediaIngestInput struct {
	LibraryID            string          `json:"library_id"`
	Producer             string          `json:"producer"`
	IdempotencyKey       string          `json:"idempotency_key"`
	SourcePath           string          `json:"source_path"`
	ExpectedSHA256       string          `json:"expected_sha256,omitempty"`
	Mode                 string          `json:"mode,omitempty"`
	OriginType           string          `json:"origin_type"`
	Batch                string          `json:"batch,omitempty"`
	BatchID              string          `json:"batch_id,omitempty"`
	OriginalRelativePath string          `json:"original_relative_path,omitempty"`
	Title                string          `json:"title,omitempty"`
	Tags                 []string        `json:"tags,omitempty"`
	Collection           string          `json:"collection,omitempty"`
	LicenseName          string          `json:"license_name,omitempty"`
	LicenseURL           string          `json:"license_url,omitempty"`
	Author               string          `json:"author,omitempty"`
	SourceURL            string          `json:"source_url,omitempty"`
	Manifest             json.RawMessage `json:"manifest,omitempty"`
}
type mediaIngestReceipt struct {
	Schema           string        `json:"schema"`
	JobID            string        `json:"job_id"`
	State            string        `json:"state"`
	Ref              mediaAssetRef `json:"ref"`
	EntryID          string        `json:"entry_id"`
	Path             string        `json:"path"`
	RelativePath     string        `json:"relative_path"`
	Bytes            int64         `json:"bytes"`
	Revision         int64         `json:"revision"`
	PortableRevision int64         `json:"portable_revision"`
	OriginID         string        `json:"origin_id"`
	CreatedAt        string        `json:"created_at"`
}
type mediaIngestJob struct {
	ID        string              `json:"job_id"`
	State     string              `json:"state"`
	Error     string              `json:"error,omitempty"`
	Receipt   *mediaIngestReceipt `json:"receipt,omitempty"`
	Input     mediaIngestInput    `json:"-"`
	AssetID   string              `json:"-"`
	VersionID string              `json:"-"`
	EntryID   string              `json:"-"`
}

func validateIngest(in *mediaIngestInput) error {
	if in.LibraryID == "" || in.Producer == "" || in.IdempotencyKey == "" {
		return fmt.Errorf("library_id、producer 和 idempotency_key 必填")
	}
	if len(in.Producer) > 200 || len(in.IdempotencyKey) > 500 {
		return fmt.Errorf("入库幂等标识过长")
	}
	if len(in.BatchID) > 200 {
		return fmt.Errorf("批次标识过长")
	}
	if in.Mode == "" {
		in.Mode = "copy"
	}
	if in.Mode != "copy" && in.Mode != "reference" {
		return fmt.Errorf("mode 必须是 copy 或 reference")
	}
	switch in.OriginType {
	case "capture", "import", "download", "generation", "render", "processing":
	default:
		return fmt.Errorf("不支持的 origin_type")
	}
	if in.ExpectedSHA256 != "" && !acquisitionDigestPattern.MatchString(in.ExpectedSHA256) {
		return fmt.Errorf("expected_sha256 必须为完整 SHA256")
	}
	p, err := filepath.Abs(strings.TrimSpace(in.SourcePath))
	if err != nil || strings.TrimSpace(in.SourcePath) == "" {
		return fmt.Errorf("源文件路径无效")
	}
	in.SourcePath = p
	if mediaExtensions[strings.ToLower(filepath.Ext(p))] == "" {
		return fmt.Errorf("不支持入库的媒体类型")
	}
	if len(in.Manifest) == 0 {
		in.Manifest = json.RawMessage(`{}`)
	}
	if len(in.Manifest) > 1<<20 {
		return fmt.Errorf("来源清单超过 1 MiB")
	}
	var manifest any
	if json.Unmarshal(in.Manifest, &manifest) != nil {
		return fmt.Errorf("来源清单必须是 JSON")
	}
	if err = validatePortableManifest(manifest); err != nil {
		return err
	}
	for _, raw := range []string{in.SourceURL, in.LicenseURL} {
		if err = validatePortableManifest(raw); err != nil {
			return err
		}
	}
	in.Tags = normalizeAdoptionTags(in.Tags)
	in.Collection = normalizeAdoptionCollection(in.Collection)
	return nil
}

func validatePortableManifest(value any) error {
	switch v := value.(type) {
	case map[string]any:
		for k, x := range v {
			key := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(k, "_", ""), "-", ""))
			switch key {
			case "apikey", "authorization", "cookie", "cookies", "secret", "clientsecret", "accesstoken", "refreshtoken", "password", "credential", "credentials":
				return fmt.Errorf("来源清单不能保存凭据字段 %s", k)
			}
			if err := validatePortableManifest(x); err != nil {
				return err
			}
		}
	case []any:
		for _, x := range v {
			if err := validatePortableManifest(x); err != nil {
				return err
			}
		}
	case string:
		if u, err := url.Parse(v); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			if u.User != nil {
				return fmt.Errorf("来源清单不能保存带凭据的 URL")
			}
			for k := range u.Query() {
				key := strings.ToLower(k)
				if strings.Contains(key, "signature") || strings.Contains(key, "token") || key == "sig" || key == "x-amz-credential" {
					return fmt.Errorf("来源清单不能保存临时签名 URL")
				}
			}
		}
	}
	return nil
}

func ingestRequestDigest(in mediaIngestInput) (string, string, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), string(data), nil
}

func reserveMediaIngest(db *sql.DB, in mediaIngestInput) (*mediaIngestJob, error) {
	if err := validateIngest(&in); err != nil {
		return nil, err
	}
	digest, payload, err := ingestRequestDigest(in)
	if err != nil {
		return nil, err
	}
	now := nowRFC3339()
	_, err = db.Exec(`INSERT OR IGNORE INTO media_ingests(id,producer,idempotency_key,request_digest,request_json,asset_id,version_id,entry_id,state,created_at,updated_at)
 VALUES(?,?,?,?,?,?,?,?,'accepted',?,?)`, randomID("ingest"), in.Producer, in.IdempotencyKey, digest, payload, randomID("asset"), randomID("version"), randomID("entry"), now, now)
	if err != nil {
		return nil, err
	}
	var id, recorded string
	if err = db.QueryRow(`SELECT id,request_digest FROM media_ingests WHERE producer=? AND idempotency_key=?`, in.Producer, in.IdempotencyKey).Scan(&id, &recorded); err != nil {
		return nil, err
	}
	if digest != recorded {
		return nil, fmt.Errorf("IDEMPOTENCY_CONFLICT: 同一幂等键的来源清单或请求已变化")
	}
	return loadMediaIngest(db, id)
}

func loadMediaIngest(db *sql.DB, id string) (*mediaIngestJob, error) {
	j := &mediaIngestJob{}
	var input, receipt string
	if err := db.QueryRow(`SELECT id,state,error,request_json,asset_id,version_id,entry_id,receipt_json FROM media_ingests WHERE id=?`, id).Scan(&j.ID, &j.State, &j.Error, &input, &j.AssetID, &j.VersionID, &j.EntryID, &receipt); err != nil {
		return nil, fmt.Errorf("INGEST_NOT_FOUND: 入库任务不存在")
	}
	if err := json.Unmarshal([]byte(input), &j.Input); err != nil {
		return nil, err
	}
	if receipt != "{}" {
		j.Receipt = &mediaIngestReceipt{}
		if err := json.Unmarshal([]byte(receipt), j.Receipt); err != nil {
			return nil, err
		}
	}
	return j, nil
}

// Safe, readable paths are reserved per durable ingestion intent, never per
// mutable tag or content hash. Original relative directories are retained.
func readableAssetRelative(in mediaIngestInput, jobID string) (string, error) {
	labels := map[string]string{"capture": "航拍原片", "import": "用户导入", "download": "在线采集", "generation": "AI生成", "render": "创作台成片", "processing": "加工素材"}
	batch := safeArchiveComponent(firstNonEmpty(in.Batch, "导入批次")) + "__" + strings.TrimPrefix(jobID, "ingest-")[:12]
	if in.BatchID != "" {
		// Explicit producer batches group thousands of files in one readable folder.
		// Keep filenames distinct per intent, including after sanitizing camera names.
		key := stableID("batch", in.LibraryID+"|"+in.Producer+"|"+in.BatchID)
		batch = safeArchiveComponent(firstNonEmpty(in.Batch, "导入批次")) + "__" + strings.TrimPrefix(key, "batch-")[:12]
	}
	relative := strings.ReplaceAll(in.OriginalRelativePath, "\\", "/")
	if relative == "" {
		relative = filepath.Base(in.SourcePath)
	}
	if strings.HasPrefix(relative, "/") || filepath.IsAbs(relative) || strings.Contains(relative, ":") {
		return "", fmt.Errorf("原始相对路径不可为绝对路径")
	}
	parts := strings.Split(relative, "/")
	for i, p := range parts {
		if p == ".." || p == "." || p == "" {
			return "", fmt.Errorf("原始相对路径不能越界")
		}
		parts[i] = safeArchiveComponent(p)
	}
	if in.BatchID != "" {
		last := len(parts) - 1
		ext := filepath.Ext(parts[last])
		parts[last] = strings.TrimSuffix(parts[last], ext) + "__" + strings.TrimPrefix(jobID, "ingest-")[:12] + ext
	}
	p := filepath.ToSlash(filepath.Join(append([]string{"assets", labels[in.OriginType], batch}, parts...)...))
	if len([]rune(p)) > 210 {
		return "", fmt.Errorf("归档相对路径过长，请缩短批次或原始目录")
	}
	return p, nil
}

func safeArchiveComponent(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.Trim(s, " .")
	if s == "" {
		s = "未命名"
	}
	if len([]rune(s)) > 80 {
		ext := filepath.Ext(s)
		r := []rune(strings.TrimSuffix(s, ext))
		if len(r) > 60 {
			r = r[:60]
		}
		s = string(r) + ext
	}
	base := strings.ToUpper(strings.SplitN(s, ".", 2)[0])
	if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" || (len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9') {
		s = "_" + s
	}
	return s
}

type ingestCommitHook func(*sql.Tx, string, mediaAssetRef) error

func executeMediaIngest(ctx context.Context, db *sql.DB, j *mediaIngestJob, hook ingestCommitHook) (receipt *mediaIngestReceipt, err error) {
	// Process-scoped OS locks release on crash; no stale lease can cause a second
	// writer to race a slow multi-GB copy. Each retry uses the persisted request.
	unlock, err := lockMediaOperation(j.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	j, err = loadMediaIngest(db, j.ID)
	if err != nil {
		return nil, err
	}
	if j.Receipt != nil {
		return j.Receipt, nil
	}
	if j.State == "canceled" {
		return nil, fmt.Errorf("INGEST_CANCELED: 入库已取消")
	}
	defer func() {
		if err != nil {
			_, _ = db.Exec(`UPDATE media_ingests SET state='failed',error=?,updated_at=? WHERE id=? AND state!='canceled' AND receipt_json='{}'`, err.Error(), nowRFC3339(), j.ID)
		}
	}()
	in := j.Input
	library, err := getLibraryWithDB(db, in.LibraryID)
	if err != nil {
		return nil, err
	}
	if library.State != "online" || library.AccessMode == "read_only" || library.AccessMode == "readonly" {
		return nil, fmt.Errorf("TARGET_UNAVAILABLE: 目标资源库当前不可写")
	}
	if library.BackendType == "smb" && in.Mode == "reference" {
		return nil, fmt.Errorf("共享库不能登记其他机器的本地引用")
	}
	if _, err = db.Exec(`UPDATE media_ingests SET state='inspecting',error='',updated_at=? WHERE id=? AND state!='canceled'`, nowRFC3339(), j.ID); err != nil {
		return nil, err
	}
	info, err := os.Stat(in.SourcePath)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("SOURCE_UNAVAILABLE: 原输出不可用，归档重试不会重新生成")
	}
	digest, err := verifiedFileHashContext(ctx, in.SourcePath)
	if err != nil {
		return nil, err
	}
	afterInfo, statErr := os.Stat(in.SourcePath)
	if statErr != nil || !os.SameFile(info, afterInfo) || info.Size() != afterInfo.Size() || !info.ModTime().Equal(afterInfo.ModTime()) {
		return nil, fmt.Errorf("CONTENT_CHANGED: 源文件在检查期间变化")
	}
	if in.ExpectedSHA256 != "" && digest != in.ExpectedSHA256 {
		return nil, fmt.Errorf("CONTENT_CHANGED: 源文件与生产清单摘要不同")
	}
	// Pin the inspected bytes before publishing, including across process crashes.
	var pinned string
	if err = db.QueryRow(`SELECT inspected_sha256 FROM media_ingests WHERE id=?`, j.ID).Scan(&pinned); err != nil {
		return nil, err
	}
	if pinned != "" && pinned != digest {
		return nil, fmt.Errorf("CONTENT_CHANGED: 重试源文件已变化")
	}
	if _, err = db.Exec(`UPDATE media_ingests SET inspected_sha256=?,state='staging',updated_at=? WHERE id=? AND state!='canceled'`, digest, nowRFC3339(), j.ID); err != nil {
		return nil, err
	}
	target, relative := in.SourcePath, ""
	if in.Mode == "copy" {
		relative, err = readableAssetRelative(in, j.ID)
		if err != nil {
			return nil, err
		}
		target, err = assetTargetWithin(library.RootURI, filepath.Join(library.RootURI, filepath.FromSlash(relative)))
		if err != nil {
			return nil, err
		}
		if err = commitAcquisitionCopy(ctx, in.SourcePath, target, digest); err != nil {
			return nil, err
		}
	}
	if actual, e := verifiedFileHash(target); e != nil || actual != digest {
		return nil, fmt.Errorf("CONTENT_CHANGED: 已归档文件校验失败")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`UPDATE media_ingests SET state='committing',updated_at=? WHERE id=? AND state!='canceled' AND receipt_json='{}'`, nowRFC3339(), j.ID)
	if err != nil {
		return nil, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return nil, fmt.Errorf("INGEST_CANCELED: 入库已取消或已由其他执行完成")
	}
	// A migration can switch the root while this process hashes/copies bytes.
	// Recheck the root under the same write transaction before publishing metadata.
	var currentRoot, currentMode string
	if err = tx.QueryRow(`SELECT root_uri,access_mode FROM libraries WHERE id=?`, library.ID).Scan(&currentRoot, &currentMode); err != nil {
		return nil, err
	}
	if currentRoot != library.RootURI || currentMode == "read_only" || currentMode == "readonly" {
		return nil, fmt.Errorf("TARGET_CHANGED: 资源库位置或写入状态已变化，请重试入库")
	}
	var catalog string
	if err = tx.QueryRow(`SELECT id FROM media_catalog WHERE singleton=1`).Scan(&catalog); err != nil {
		return nil, err
	}
	fileID := ""
	err = tx.QueryRow(`SELECT id FROM media_files WHERE sha256=? AND bytes=? AND storage_scope=? AND hash_state='verified' LIMIT 1`, digest, info.Size(), library.ID).Scan(&fileID)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	now := nowRFC3339()
	if fileID == "" {
		fileID = randomID("file")
		if _, err = tx.Exec(`INSERT INTO media_files(id,sha256,bytes,storage_scope,hash_state,created_at) VALUES(?,?,?,?,'verified',?)`, fileID, digest, info.Size(), library.ID, now); err != nil {
			return nil, err
		}
	}
	kind := mediaExtensions[strings.ToLower(filepath.Ext(in.SourcePath))]
	ref := mediaAssetRef{Schema: "himind.media-asset-ref.v1", CatalogID: catalog, LibraryID: library.ID, AssetID: j.AssetID, VersionID: j.VersionID, FileID: fileID, ContentDigest: &assetDigest{"sha256", digest}, Role: "original"}
	if _, err = tx.Exec(`INSERT INTO media_assets VALUES(?,?,?,?)`, j.AssetID, kind, in.OriginType, now); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(`INSERT INTO media_versions VALUES(?,?,?,?)`, j.VersionID, j.AssetID, fileID, now); err != nil {
		return nil, err
	}
	metadata := map[string]any{"tags": in.Tags, "collection": in.Collection, "origin_type": in.OriginType, "manifest": json.RawMessage(in.Manifest), "date_type": "imported", "batch": in.Batch, "batch_id": in.BatchID, "original_relative_path": in.OriginalRelativePath}
	encoded, _ := json.Marshal(metadata)
	title := firstNonEmpty(in.Title, filepath.Base(in.SourcePath))
	if _, err = tx.Exec(`INSERT INTO library_items(id,library_id,sha256,relative_path,local_path,kind,title,bytes,author,license_name,license_url,source_provider,source_id,source_url,adopted_by,adopted_at,updated_at,metadata_json) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, j.EntryID, library.ID, digest, relative, target, kind, title, info.Size(), in.Author, in.LicenseName, in.LicenseURL, in.Producer, in.IdempotencyKey, in.SourceURL, in.Producer, now, now, string(encoded)); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(`INSERT INTO media_members VALUES(?,?,?,?)`, j.EntryID, library.ID, j.AssetID, j.VersionID); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(`INSERT INTO media_aliases VALUES(?,?,?,?)`, "library:"+library.ID, j.EntryID, j.AssetID, j.VersionID); err != nil {
		return nil, err
	}
	storage, root, rel := "storage-"+library.ID, library.RootURI, relative
	if in.Mode == "reference" {
		storage, root, rel = randomID("storage"), filepath.Dir(target), filepath.Base(target)
	}
	if _, err = tx.Exec(`INSERT OR IGNORE INTO media_storages(id,root_path,kind) VALUES(?,?,?)`, storage, root, library.BackendType); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(`INSERT OR IGNORE INTO media_locations VALUES(?,?,?,?,'verified',?)`, randomID("location"), fileID, storage, filepath.ToSlash(rel), now); err != nil {
		return nil, err
	}
	origin := randomID("origin")
	if _, err = tx.Exec(`INSERT INTO media_origins VALUES(?,?,?,?,?,?,?)`, origin, j.AssetID, j.VersionID, in.Producer, in.IdempotencyKey, string(in.Manifest), now); err != nil {
		return nil, err
	}
	if err = replaceSearchDocument(tx, searchDocument{EntryType: "library", EntryID: j.EntryID, LibraryID: library.ID, Kind: kind, UpdatedAt: now, Title: title, Filename: filepath.Base(target), Path: relative, Tags: strings.Join(in.Tags, " "), Collection: in.Collection, License: in.LicenseName, Author: in.Author}); err != nil {
		return nil, err
	}
	if hook != nil {
		if err = hook(tx, j.EntryID, ref); err != nil {
			return nil, err
		}
	}
	receipt = &mediaIngestReceipt{Schema: "himind.media-ingest-receipt.v1", JobID: j.ID, State: "catalog_committed", Ref: ref, EntryID: j.EntryID, Path: target, RelativePath: relative, Bytes: info.Size(), OriginID: origin, CreatedAt: now}
	eventData, _ := json.Marshal(map[string]any{"schema": "himind.media-event.v1", "type": "asset.ingested", "ref": ref, "entry_id": j.EntryID, "origin_id": origin, "relative_path": relative, "title": title, "kind": kind, "bytes": info.Size(), "metadata": metadata, "license_name": in.LicenseName, "license_url": in.LicenseURL, "author": in.Author, "producer": in.Producer, "occurrence_key": in.IdempotencyKey, "created_at": now})
	result, err = tx.Exec(`INSERT INTO media_events(event_id,library_id,payload_json,created_at) VALUES(?,?,?,?)`, j.ID, library.ID, string(eventData), now)
	if err != nil {
		return nil, err
	}
	receipt.Revision, _ = result.LastInsertId()
	if _, err = tx.Exec(`UPDATE media_catalog SET revision=? WHERE singleton=1`, receipt.Revision); err != nil {
		return nil, err
	}
	data, _ := json.Marshal(receipt)
	if _, err = tx.Exec(`UPDATE media_ingests SET state='catalog_committed',receipt_json=?,error='',updated_at=? WHERE id=?`, string(data), now, j.ID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	// A portable failure must never turn a committed file into a failed generation.
	_ = flushMediaEvents(db)
	j, _ = loadMediaIngest(db, j.ID)
	if j != nil && j.Receipt != nil {
		return j.Receipt, nil
	}
	return receipt, nil
}

func ingestMediaFile(ctx context.Context, db *sql.DB, in mediaIngestInput, hook ingestCommitHook) (*mediaIngestReceipt, error) {
	j, err := reserveMediaIngest(db, in)
	if err != nil {
		return nil, err
	}
	return executeMediaIngest(ctx, db, j, hook)
}

func flushMediaEvents(db *sql.DB) error {
	rows, err := db.Query(`SELECT revision,event_id,library_id,payload_json FROM media_events WHERE delivered=0 ORDER BY revision`)
	if err != nil {
		return err
	}
	type event struct {
		revision             int64
		id, library, payload string
	}
	var pending []event
	for rows.Next() {
		var e event
		if err = rows.Scan(&e.revision, &e.id, &e.library, &e.payload); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, e := range pending {
		library, err := getLibraryWithDB(db, e.library)
		if err != nil {
			return err
		}
		path := filepath.Join(library.RootURI, ".himind-media", "catalog", "platform-events", e.id+".json")
		if err = publishAcquisitionEvent(path, e.payload); err != nil {
			return err
		}
		if _, err = db.Exec(`UPDATE media_events SET delivered=1 WHERE event_id=?`, e.id); err != nil {
			return err
		}
	}
	_, err = db.Exec(`UPDATE media_catalog SET portable_revision=COALESCE((SELECT MIN(revision)-1 FROM media_events WHERE delivered=0),revision) WHERE singleton=1`)
	if err != nil {
		return err
	}
	_, err = db.Exec(`UPDATE media_ingests SET state='portable_ready',receipt_json=json_set(receipt_json,'$.state','portable_ready','$.portable_revision',(SELECT portable_revision FROM media_catalog WHERE singleton=1)) WHERE receipt_json!='{}' AND id IN (SELECT event_id FROM media_events WHERE delivered=1)`)
	return err
}

func startMediaIngest(in mediaIngestInput) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	j, err := reserveMediaIngest(db, in)
	if err != nil {
		return nil, err
	}
	if j.Receipt == nil && j.State != "canceled" {
		if err = startMediaIngestWorker(j.ID); err != nil {
			return nil, err
		}
	}
	return j, nil
}

func mediaIngestOperation(action, id string) (any, error) {
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	j, err := loadMediaIngest(db, id)
	if err != nil {
		return nil, err
	}
	switch action {
	case "cancel":
		if j.Receipt != nil {
			return nil, fmt.Errorf("ALREADY_COMMITTED: 正式素材不能通过取消入库删除")
		}
		_, err = db.Exec(`UPDATE media_ingests SET state='canceled',updated_at=? WHERE id=? AND receipt_json='{}'`, nowRFC3339(), id)
	case "retry":
		if j.State == "canceled" {
			return nil, fmt.Errorf("已取消任务不能重试")
		}
		if j.Receipt != nil {
			_ = flushMediaEvents(db)
		} else {
			err = startMediaIngestWorker(id)
		}
	}
	if err != nil {
		return nil, err
	}
	return loadMediaIngest(db, id)
}

func runMediaIngestWorker(id string) error {
	db, err := openLibraryDB()
	if err != nil {
		return err
	}
	defer db.Close()
	j, err := loadMediaIngest(db, id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				var state string
				if db.QueryRow(`SELECT state FROM media_ingests WHERE id=?`, id).Scan(&state) == nil && state == "canceled" {
					cancel()
					return
				}
			}
		}
	}()
	_, err = executeMediaIngest(ctx, db, j, nil)
	return err
}
