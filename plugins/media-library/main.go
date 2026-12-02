package main

// 媒体资源库插件。
//
// 它只做四件事：把已配置的免费素材来源列出来、按关键词跨来源检索、把选中的
// 素材落到工作区并留下来源与许可记录、给本机已有媒体建索引并按名检索。
//
// 边界：不依赖 HiMind 工作台；在线来源凭据只通过 Agent 的按次 Broker 获取，
// 长期密钥不写入插件私有目录。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MrBaoquan/himind-extensions/sdk/jsonrpc"
)

const (
	dataNamespace   = "com.himind.media-library"
	indexFileName   = "library-index.json"
	defaultDestDir  = "media"
	maxIndexFiles   = 20000
	minDownloadSize = 1 << 10
	maxDownloadSize = 64 << 20
	maxDownloadCap  = 512 << 20
	searchTimeout   = 25 * time.Second
	downloadTimeout = 5 * time.Minute
)

var downloadClient = &http.Client{Timeout: downloadTimeout}

// mediaExtensions 是会被索引的媒体扩展名，用于把文件归到图片 / 视频 / 音频三类。
var mediaExtensions = map[string]string{
	".png": "image", ".jpg": "image", ".jpeg": "image", ".webp": "image",
	".gif": "image", ".bmp": "image", ".avif": "image", ".svg": "image",
	".mp4": "video", ".mov": "video", ".mkv": "video", ".webm": "video",
	".avi": "video", ".m4v": "video",
	".mp3": "audio", ".wav": "audio", ".flac": "audio", ".m4a": "audio",
	".aac": "audio", ".ogg": "audio", ".opus": "audio",
}

type providerStatus struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Kinds        []string `json:"kinds"`
	CredentialID string   `json:"credential_id,omitempty"`
	Configured   bool     `json:"configured"`
	State        string   `json:"state"`
	Requirement  string   `json:"requirement"`
	Error        string   `json:"error,omitempty"`
}

type searchInput struct {
	Query              string   `json:"query"`
	Kinds              []string `json:"kinds"`
	Providers          []string `json:"providers"`
	PerSource          int      `json:"per_source"`
	Page               int      `json:"page"`
	Orientation        string   `json:"orientation"`
	MinWidth           int      `json:"min_width"`
	MinDurationSeconds float64  `json:"min_duration_seconds"`
	AudioType          string   `json:"audio_type"`
}

type providerOutcome struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Status string      `json:"status"`
	Error  string      `json:"error,omitempty"`
	Items  []assetItem `json:"items"`
}

type fetchItem struct {
	Provider    string `json:"provider"`
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	License     string `json:"license"`
	SourceURL   string `json:"source_url"`
	DownloadURL string `json:"download_url"`
	Filename    string `json:"filename"`
}

type fetchInput struct {
	WorkspaceRoot string      `json:"workspace_root"`
	DestDir       string      `json:"dest_dir"`
	Items         []fetchItem `json:"items"`
	MaxBytes      int64       `json:"max_bytes"`
	Overwrite     bool        `json:"overwrite"`
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--analysis-worker" {
		if err := runMediaAnalysisWorker(os.Args[2]); err != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--backup-worker" {
		if err := runMediaBackupWorker(os.Args[2]); err != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--transfer-worker" {
		if _, err := mediaTransferOperation("copy", mediaTransferInput{JobID: os.Args[2]}); err != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--ingest-worker" {
		if err := runMediaIngestWorker(os.Args[2]); err != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--acquisition-worker" {
		if err := runAcquisitionWorker(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "采集任务已停止，请查看任务状态")
			os.Exit(1)
		}
		return
	}
	if err := jsonrpc.Serve(os.Stdin, os.Stdout, handle); err != nil {
		fmt.Fprintln(os.Stderr, "媒体资源库插件已停止:", err)
	}
}

// legacyCapabilityIDs 是 ADR 0119 改名对照表；旧 ID 只在本进程内转发，不再写进清单。
var legacyCapabilityIDs = map[string]string{
	"media-library.asset.ai_cache.get":   "media-library.asset.ai-cache.get",
	"media-library.asset.ai_cache.set":   "media-library.asset.ai-cache.set",
	"media-library.asset.user_state":     "media-library.asset.user-state",
	"media-library.library.items":        "media-library.holdings.items",
	"media-library.library.item.remove":  "media-library.holdings.item.remove",
	"media-library.library.item.restore": "media-library.holdings.item.restore",
	"media-library.library.trash.list":   "media-library.holdings.trash.list",
	"media-library.library.rescan":       "media-library.holdings.rescan",
	"media-library.library.sync":         "media-library.holdings.sync",
}

