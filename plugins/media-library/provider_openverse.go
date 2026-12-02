package main

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type openverseAudioProvider struct{}

func (openverseAudioProvider) ID() string           { return "openverse" }
func (openverseAudioProvider) Name() string         { return "Openverse" }
func (openverseAudioProvider) Kinds() []string      { return []string{"audio"} }
func (openverseAudioProvider) CredentialID() string { return "" }
func (openverseAudioProvider) Requirement() string  { return "公开音频检索，无需凭据" }

func (provider openverseAudioProvider) Search(ctx context.Context, _ map[string]string, query searchQuery) ([]assetItem, error) {
	params := url.Values{
		"q": {query.Text}, "page_size": {strconv.Itoa(clampPerSource(query.PerSource))},
		"page": {strconv.Itoa(clampPage(query.Page))}, "license": {"cc0,pdm,by"},
	}
	if query.AudioType == "music" {
		params.Set("category", "music")
	}
	if query.AudioType == "sfx" {
		// The Freesound index exposes effect clips without category labels.
		params.Set("source", "freesound")
	}
	req, err := http.NewRequest(http.MethodGet, "https://api.openverse.org/v1/audio/?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "HiMindMediaLibrary/2.18.4")
	var payload struct {
		Results []struct {
			ID         string  `json:"id"`
			Title      string  `json:"title"`
			URL        string  `json:"url"`
			LandingURL string  `json:"foreign_landing_url"`
			Creator    string  `json:"creator"`
			License    string  `json:"license"`
			Version    string  `json:"license_version"`
			LicenseURL string  `json:"license_url"`
			Duration   float64 `json:"duration"`
			Category   string  `json:"category"`
		} `json:"results"`
	}
	if err := getJSON(ctx, req, &payload); err != nil {
		return nil, err
	}
	items := make([]assetItem, 0, len(payload.Results))
	for _, track := range payload.Results {
		if query.AudioType == "sfx" && (track.Category == "music" || track.Duration <= 0 || track.Duration > 12000) {
			continue
		}
		license, ok := map[string]string{"cc0": "CC0", "pdm": "Public Domain Mark", "by": "CC BY"}[track.License]
		if !ok || track.ID == "" || !openverseHTTPS(track.URL) || !openverseHTTPS(track.LandingURL) || !openverseHTTPS(track.LicenseURL) ||
			(query.MinDuration > 0 && track.Duration/1000 < query.MinDuration) {
			continue
		}
		if track.Version != "" {
			license += " " + track.Version
		}
		items = append(items, assetItem{
			ID: track.ID, Provider: provider.ID(), Kind: "audio", Title: truncate(track.Title, 160),
			Author: cleanText(track.Creator), License: license, LicenseURL: track.LicenseURL,
			SourceURL: track.LandingURL, DownloadURL: track.URL, DurationSeconds: track.Duration / 1000,
		})
	}
	return items, nil
}

func openverseHTTPS(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Scheme == "https" && strings.TrimSpace(parsed.Hostname()) != "" && parsed.User == nil
}
