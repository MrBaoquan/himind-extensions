package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"unicode"
)

type musicRecommendInput struct {
	Scene      string `json:"scene"`
	DurationMS int64  `json:"duration_ms"`
	Type       string `json:"type"`
	Limit      int    `json:"limit"`
}

type musicRecommendation struct {
	resourceSearchItem
	Reasons      []string `json:"reasons"`
	score        int
	matchedScene bool
}

type musicSceneProfile struct {
	sceneTerms []string
	trackTerms []string
	query      string
}

var musicSceneProfiles = []musicSceneProfile{
	{[]string{"中国舞", "古典舞", "民间舞", "民族舞", "古风"}, []string{"中国舞", "古典舞", "民间舞", "民族舞", "古风", "国风", "古筝", "琵琶", "笛子", "guzheng", "pipa", "chinese instrumental"}, "chinese instrumental"},
	{[]string{"拉丁", "恰恰", "伦巴", "桑巴", "牛仔舞", "斗牛舞", "萨尔萨", "latin"}, []string{"拉丁", "恰恰", "伦巴", "桑巴", "牛仔舞", "斗牛舞", "萨尔萨", "latin", "cha cha", "rumba", "samba", "salsa", "jive", "paso doble"}, "latin instrumental"},
	{[]string{"口令", "旁白", "访谈", "讲解", "轻音乐", "轻器乐", "安静"}, []string{"轻器乐", "轻音乐", "舒缓", "氛围音乐", "纯音乐", "instrumental", "ambient music", "soft piano"}, "soft instrumental background music"},
}

var soundEffectTerms = []string{"音效", "动作音效", "转场音效", "掌声", "脚步声", "呼吸声", "提示音", "开场音效", "whoosh", "footsteps", "clap", "clapping", "applause", "bell", "transition", "sfx"}

var effectSceneProfiles = []musicSceneProfile{
	{[]string{"掌声", "鼓掌", "喝彩", "applause", "clapping"}, []string{"掌声", "鼓掌", "applause", "clapping", "clap"}, "applause"},
	{[]string{"脚步", "舞步", "踏步", "footsteps"}, []string{"脚步", "踏步", "footsteps", "step"}, "footsteps"},
	{[]string{"转场", "切换", "过渡", "whoosh", "transition"}, []string{"转场", "切换", "whoosh", "swoosh", "transition"}, "whoosh"},
	{[]string{"铃声", "提示音", "bell", "chime"}, []string{"铃声", "提示音", "bell", "chime"}, "bell"},
}

func matchAudioTerm(text, term string) bool {
	if containsHan(term) {
		return strings.Contains(text, term)
	}
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return strings.Contains(" "+strings.Join(words, " ")+" ", " "+term+" ")
}