func legacyCapabilityID(id string) string {
	if mapped, ok := legacyCapabilityIDs[id]; ok {
		return mapped
	}
	return id
}

func handle(request jsonrpc.Request) (any, *jsonrpc.Error) {
	// ADR 0119 改名前的旧 ID 仍接受，避免已打开的旧界面或既有工作流直接报未知能力。
	request.Method = legacyCapabilityID(request.Method)
	switch request.Method {
	case "media-library.conversation.context":
		return libraryConversationContext(request)
	case "media-library.maintenance.list":
		return rpcResult(mediaMaintenanceJobs())
	case "media-library.segment.record", "media-library.segment.search":
		var in mediaSegmentInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(mediaSegmentOperation(strings.HasSuffix(request.Method, ".record"), in))
	case "media-library.analysis.start", "media-library.analysis.status", "media-library.analysis.coverage", "media-library.analysis.library.start", "media-library.analysis.retry":
		var in mediaAnalysisInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		if strings.HasSuffix(request.Method, ".library.start") {
			return rpcResult(startLibraryAnalysis(in))
		}
		if strings.HasSuffix(request.Method, ".retry") {
			return rpcResult(retryMediaAnalysis(in.JobID))
		}
		if strings.HasSuffix(request.Method, ".start") {
			return rpcResult(startMediaAnalysis(in))
		}
		if strings.HasSuffix(request.Method, ".coverage") {
			return rpcResult(mediaAnalysisCoverage(in.LibraryID))
		}
		return rpcResult(mediaAnalysisStatus(in.JobID))
	case "media-library.backup.status", "media-library.backup.retry":
		var in struct {
			JobID string `json:"job_id"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(mediaBackupJobStatus(in.JobID, strings.HasSuffix(request.Method, ".retry")))
	case "media-library.transfer.plan", "media-library.transfer.copy", "media-library.transfer.status", "media-library.transfer.switch", "media-library.transfer.rollback":
		var in mediaTransferInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		action := strings.TrimPrefix(request.Method, "media-library.transfer.")
		if action == "plan" {
			return rpcResult(planMediaTransfer(in))
		}
		if action == "copy" {
			return rpcResult(startMediaTransferCopy(in))
		}
		return rpcResult(mediaTransferOperation(action, in))
	case "media-library.backup.plan", "media-library.backup.create", "media-library.backup.verify", "media-library.backup.restore":
		var in mediaBackupInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		switch strings.TrimPrefix(request.Method, "media-library.backup.") {
		case "plan":
			return rpcResult(mediaBackupPlan(in))
		default:
			return rpcResult(startMediaBackupJob(strings.TrimPrefix(request.Method, "media-library.backup."), in))
		}
	case "media-library.asset.materialize":
		var in materializeInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(materializeMediaAsset(in))
	case "media-library.asset.usage.record":
		var in assetUseInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(recordMediaAssetUse(in))
	case "media-library.asset.verify":
		var in assetAccessInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(verifyMediaAsset(in))
	case "media-library.contract.describe":
		return map[string]any{"schema": "himind.media-contract.v1", "asset_ref": "himind.media-asset-ref.v1", "storage_layout": "readable-batch-v1", "single_writer": true, "materialize_mode": "copy", "online_fetch_unchanged": true, "manifest_authentication": "caller_asserted", "semantic_search": false, "search": "exact_revision_bound_keyset", "segments": "versioned_text_and_representative_point_bbox", "analysis": "local_probe_optional_720p_proxy", "backup": "formal_catalog_originals_attachments", "backup_exclusions": []string{"proxy_payloads", "editable_workbench_projects", "credentials", "active_jobs"}, "restore": "detached_read_only_catalog", "transfer": "local_copy_verify_switch_rollback_keep_source", "transfer_resume": "verified_files_reused; changed_catalog_requires_new_plan"}, nil
	case "media-library.asset.get", "media-library.asset.resolve":
		var in assetAccessInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		if request.Method == "media-library.asset.get" {
			return rpcResult(getMediaAsset(in))
		}
		return rpcResult(resolveMediaAsset(in))
	case "media-library.ingest.start":
		var in mediaIngestInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(startMediaIngest(in))
	case "media-library.ingest.status", "media-library.ingest.retry", "media-library.ingest.cancel":
		var in struct {
			JobID string `json:"job_id"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(mediaIngestOperation(strings.TrimPrefix(request.Method, "media-library.ingest."), in.JobID))
	case "media-library.image.open", "media-library.image.get", "media-library.image.apply", "media-library.image.preview", "media-library.image.adopt", "media-library.image.generate":
		var in imageEditInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		switch request.Method {
		case "media-library.image.open":
			return rpcResult(openImageEditor(in))
		case "media-library.image.get":
			return rpcResult(getImageEditor(in))
		case "media-library.image.apply":
			return rpcResult(applyImageEditor(in))
		case "media-library.image.preview":
			return rpcResult(previewImageEditor(in))
		case "media-library.image.adopt":
			return rpcResult(adoptImageEditor(in))
		default:
			return rpcResult(generateImageEditor(in))
		}
	case "media-library.generation.catalog":
		return rpcResult(generationCatalog())
	case "media-library.generation.list":
		return rpcResult(generationList())
	case "media-library.generation.voices":
		return rpcResult(generationVoices())
	case "media-library.generation.prepare", "media-library.generation.submit", "media-library.generation.get", "media-library.generation.cancel", "media-library.generation.adopt", "media-library.generation.preview", "media-library.generation.reference", "media-library.asset.lineage":
		var in generationInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		switch request.Method {
		case "media-library.generation.prepare":
			return rpcResult(prepareGeneration(in))
		case "media-library.generation.submit":
			return rpcResult(submitGeneration(in))
		case "media-library.generation.get":
			return rpcResult(getGeneration(in))
		case "media-library.generation.cancel":
			return rpcResult(cancelGeneration(in))
		case "media-library.generation.adopt":
			return rpcResult(adoptGeneration(in))
		case "media-library.generation.preview":
			return rpcResult(generationPreview(in))
		case "media-library.generation.reference":
			return rpcResult(generationReferencePreview(in))
		default:
			return rpcResult(generationLineage(in))
		}
	case "media-library.remote.preview":
		var in remotePreviewInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(remotePreview(in))
	case "media-library.remote.preview.cancel":
		var in struct {
			RequestID string `json:"request_id"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(cancelRemotePreview(in.RequestID))
	case "media-library.audio.start":
		var in audioStartInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(startAudio(in))
	case "media-library.music.discover":
		var in discoveryInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(discoverMusic(in))
	case "media-library.discovery.providers":
		return discoveryProviders(), nil
	case "media-library.comments.list", "media-library.comments.snapshot.get", "media-library.comments.snapshot.save":
		var in commentInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		if request.Method == "media-library.comments.list" {
			return rpcResult(listComments(in))
		}
		return rpcResult(commentSnapshot(in, request.Method == "media-library.comments.snapshot.save"))
	case "media-library.legacy.import":
		var in struct {
			Items []legacyDownload `json:"items"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(importLegacyDownloads(in.Items))
	case "media-library.legacy.list":
		return rpcResult(listLegacyDownloads())
	case "media-library.discovery.search":
		var in discoveryInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(searchDiscovery(in))
	case "media-library.discovery.cancel":
		var in struct {
			RequestID string `json:"request_id"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(cancelDiscovery(in.RequestID))
	case "media-library.ui.geometry.record", "media-library.ui.geometry.get":
		return rpcResult(uiGeometry(request.Params, request.Method == "media-library.ui.geometry.record"))
	case "media-library.holdings.provenance":
		var in struct {
			ItemID string `json:"item_id"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(acquisitionProvenance(in.ItemID))
	case "media-library.catalog.inspect":
		var in struct {
			LibraryID string `json:"library_id"`
			Limit     int    `json:"limit"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(inspectLibraryCatalog(in.LibraryID, in.Limit))
	case "media-library.acquisition.start":
		var in acquisitionStartInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(startAcquisition(in))
	case "media-library.acquisition.status", "media-library.acquisition.list", "media-library.acquisition.cancel", "media-library.acquisition.retry", "media-library.acquisition.remove", "media-library.acquisition.log":
		var in struct {
			JobID             string `json:"job_id"`
			Limit             int    `json:"limit"`
			UseCurrentAccount bool   `json:"use_current_account"`
		}
		if len(request.Params) > 0 {
			if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
				return nil, rpcError
			}
		}
		return rpcResult(acquisitionOperation(strings.TrimPrefix(request.Method, "media-library.acquisition."), in.JobID, in.Limit, in.UseCurrentAccount))
	case "media-library.bookmark.save":
		var in remoteResource
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(request.Params, &fields); err != nil {
			return nil, jsonrpc.InvalidParams("收藏参数无效")
		}
		_, noteProvided := fields["note"]
		_, tagsProvided := fields["tags"]
		return rpcResult(saveBookmarkFields(in, noteProvided, tagsProvided))
	case "media-library.bookmark.list":
		var in struct {
			Query string `json:"query"`
		}
		if len(request.Params) > 0 {
			if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
				return nil, rpcError
			}
		}
		return rpcResult(listBookmarks(in.Query))
	case "media-library.bookmark.remove":
		var in struct {
			RemoteID string `json:"remote_id"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(removeBookmark(in.RemoteID))
	case "media-library.download.status", "media-library.download.install", "media-library.remote.resolve", "media-library.account.status", "media-library.account.connect", "media-library.account.disconnect":
		if len(request.Params) == 0 {
			request.Params = json.RawMessage(`{}`)
		}
		return rpcResult(downloadCapability(request))
	case "media-library.provider.list":
		// 无参数调用也要能用：模型或视图可能不带 params 直接问有哪些来源。
		if len(request.Params) > 0 {
			var in struct{}
			if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
				return nil, rpcError
			}
		}
		return rpcResult(listProviders())
	case "media-library.search":
		var in searchInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(search(in))
	case "media-library.asset.fetch":
		var in fetchInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(fetchAssets(in))
	case "media-library.index.create":
		var in struct {
			Roots    []string `json:"roots"`
			MaxFiles int      `json:"max_files"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(indexLibrary(in.Roots, in.MaxFiles))
	case "media-library.index.search":
		var in struct {
			Query string   `json:"query"`
			Kinds []string `json:"kinds"`
			Limit int      `json:"limit"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(searchLibrary(in.Query, in.Kinds, in.Limit))
	case "media-library.repository.create":
		var in createLibraryInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(createLibrary(in))
	case "media-library.repository.list":
		return rpcResult(listLibraries())
	case "media-library.holdings.items":
		var in libraryItemsInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(listLibraryItems(in))
	case "media-library.holdings.item.remove":
		var in libraryItemIDsInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(removeLibraryItems(in))
	case "media-library.holdings.item.restore":
		var in libraryItemIDsInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(restoreLibraryItems(in))
	case "media-library.holdings.trash.list":
		var in libraryTrashInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(listLibraryTrash(in))
	case "media-library.holdings.rescan":
		var in libraryRescanInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(rescanLibrary(in))
	case "media-library.holdings.sync":
		var in librarySyncInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(librarySync(in))
	case "media-library.organize.plan":
		var in organizePlanInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(planOrganize(in))
	case "media-library.organize.apply":
		var in organizeApplyInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(applyOrganize(in))
	case "media-library.organize.review.list":
		var in organizeReviewListInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(listOrganizeReview(in))
	case "media-library.organize.review.decide":
		var in organizeReviewDecideInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(decideOrganizeReview(in))
	case "media-library.organize.runs.list":
		var in organizeRunsInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(listOrganizeRuns(in))
	case "media-library.repository.update":
		var in updateLibraryInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(updateLibrary(in))
	case "media-library.repository.remove":
		var in removeLibraryInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(removeLibrary(in))
	case "media-library.source.add":
		var in struct {
			Path         string `json:"path"`
			DisplayName  string `json:"display_name"`
			MetadataMode string `json:"metadata_mode"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(addSourceRoot(in.Path, in.DisplayName, in.MetadataMode))
	case "media-library.source.update":
		var in updateSourceInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(updateSourceRoot(in))
	case "media-library.source.remove":
		var in removeSourceInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(removeSourceRoot(in))
	case "media-library.source.scan.batch":
		var in sourceScanInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(scanSourceBatch(in))
	case "media-library.music.recommend":
		var in musicRecommendInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(recommendMusic(in))
	case "media-library.asset.search":
		var in resourceSearchInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(searchResources(in))
	case "media-library.runtime.status":
		return rpcResult(runtimeStatus())
	case "media-library.asset.enrich":
		var in enrichInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(enrichAssets(in))
	case "media-library.asset.detail":
		var in assetDetailInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(assetDetail(in))
	case "media-library.asset.thumbnail":
		var in assetThumbnailInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(assetThumbnails(in))
	case "media-library.asset.facets":
		var in assetFacetInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(assetFacets(in))
	case "media-library.asset.user-state":
		var in userStateInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(getAssetUserState(in))
	case "media-library.audio.waveform":
		var in userStateInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(audioWaveform(in))
	case "media-library.asset.tags.set":
		var in tagsInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(setAssetTags(in))
	case "media-library.asset.rating.set":
		var in ratingInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(setAssetRating(in))
	case "media-library.asset.note.set":
		var in noteInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(setAssetNote(in))
	case "media-library.asset.ai-cache.get":
		var in aiCacheGetInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(getAITagCache(in))
	case "media-library.asset.ai-cache.set":
		var in aiCacheSetInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(setAITagCache(in))
	case "media-library.ai.budget":
		var in aiBudgetInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(aiBudgetSummary(in))
	case "media-library.ai.job.get":
		var in struct {
			SelectionID string `json:"selection_id"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(getAIJobRef(in))
	case "media-library.ai.job.set":
		var in aiJobRefInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(setAIJobRef(in))
	case "media-library.ai.job.clear":
		var in struct {
			SelectionID string `json:"selection_id"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(clearAIJobRef(in))
	case "media-library.ai.job.list":
		return rpcResult(listAIJobRefs())
	case "media-library.selection.create":
		var in selectionCreateInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(createSelection(in))
	case "media-library.selection.list":
		return rpcResult(listSelections())
	case "media-library.selection.summary":
		return rpcResult(listCuratedSelections())
	case "media-library.asset.reveal":
		var in revealInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(revealPath(in))
	case "media-library.selection.detail":
		var in struct {
			SelectionID string `json:"selection_id"`
		}
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(getSelectionDetail(in.SelectionID))
	case "media-library.selection.auto":
		var in selectionAutoInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(autoSelect(in))
	case "media-library.selection.decide":
		var in selectionDecisionInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(decideSelection(in))
	case "media-library.selection.decide.batch":
		var in selectionDecideBatchInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(decideSelectionBatch(in))
	case "media-library.selection.promote":
		var in selectionPromoteInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(promoteSelection(in))
	case "media-library.asset.adopt":
		var in adoptInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(adoptAssets(in))
	case "media-library.source.list":
		return rpcResult(listSourceRoots())
	case "media-library.asset.preview":
		var in previewInput
		if rpcError := jsonrpc.DecodeParams(request, &in); rpcError != nil {
			return nil, rpcError
		}
		return rpcResult(previewAsset(in))
	default:
		return nil, &jsonrpc.Error{Code: -32602, Message: "不支持的媒体资源库能力"}
	}
}

func rpcResult(result any, err error) (any, *jsonrpc.Error) {
	if err != nil {
		return nil, &jsonrpc.Error{Code: -32000, Message: err.Error()}
	}
	return result, nil
}

// ---------------------------------------------------------------------------
// provider.list
// ---------------------------------------------------------------------------

func listProviders() (any, error) {
	providers := providerRegistry()
	items := make([]providerStatus, 0, len(providers))
	for _, item := range providers {
		status := providerStatus{
			ID:           item.ID(),
			Name:         item.Name(),
			Kinds:        item.Kinds(),
			CredentialID: item.CredentialID(),
			Requirement:  item.Requirement(),
		}
		if item.CredentialID() == "" {
			status.Configured = item.ID() != "fake" || strings.TrimSpace(os.Getenv("HIMIND_MEDIA_LIBRARY_FAKE")) == "1"
			if status.Configured {
				status.State = "configured"
			} else {
				status.State = "unconfigured"
				status.Error = "设置 HIMIND_MEDIA_LIBRARY_FAKE=1 后可用于离线联调"
			}
			items = append(items, status)
			continue
		}
		_, err := acquireCredential(item.CredentialID(), "media-library.provider.list")
		status.State, status.Error = credentialState(err)
		status.Configured = err == nil
		items = append(items, status)
	}
	return map[string]any{"providers": items}, nil
}

// ---------------------------------------------------------------------------
// search
// ---------------------------------------------------------------------------

func search(in searchInput) (any, error) {
	query := cleanText(in.Query)
	if query == "" {
		return nil, fmt.Errorf("请先给出检索关键词")
	}
	if in.AudioType != "" && in.AudioType != "music" && in.AudioType != "sfx" {
		return nil, fmt.Errorf("audio_type 必须是 music 或 sfx")
	}
	for _, kind := range in.Kinds {
		if kind != "image" && kind != "video" && kind != "audio" {
			return nil, fmt.Errorf("不支持的素材类型: %s", kind)
		}
	}
	requested := map[string]bool{}
	for _, id := range in.Providers {
		requested[strings.TrimSpace(id)] = true
	}
	selected := []mediaProvider{}
	for _, item := range providerRegistry() {
		if len(requested) > 0 && !requested[item.ID()] {
			continue
		}
		if !providerSupports(item, in.Kinds) {
			continue
		}
		selected = append(selected, item)
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("没有匹配的素材来源，请检查来源筛选或类型筛选")
	}

	ctx, cancel := context.WithTimeout(context.Background(), searchTimeout)
	defer cancel()

	outcomes := make([]providerOutcome, len(selected))
	var wait sync.WaitGroup
	for index, item := range selected {
		wait.Add(1)
		go func(slot int, provider mediaProvider) {
			defer wait.Done()
			outcome := providerOutcome{ID: provider.ID(), Name: provider.Name(), Items: []assetItem{}}
			var credential map[string]string
			if provider.CredentialID() == "" {
				if provider.ID() == "fake" && strings.TrimSpace(os.Getenv("HIMIND_MEDIA_LIBRARY_FAKE")) != "1" {
					outcome.Status = "skipped"
					outcome.Error = "离线样例来源未启用"
					outcomes[slot] = outcome
					return
				}
			} else {
				acquired, credentialErr := acquireCredential(provider.CredentialID(), "media-library.search")
				if credentialErr != nil {
					state, message := credentialState(credentialErr)
					outcome.Status = "failed"
					if state == "unconfigured" || state == "session_expired" {
						outcome.Status = "skipped"
					}
					outcome.Error = message
					outcomes[slot] = outcome
					return
				}
				credential = acquired
			}
			found, err := provider.Search(ctx, credential, searchQuery{
				Text:        query,
				Kinds:       in.Kinds,
				PerSource:   in.PerSource,
				Page:        in.Page,
				Orientation: in.Orientation,
				MinWidth:    in.MinWidth,
				MinDuration: in.MinDurationSeconds,
				AudioType:   in.AudioType,
			})
			if err != nil {
				outcome.Status = "failed"
				outcome.Error = err.Error()
				outcomes[slot] = outcome
				return
			}
			outcome.Status = "ok"
			outcome.Items = found
			outcomes[slot] = outcome
		}(index, item)
	}
	wait.Wait()

	// 单个来源失败不影响整体结果：每个来源各自带状态返回，模型和视图都能看懂。
	items := []assetItem{}
	failures := []string{}
	for _, outcome := range outcomes {
		items = append(items, outcome.Items...)
		if outcome.Status == "failed" {
			failures = append(failures, outcome.Name+"："+outcome.Error)
		}
	}
	result := map[string]any{
		"query":     query,
		"providers": outcomes,
		"items":     items,
		"total":     len(items),
	}
	if len(failures) > 0 {
		result["warnings"] = failures
	}
	return result, nil
}

// ---------------------------------------------------------------------------
// asset.fetch
// ---------------------------------------------------------------------------

func fetchAssets(in fetchInput) (any, error) {
	if len(in.Items) == 0 {
		return nil, fmt.Errorf("请先选择要取用的素材")
	}
	workspace, err := resolveWorkspace(in.WorkspaceRoot)
	if err != nil {
		return nil, err
	}
	destDir := strings.TrimSpace(in.DestDir)
	if destDir == "" {
		destDir = defaultDestDir
	}
	if filepath.IsAbs(destDir) || strings.Contains(destDir, "..") {
		return nil, fmt.Errorf("落盘目录必须是工作区内的相对路径")
	}
	destRoot, err := resolveWithin(workspace, filepath.Join(workspace, destDir))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return nil, fmt.Errorf("创建落盘目录失败: %w", err)
	}
	limit := in.MaxBytes
	if limit <= 0 {
		limit = maxDownloadSize
	}
	if limit > maxDownloadCap {
		limit = maxDownloadCap
	}

	saved := []map[string]any{}
	skipped := []map[string]any{}
	failed := []map[string]any{}
	for _, item := range in.Items {
		record, err := fetchOne(destRoot, item, limit, in.Overwrite)
		if err != nil {
			failed = append(failed, map[string]any{"id": item.ID, "provider": item.Provider, "error": err.Error()})
			continue
		}
		if record["skipped"] == true {
			skipped = append(skipped, record)
			continue
		}
		saved = append(saved, record)
	}
	return map[string]any{
		"dest_dir": destRoot,
		"saved":    saved,
		"skipped":  skipped,
		"failed":   failed,
	}, nil
}

func fetchOne(destRoot string, item fetchItem, limit int64, overwrite bool) (map[string]any, error) {
	target, err := url.Parse(strings.TrimSpace(item.DownloadURL))
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") {
		return nil, fmt.Errorf("下载地址必须是 http 或 https")
	}
	filename := safeFilename(item.Filename)
	if filename == "" {
		filename = safeFilename(filepath.Base(target.Path))
	}
	if filename == "" {
		filename = fmt.Sprintf("%s-%s", firstNonEmpty(item.Provider, "asset"), firstNonEmpty(item.ID, "item"))
	}
	if ext := filepath.Ext(filename); ext == "" {
		filename += extensionForKind(item.Kind)
	}
	destination, err := resolveWithin(destRoot, filepath.Join(destRoot, filename))
	if err != nil {
		return nil, err
	}

	request, err := http.NewRequest(http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	response, err := downloadClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("下载失败，来源返回 HTTP %d", response.StatusCode)
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(payload)) > limit {
		return nil, fmt.Errorf("素材超过单文件上限 %d 字节，请调大 max_bytes 或改用更小的版本", limit)
	}
	if int64(len(payload)) < minDownloadSize {
		return nil, fmt.Errorf("下载内容过小，可能是来源返回了错误页")
	}
	digest := sha256.Sum256(payload)
	sha := hex.EncodeToString(digest[:])

	if existing, err := os.ReadFile(destination); err == nil {
		total := sha256.Sum256(existing)
		if hex.EncodeToString(total[:]) == sha && !overwrite {
			return map[string]any{"path": destination, "sha256": sha, "bytes": len(payload), "skipped": true}, nil
		}
	}
	if err := os.WriteFile(destination, payload, 0o644); err != nil {
		return nil, fmt.Errorf("写入失败: %w", err)
	}
	sidecar := destination + ".source.json"
	record := map[string]any{
		"path":         destination,
		"sha256":       sha,
		"bytes":        len(payload),
		"provider":     item.Provider,
		"provider_id":  item.ID,
		"kind":         item.Kind,
		"title":        item.Title,
		"author":       item.Author,
		"license":      item.License,
		"source_url":   item.SourceURL,
		"download_url": target.String(),
		"fetched_at":   time.Now().UTC().Format(time.RFC3339),
	}
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(sidecar, append(encoded, '\n'), 0o644); err != nil {
		return nil, fmt.Errorf("写入来源记录失败: %w", err)
	}
	record["sidecar"] = sidecar
	return record, nil
}

// ---------------------------------------------------------------------------
// library.index / library.search
// ---------------------------------------------------------------------------

type libraryEntry struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Extension  string `json:"extension"`
	Bytes      int64  `json:"bytes"`
	ModifiedAt string `json:"modified_at"`
}

type libraryIndex struct {
	GeneratedAt string         `json:"generated_at"`
	Roots       []string       `json:"roots"`
	Entries     []libraryEntry `json:"entries"`
	Truncated   bool           `json:"truncated"`
}

func indexLibrary(roots []string, maxFiles int) (any, error) {
	cleaned := []string{}
	for _, root := range roots {
		value := strings.TrimSpace(root)
		if value == "" {
			continue
		}
		absolute, err := filepath.Abs(value)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(absolute)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("目录不可用: %s", value)
		}
		cleaned = append(cleaned, absolute)
	}
	if len(cleaned) == 0 {
		return nil, fmt.Errorf("请给出至少一个要索引的目录")
	}
	if maxFiles <= 0 {
		maxFiles = maxIndexFiles
	}
	entries := []libraryEntry{}
	truncated := false
	for _, root := range cleaned {
		if truncated {
			break
		}
		walkErr := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if entry.IsDir() {
				name := entry.Name()
				if name == ".git" || name == "node_modules" || name == ".himind" {
					return filepath.SkipDir
				}
				return nil
			}
			kind, ok := mediaExtensions[strings.ToLower(filepath.Ext(path))]
			if !ok {
				return nil
			}
			if len(entries) >= maxFiles {
				truncated = true
				return filepath.SkipAll
			}
			info, err := entry.Info()
			if err != nil {
				return nil
			}
			entries = append(entries, libraryEntry{
				Path:       path,
				Name:       entry.Name(),
				Kind:       kind,
				Extension:  strings.ToLower(filepath.Ext(path)),
				Bytes:      info.Size(),
				ModifiedAt: info.ModTime().UTC().Format(time.RFC3339),
			})
			return nil
		})
		if walkErr != nil {
			return nil, walkErr
		}
	}
	sort.SliceStable(entries, func(left, right int) bool { return entries[left].Path < entries[right].Path })
	index := libraryIndex{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Roots:       cleaned,
		Entries:     entries,
		Truncated:   truncated,
	}
	path, err := writeLibraryIndex(index)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{"image": 0, "video": 0, "audio": 0}
	for _, entry := range entries {
		counts[entry.Kind]++
	}
	return map[string]any{
		"index_path":   path,
		"roots":        cleaned,
		"total":        len(entries),
		"counts":       counts,
		"truncated":    truncated,
		"generated_at": index.GeneratedAt,
	}, nil
}

func searchLibrary(query string, kinds []string, limit int) (any, error) {
	index, err := readLibraryIndex()
	if err != nil {
		return nil, err
	}
	if index == nil {
		return map[string]any{
			"indexed": false,
			"items":   []libraryEntry{},
			"message": "还没有本机媒体索引，先调用 media-library.index.create 指定要索引的目录。",
		}, nil
	}
	if limit <= 0 {
		limit = 60
	}
	needle := strings.ToLower(cleanText(query))
	items := []libraryEntry{}
	for _, entry := range index.Entries {
		if len(kinds) > 0 && !kindRequested(kinds, entry.Kind) {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(entry.Name), needle) {
			continue
		}
		items = append(items, entry)
	}
	sort.SliceStable(items, func(left, right int) bool { return items[left].ModifiedAt > items[right].ModifiedAt })
	total := len(items)
	if total > limit {
		items = items[:limit]
	}
	return map[string]any{
		"indexed":      true,
		"generated_at": index.GeneratedAt,
		"roots":        index.Roots,
		"total":        total,
		"items":        items,
	}, nil
}

func writeLibraryIndex(index libraryIndex) (string, error) {
	root, err := pluginDataRoot()
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, indexFileName)
	encoded, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil {
		return "", fmt.Errorf("写入索引失败: %w", err)
	}
	return path, nil
}

func readLibraryIndex() (*libraryIndex, error) {
	root, err := pluginDataRoot()
	if err != nil {
		return nil, err
	}
	payload, err := os.ReadFile(filepath.Join(root, indexFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var index libraryIndex
	if err := json.Unmarshal(payload, &index); err != nil {
		return nil, fmt.Errorf("本机媒体索引无法读取，请重新建立: %w", err)
	}
	return &index, nil
}

// ---------------------------------------------------------------------------
// 路径与文件工具
// ---------------------------------------------------------------------------

func pluginDataRoot() (string, error) {
	if value := strings.TrimSpace(os.Getenv("HIMIND_PLUGIN_DATA_ROOT")); value != "" {
		if err := os.MkdirAll(value, 0o755); err != nil {
			return "", err
		}
		return value, nil
	}
	// 视图或命令行单独运行插件时没有宿主注入，退回用户缓存目录，仍然只属于本插件。
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	fallback := filepath.Join(base, "himind-plugin-data", dataNamespace)
	if err := os.MkdirAll(fallback, 0o755); err != nil {
		return "", err
	}
	return fallback, nil
}

func resolveWorkspace(root string) (string, error) {
	value := strings.TrimSpace(root)
	if value == "" {
		return "", fmt.Errorf("请先指定工作区目录")
	}
	absolute, err := filepath.Abs(value)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("工作区目录不可用: %s", value)
	}
	return absolute, nil
}

func resolveWithin(root string, candidate string) (string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	target, err := filepath.Abs(candidate)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(rootAbs, target)
	if err != nil {
		return "", err
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) || filepath.IsAbs(relative) {
		return "", fmt.Errorf("目标路径越出允许范围")
	}
	return target, nil
}

func safeFilename(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = strings.ReplaceAll(value, "\\", "/")
	value = filepath.Base(value)
	replaced := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r == '-' || r == '_' || r == '.' || r == ' ':
			return r
		case r > 127:
			return r
		default:
			return '-'

		}
	}, value)
	replaced = strings.Trim(replaced, " .")
	if replaced == "" || replaced == "." || replaced == ".." {
		return ""
	}
	if len([]rune(replaced)) > 120 {
		replaced = string([]rune(replaced)[:120])
	}
	return replaced
}

func extensionForKind(kind string) string {
	switch kind {
	case "image":
		return ".png"
	case "video":
		return ".mp4"
	case "audio":
		return ".mp3"
	default:
		return ".bin"
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
