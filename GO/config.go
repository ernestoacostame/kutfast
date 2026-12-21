package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	ListenAddr   string `json:"listen_addr"`
	BasePath     string `json:"base_path"`
	DataDir      string `json:"data_dir"`
	KutPodURL    string `json:"kutpod_url"`
	DefaultSlug  string `json:"default_slug"`
	MaxAudioMB   int64  `json:"max_audio_mb"`
	Debug        bool   `json:"debug"`
	SessionHours int    `json:"session_hours"`
}

func DefaultConfig() Config {
	return Config{
		ListenAddr:   "127.0.0.1:8081",
		BasePath:     "/kutfast",
		DataDir:      ".",
		KutPodURL:    "https://www.tupodcast.com",
		DefaultSlug:  "my-podcast",
		MaxAudioMB:   500,
		Debug:        false,
		SessionHours: 8,
	}
}

func LoadConfig(path string) Config {
	cfg := DefaultConfig()
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(raw, &cfg)
		}
	}
	if v := os.Getenv("KUTFAST_ADDR"); v != "" {
		cfg.ListenAddr = v
	}
	if v := os.Getenv("KUTFAST_BASE_PATH"); v != "" {
		cfg.BasePath = v
	}
	if v := os.Getenv("KUTFAST_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("KUTPOD_URL"); v != "" {
		cfg.KutPodURL = v
	}
	if v := os.Getenv("KUTPOD_PODCAST_SLUG"); v != "" {
		cfg.DefaultSlug = v
	}
	if v := os.Getenv("KUTFAST_MAX_AUDIO_MB"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			cfg.MaxAudioMB = n
		}
	}
	if v := os.Getenv("KUTPOD_DEBUG"); v == "1" || strings.EqualFold(v, "true") {
		cfg.Debug = true
	}

	cfg.BasePath = normalizeBasePath(cfg.BasePath)
	cfg.KutPodURL = strings.TrimRight(cfg.KutPodURL, "/")
	if cfg.MaxAudioMB <= 0 {
		cfg.MaxAudioMB = 500
	}
	if cfg.SessionHours <= 0 {
		cfg.SessionHours = 8
	}
	return cfg
}

func normalizeBasePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return strings.TrimRight(p, "/")
}

func (c Config) PodcastsFile() string  { return filepath.Join(c.DataDir, "podcasts.json") }
func (c Config) DraftsFile() string    { return filepath.Join(c.DataDir, "local_drafts.json") }
func (c Config) TemplatesFile() string { return filepath.Join(c.DataDir, "templates.json") }
func (c Config) TmpDir() string        { return filepath.Join(c.DataDir, "tmp") }
func (c Config) MaxAudioBytes() int64  { return c.MaxAudioMB * 1024 * 1024 }
