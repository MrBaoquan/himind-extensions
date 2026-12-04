package main

import (
	"slices"
	"testing"
)

func TestMusicRecommendationSceneAndPreference(t *testing.T) {
	chinese, query := audioSceneTerms("艺路繁华中国舞课堂，保留老师口令", "music")
	if query != "chinese instrumental" || !slices.Contains(chinese, "古筝") {
		t.Fatalf("Chinese dance profile: %v, %q", chinese, query)
	}
	latin, query := audioSceneTerms("拉丁舞课堂，节拍清晰", "music")
	if query != "latin instrumental" || !slices.Contains(latin, "恰恰") {
		t.Fatalf("Latin dance profile: %v, %q", latin, query)
	}
	match := resourceSearchItem{Title: "恰恰练习曲", Tags: []string{"剪辑优先"}, DurationMS: 26000}
	ranked, ok := scoreMusic(match, "常用 BGM", false, latin, 25000, "music")
	if !ok || !slices.Contains(ranked.Reasons, "剪辑优先") || !slices.Contains(ranked.Reasons, "时长覆盖项目") {
		t.Fatalf("matching preferred track: %+v", ranked)
	}
	other, _ := scoreMusic(match, "常用 BGM", false, chinese, 25000, "music")
	if other.score >= ranked.score || other.LicenseName != "" {
		t.Fatalf("generic fallback should rank lower and preserve unknown rights: %+v", other)
	}
	match.AudioRole = "ambience"
	if _, ok = scoreMusic(match, "常用 BGM", true, latin, 25000, "music"); ok {
		t.Fatal("classroom sound must remain separate from music")
	}
	sfx, onlineQuery := audioSceneTerms("舞步落点，切换画面", "sfx")
	if onlineQuery != "footsteps" || !slices.Contains(sfx, "footsteps") {
		t.Fatalf("effect profile: %v, %q", sfx, onlineQuery)
	}
	match.AudioRole = "sfx"
	if result, ok := scoreMusic(match, "课堂音效", false, sfx, 0, "sfx"); !ok || !slices.Contains(result.Reasons, "音效") {
		t.Fatalf("sound-effect row should match an effect search: %+v, %v", result, ok)
	}
}
