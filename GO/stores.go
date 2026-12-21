package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"sort"
	"sync"
	"time"
)

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func writeJSONAtomic(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "    ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp." + randomHex(4)
	if err := os.WriteFile(tmp, raw, 0640); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ── PodcastsStore ───────────────────────────────────────────

type PodcastEntry struct {
	Name   string `json:"name"`
	Handle string `json:"handle"`
}

type PodcastsStore struct {
	mu   sync.RWMutex
	file string
	data []PodcastEntry
}

func NewPodcastsStore(file string) *PodcastsStore {
	s := &PodcastsStore{file: file}
	s.load()
	return s
}

func (s *PodcastsStore) load() {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.file)
	if err != nil {
		s.data = []PodcastEntry{}
		return
	}
	if err := json.Unmarshal(raw, &s.data); err != nil || s.data == nil {
		s.data = []PodcastEntry{}
	}
}

func (s *PodcastsStore) All() []PodcastEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]PodcastEntry, len(s.data))
	copy(out, s.data)
	return out
}

func (s *PodcastsStore) Add(name, handle string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.data {
		if p.Handle == handle {
			return nil
		}
	}
	s.data = append(s.data, PodcastEntry{Name: name, Handle: handle})
	return writeJSONAtomic(s.file, s.data)
}

func (s *PodcastsStore) Remove(handle string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered := make([]PodcastEntry, 0, len(s.data))
	for _, p := range s.data {
		if p.Handle != handle {
			filtered = append(filtered, p)
		}
	}
	s.data = filtered
	return writeJSONAtomic(s.file, s.data)
}

// ── LocalDraftsStore ────────────────────────────────────────

type LocalDraft struct {
	DraftID       string `json:"draft_id"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	Slug          string `json:"slug"`
	SeasonNumber  string `json:"season_number"`
	EpisodeNumber string `json:"episode_number"`
	EpisodeType   string `json:"episode_type"`
	PublishedAt   string `json:"published_at"`
	Explicit      string `json:"explicit"`
	LufsLevel     string `json:"lufs_level"`
	SavedAt       string `json:"saved_at"`
	Podcast       string `json:"podcast"`
}

type LocalDraftsStore struct {
	mu   sync.RWMutex
	file string
	data map[string]map[string]LocalDraft
}

func NewLocalDraftsStore(file string) *LocalDraftsStore {
	s := &LocalDraftsStore{file: file}
	s.load()
	return s
}

func (s *LocalDraftsStore) load() {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.file)
	if err != nil {
		s.data = map[string]map[string]LocalDraft{}
		return
	}
	if err := json.Unmarshal(raw, &s.data); err != nil || s.data == nil {
		s.data = map[string]map[string]LocalDraft{}
	}
}

func (s *LocalDraftsStore) SaveDraft(podcastHandle string, d LocalDraft) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d.DraftID == "" {
		d.DraftID = "draft_" + randomHex(8)
	}
	d.SavedAt = time.Now().Format("2006-01-02 15:04:05")
	d.Podcast = podcastHandle
	if s.data[podcastHandle] == nil {
		s.data[podcastHandle] = map[string]LocalDraft{}
	}
	s.data[podcastHandle][d.DraftID] = d
	return d.DraftID, writeJSONAtomic(s.file, s.data)
}

func (s *LocalDraftsStore) GetDrafts(podcastHandle string) []LocalDraft {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m := s.data[podcastHandle]
	out := make([]LocalDraft, 0, len(m))
	for _, d := range m {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SavedAt > out[j].SavedAt
	})
	return out
}

func (s *LocalDraftsStore) GetDraft(podcastHandle, id string) (LocalDraft, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m := s.data[podcastHandle]
	if m == nil {
		return LocalDraft{}, false
	}
	d, ok := m[id]
	return d, ok
}

func (s *LocalDraftsStore) DeleteDraft(podcastHandle, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data[podcastHandle] != nil {
		delete(s.data[podcastHandle], id)
	}
	return writeJSONAtomic(s.file, s.data)
}

// ── TemplatesStore ──────────────────────────────────────────

type TemplateEntry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	CreatedAt   string `json:"created_at,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

type TemplatesStore struct {
	mu   sync.RWMutex
	file string
	data []TemplateEntry
}

func NewTemplatesStore(file string) *TemplatesStore {
	s := &TemplatesStore{file: file}
	s.load()
	return s
}

func (s *TemplatesStore) load() {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.file)
	if err != nil {
		s.data = []TemplateEntry{{
			ID:          "default",
			Name:        "Plantilla base",
			Description: "En este episodio:\n\n- \n- \n- \n\n---\n\nSigueme en:\n- Web: \n- Mastodon: \n- YouTube: ",
			CreatedAt:   time.Now().Format("2006-01-02 15:04:05"),
		}}
		_ = writeJSONAtomic(s.file, s.data)
		return
	}
	if err := json.Unmarshal(raw, &s.data); err != nil || s.data == nil {
		s.data = []TemplateEntry{}
	}
}

func (s *TemplatesStore) All() []TemplateEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]TemplateEntry, len(s.data))
	copy(out, s.data)
	return out
}

func (s *TemplatesStore) Add(name, desc string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := "tpl_" + randomHex(8)
	s.data = append(s.data, TemplateEntry{
		ID:          id,
		Name:        name,
		Description: desc,
		CreatedAt:   time.Now().Format("2006-01-02 15:04:05"),
	})
	return id, writeJSONAtomic(s.file, s.data)
}

func (s *TemplatesStore) Update(id, name, desc string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data {
		if s.data[i].ID == id {
			s.data[i].Name = name
			s.data[i].Description = desc
			s.data[i].UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
			break
		}
	}
	return writeJSONAtomic(s.file, s.data)
}

func (s *TemplatesStore) Delete(id string) error {
	if id == "default" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered := make([]TemplateEntry, 0, len(s.data))
	for _, t := range s.data {
		if t.ID != id {
			filtered = append(filtered, t)
		}
	}
	s.data = filtered
	return writeJSONAtomic(s.file, s.data)
}