func audioSceneTerms(scene, audioType string) ([]string, string) {
	terms := strings.FieldsFunc(scene, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	terms = slices.DeleteFunc(terms, func(term string) bool { return len([]rune(term)) < 2 })
	profiles := musicSceneProfiles
	if audioType == "sfx" {
		profiles = effectSceneProfiles
	}
	for _, profile := range profiles {
		for _, term := range profile.sceneTerms {
			if matchAudioTerm(scene, term) {
				return append(terms, profile.trackTerms...), profile.query
			}
		}
	}
	return terms, ""
}

func scoreMusic(item resourceSearchItem, libraryName string, derived bool, terms []string, durationMS int64, audioType string) (musicRecommendation, bool) {
	result := musicRecommendation{resourceSearchItem: item, Reasons: []string{}}
	role := strings.ToLower(item.AudioRole)
	if audioType == "music" && slices.Contains([]string{"voiceover", "dialogue", "speech", "ambience", "sfx", "sound_effect"}, role) ||
		audioType == "sfx" && slices.Contains([]string{"voiceover", "dialogue", "speech", "ambience", "music", "bgm"}, role) {
		return result, false
	}
	fields := strings.ToLower(strings.Join([]string{item.Title, item.RelativePath, strings.Join(item.Tags, " "), item.Collection}, " "))
	libraryText := strings.ToLower(libraryName + " " + fields)
	for _, term := range terms {
		if matchAudioTerm(fields, term) {
			result.score += 40
			result.matchedScene = true
			result.Reasons = append(result.Reasons, "匹配关键词「"+term+"」")
			break
		}
	}
	knownMusic := derived || item.AudioPurpose == "bgm" || role == "music" || role == "bgm"
	knownSFX := role == "sfx" || role == "sound_effect"
	for _, term := range []string{"bgm", "配乐", "背景音乐", "纯音乐", "instrumental", "soundtrack"} {
		knownMusic = knownMusic || matchAudioTerm(libraryText, term)
	}
	for _, term := range soundEffectTerms {
		knownSFX = knownSFX || matchAudioTerm(libraryText, term)
	}
	if (!knownMusic && audioType == "music" && knownSFX) || (!knownSFX && audioType == "sfx" && knownMusic) {
		return result, false
	}
	if audioType == "music" && knownMusic {
		result.score += 12
		result.Reasons = append(result.Reasons, "背景音乐")
	}
	if audioType == "sfx" && knownSFX {
		result.score += 12
		result.Reasons = append(result.Reasons, "音效")
	}
	if len(result.Reasons) == 0 {
		return result, false
	}
	if slices.Contains(item.Tags, "剪辑优先") {
		result.score += 20
		result.Reasons = append(result.Reasons, "剪辑优先")
	}
	if audioType == "music" && durationMS > 0 && item.DurationMS >= durationMS {
		result.score += 3
		result.Reasons = append(result.Reasons, "时长覆盖项目")
	}
	return result, true
}

func recommendMusic(in musicRecommendInput) (any, error) {
	scene := strings.TrimSpace(in.Scene)
	if scene == "" {
		return nil, fmt.Errorf("请填写配乐使用场景")
	}
	audioType := strings.TrimSpace(in.Type)
	if audioType == "" {
		audioType = "music"
	}
	if audioType != "music" && audioType != "sfx" {
		return nil, fmt.Errorf("type 必须是 music 或 sfx")
	}
	terms, query := audioSceneTerms(strings.ToLower(scene), audioType)
	recognizedScene := query != ""
	if query == "" {
		query = truncate(scene, 100)
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 12
	}
	limit = min(limit, 24)
	db, err := openLibraryDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT d.id,d.library_id,d.title,d.relative_path,d.duration_ms,d.tags,d.collection,d.updated_at,
 i.local_path,i.bytes,i.source_provider,i.source_url,i.license_name,i.sha256,i.metadata_json,l.name,l.kind,
 EXISTS(SELECT 1 FROM audio_derivations a WHERE a.asset_id=d.id AND a.purpose='bgm')
 FROM media_search_docs d JOIN library_items i ON i.id=d.id AND i.deleted_at=''
 JOIN libraries l ON l.id=d.library_id AND l.status='active'
 WHERE d.entry_type='library' AND d.kind='audio'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ranked := []musicRecommendation{}
	for rows.Next() {
		item := resourceSearchItem{EntryType: "library", Kind: "audio"}
		var tags, metadata, libraryName string
		var derived bool
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.Title, &item.RelativePath, &item.DurationMS,
			&tags, &item.Collection, &item.UpdatedAt, &item.Path, &item.Bytes, &item.Source, &item.SourceURL,
			&item.LicenseName, &item.ContentKey, &metadata, &libraryName, &item.LibraryKind, &derived); err != nil {
			return nil, err
		}
		collection := item.Collection
		applyLibraryMetadata(&item, metadata)
		_ = json.Unmarshal([]byte(tags), &item.Tags)
		item.Collection = collection
		if result, ok := scoreMusic(item, libraryName, derived, terms, in.DurationMS, audioType); ok && (!recognizedScene || result.matchedScene) {
			ranked = append(ranked, result)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.UpdatedAt != b.UpdatedAt {
			return a.UpdatedAt > b.UpdatedAt
		}
		return a.ID < b.ID
	})
	items := make([]musicRecommendation, 0, limit)
	seen := make(map[string]bool)
	for _, result := range ranked {
		if seen[result.Path] {
			continue
		}
		info, err := os.Stat(result.Path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		seen[result.Path] = true
		result.Availability = "available"
		items = append(items, result)
		if len(items) == limit {
			break
		}
	}
	return map[string]any{"items": items, "online_query": query, "type": audioType}, nil
}
