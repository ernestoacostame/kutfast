package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var ErrTotpRequired = errors.New("totp_required")

type PodcastInfo struct {
	ID       int    `json:"id"`
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	Name     string `json:"name"`
	CoverURL string `json:"cover_url"`
	Cover    string `json:"cover"`
	Host     string `json:"host"`
	Author   string `json:"author"`
}

type FlexDuration string

func (d *FlexDuration) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*d = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*d = FlexDuration(s)
		return nil
	}
	var num float64
	if err := json.Unmarshal(data, &num); err != nil {
		return err
	}
	secs := int(num)
	if secs <= 0 {
		*d = ""
		return nil
	}
	h := secs / 3600
	m := (secs % 3600) / 60
	s := secs % 60
	if h > 0 {
		*d = FlexDuration(fmt.Sprintf("%d:%02d:%02d", h, m, s))
	} else {
		*d = FlexDuration(fmt.Sprintf("%d:%02d", m, s))
	}
	return nil
}

type Episode struct {
	ID            int          `json:"id"`
	Title         string       `json:"title"`
	Description   string       `json:"description"`
	Status        string       `json:"status"`
	Episode       int          `json:"episode"`
	Number        int          `json:"number"`
	EpisodeNumber int          `json:"episode_number"`
	Season        int          `json:"season"`
	SeasonNumber  int          `json:"season_number"`
	EpisodeType   string       `json:"episode_type"`
	PublishedAt   string       `json:"published_at"`
	Duration      FlexDuration `json:"duration"`
	AudioURL      string       `json:"audio_url"`
}

func (e Episode) EffectiveNumber() int {
	if e.Episode > 0 {
		return e.Episode
	}
	if e.Number > 0 {
		return e.Number
	}
	return e.EpisodeNumber
}

func (e Episode) EffectiveSeason() int {
	if e.Season > 0 {
		return e.Season
	}
	return e.SeasonNumber
}

type KutPodClient struct {
	BaseURL    string
	Token      string
	TmpDir     string
	MaxAudio   int64
	Debug      bool
	httpClient *http.Client
}

func NewKutPodClient(instanceURL, token, tmpDir string, maxAudio int64, debug bool) *KutPodClient {
	u := strings.TrimRight(instanceURL, "/") + "/api"
	skipTLS := false
	if parsed, err := url.Parse(u); err == nil {
		h := strings.ToLower(parsed.Hostname())
		if h == "localhost" || h == "127.0.0.1" || strings.HasSuffix(h, ".local") || isPrivateIP(h) {
			skipTLS = true
		}
	}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: skipTLS},
	}
	return &KutPodClient{
		BaseURL:    u,
		Token:      token,
		TmpDir:     tmpDir,
		MaxAudio:   maxAudio,
		Debug:      debug,
		httpClient: &http.Client{Transport: tr, Timeout: 600 * time.Second},
	}
}

func isPrivateIP(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsPrivate()
}

func (c *KutPodClient) Authenticate(user, password, totpCode string) (string, error) {
	payload := map[string]string{"user": user, "password": password}
	if strings.TrimSpace(totpCode) != "" {
		payload["totp_code"] = strings.TrimSpace(totpCode)
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", c.BaseURL+"/auth/login", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: c.httpClient.Transport, Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("KutPod connection error: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)

	if resp.StatusCode >= 400 {
		var errObj struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &errObj)
		if resp.StatusCode == 401 && errObj.Error == "totp_required" {
			msg := errObj.Message
			if msg == "" {
				msg = "Se requiere un código 2FA (TOTP) válido."
			}
			return "", fmt.Errorf("%w: %s", ErrTotpRequired, msg)
		}
		return "", fmt.Errorf("KutPod Auth HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var res struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.Token == "" {
		return "", fmt.Errorf("KutPod login falló: %s", string(raw))
	}
	c.Token = res.Token
	return res.Token, nil
}

func (c *KutPodClient) doJSON(method, endpoint string, query url.Values, body any, out any) error {
	if c.Token == "" {
		return errors.New("Token de API no proporcionado.")
	}
	u := c.BaseURL + endpoint
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, u, r)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("Error de conexión: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		var errObj map[string]any
		_ = json.Unmarshal(raw, &errObj)
		msg := ""
		if m, ok := errObj["message"].(string); ok && m != "" {
			msg = m
		} else if m, ok := errObj["error"].(string); ok && m != "" {
			msg = m
		} else {
			msg = string(raw)
			if len(msg) > 400 {
				msg = msg[:400]
			}
		}
		return fmt.Errorf("KutPod HTTP %d [%s %s]: %s", resp.StatusCode, method, endpoint, msg)
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (c *KutPodClient) GetPodcasts(sess *Session, forceRefresh bool) ([]PodcastInfo, error) {
	if !forceRefresh && sess != nil && len(sess.PodcastsCache) > 0 && time.Since(sess.CacheTime) < 5*time.Minute {
		return sess.PodcastsCache, nil
	}
	var list []PodcastInfo
	if err := c.doJSON("GET", "/podcasts", nil, nil, &list); err != nil {
		return nil, err
	}
	if sess != nil {
		sess.PodcastsCache = list
		sess.CacheTime = time.Now()
	}
	return list, nil
}

func (c *KutPodClient) GetPodcastIDByHandle(sess *Session, slug string) (int, error) {
	list, err := c.GetPodcasts(sess, false)
	if err != nil {
		return 0, err
	}
	for _, p := range list {
		if p.Slug == slug {
			return p.ID, nil
		}
	}
	list, err = c.GetPodcasts(sess, true)
	if err != nil {
		return 0, err
	}
	var slugs []string
	for _, p := range list {
		if p.Slug == slug {
			return p.ID, nil
		}
		slugs = append(slugs, p.Slug)
	}
	return 0, fmt.Errorf("No se encontró ningún podcast con el slug '%s'. Disponibles: %s", slug, strings.Join(slugs, ", "))
}

func (c *KutPodClient) GetPodcastByID(sess *Session, id int) *PodcastInfo {
	list, err := c.GetPodcasts(sess, false)
	if err != nil {
		return nil
	}
	for i := range list {
		if list[i].ID == id {
			p := list[i]
			if p.Title == "" {
				p.Title = p.Name
			}
			if p.CoverURL == "" {
				p.CoverURL = p.Cover
			}
			if p.Host == "" {
				p.Host = p.Author
			}
			return &p
		}
	}
	return nil
}

type episodesPage struct {
	Items []Episode `json:"items"`
	Pages int       `json:"pages"`
}

func (c *KutPodClient) GetRecentEpisodes(podcastID, limit int) ([]Episode, error) {
	q := url.Values{"per_page": {strconv.Itoa(limit)}}
	var page episodesPage
	if err := c.doJSON("GET", fmt.Sprintf("/podcasts/%d/episodes", podcastID), q, nil, &page); err != nil {
		return nil, err
	}
	return page.Items, nil
}

func (c *KutPodClient) GetAllEpisodes(podcastID int) ([]Episode, error) {
	var all []Episode
	for pg := 1; ; pg++ {
		q := url.Values{"per_page": {"100"}, "page": {strconv.Itoa(pg)}}
		var page episodesPage
		if err := c.doJSON("GET", fmt.Sprintf("/podcasts/%d/episodes", podcastID), q, nil, &page); err != nil {
			return nil, err
		}
		if len(page.Items) == 0 {
			break
		}
		all = append(all, page.Items...)
		if pg >= page.Pages || page.Pages <= 1 {
			break
		}
	}
	return all, nil
}

func (c *KutPodClient) PublishDraft(podcastID, episodeID int) error {
	body := map[string]string{
		"status":       "published",
		"published_at": time.Now().Format("2006-01-02 15:04:05"),
	}
	return c.doJSON("PUT", fmt.Sprintf("/podcasts/%d/episodes/%d", podcastID, episodeID), nil, body, nil)
}

type PublishFields struct {
	Title         string
	Description   string
	SeasonNumber  string
	EpisodeNumber string
	EpisodeType   string
	Explicit      bool
	PublishedAt   string
	LufsLevel     float64
	AudioPath     string
	AudioName     string
	CoverPath     string
	CoverName     string
	CoverMime     string
}

func (c *KutPodClient) PublishEpisode(sess *Session, podcastSlug string, f PublishFields) error {
	podcastID, err := c.GetPodcastIDByHandle(sess, podcastSlug)
	if err != nil {
		return err
	}
	if f.AudioPath == "" {
		return errors.New("Debes subir o grabar un archivo de audio.")
	}
	mp3Path, mp3Name, err := c.ensureMP3(f.AudioPath, f.AudioName, f.LufsLevel)
	if err != nil {
		return err
	}
	defer os.Remove(mp3Path)

	var bodyBuf bytes.Buffer
	mw := multipart.NewWriter(&bodyBuf)
	_ = mw.WriteField("title", f.Title)
	if f.Description != "" {
		_ = mw.WriteField("description", f.Description)
	}
	if n, err := strconv.Atoi(f.EpisodeNumber); err == nil && n > 0 {
		_ = mw.WriteField("episode", strconv.Itoa(n))
	}
	if n, err := strconv.Atoi(f.SeasonNumber); err == nil && n > 0 {
		_ = mw.WriteField("season", strconv.Itoa(n))
	}
	if f.EpisodeType != "" {
		_ = mw.WriteField("episode_type", f.EpisodeType)
	}
	if f.Explicit {
		_ = mw.WriteField("explicit", "1")
	}
	if f.PublishedAt != "" {
		if ts, err := parseFlexibleTime(f.PublishedAt); err == nil && ts.After(time.Now().Add(60*time.Second)) {
			_ = mw.WriteField("publish_at", ts.Format("2006-01-02 15:04:05"))
		}
	}

	if err := addFilePart(mw, "audio", mp3Name, "audio/mpeg", mp3Path); err != nil {
		return err
	}
	if f.CoverPath != "" {
		cm := f.CoverMime
		if cm == "" {
			cm = "image/jpeg"
		}
		if err := addFilePart(mw, "cover", f.CoverName, cm, f.CoverPath); err != nil {
			return err
		}
	}
	_ = mw.Close()

	req, err := http.NewRequest("POST", fmt.Sprintf("%s/podcasts/%d/episodes", c.BaseURL, podcastID), &bodyBuf)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("Error al subir episodio: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("KutPod HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var created struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.ID == 0 {
		return fmt.Errorf("KutPod creó el episodio pero no devolvió su ID: %s", string(raw))
	}
	return nil
}

func addFilePart(mw *multipart.Writer, field, filename, mimeType, filePath string) error {
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, field, strings.ReplaceAll(filename, `"`, `\"`)))
	h.Set("Content-Type", mimeType)
	part, err := mw.CreatePart(h)
	if err != nil {
		return err
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(part, f)
	return err
}

func parseFlexibleTime(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("invalid time")
}

var extReplaceRe = regexp.MustCompile(`(?i)\.(webm|opus|ogg|mp3|m4a|wav|flac|aac)$`)
var jsonBlockRe = regexp.MustCompile(`(?s)\{[^}]+\}`)

func (c *KutPodClient) ensureMP3(inputPath, origName string, lufsLevel float64) (string, string, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return "", "", errors.New("FFmpeg no está instalado en el servidor.")
	}
	if err := os.MkdirAll(c.TmpDir, 0750); err != nil {
		return "", "", err
	}
	st, err := os.Stat(inputPath)
	if err != nil || st.Size() == 0 {
		return "", "", fmt.Errorf("El archivo de audio no existe o está vacío: %s", inputPath)
	}
	if st.Size() > c.MaxAudio {
		return "", "", fmt.Errorf("El archivo supera el límite de %d MB.", c.MaxAudio/1024/1024)
	}

	if lufsLevel < -70 || lufsLevel > 0 {
		lufsLevel = -16.0
	}
	lufsStr := fmt.Sprintf("%.1f", lufsLevel)
	normName := extReplaceRe.ReplaceAllString(origName, ".mp3")
	if !strings.HasSuffix(strings.ToLower(normName), ".mp3") {
		normName += ".mp3"
	}
	outPath := filepath.Join(c.TmpDir, "norm_"+randomHex(6)+".mp3")

	measureFilter := fmt.Sprintf("loudnorm=I=%s:TP=-1.5:LRA=11:print_format=json", lufsStr)
	cmd1 := exec.Command(ffmpeg, "-y", "-i", inputPath, "-vn", "-af", measureFilter, "-f", "null", "/dev/null")
	out1, err1 := cmd1.CombinedOutput()
	if err1 != nil {
		return "", "", fmt.Errorf("FFmpeg falló al medir loudness: %s", string(out1))
	}

	filter := fmt.Sprintf("loudnorm=I=%s:TP=-1.5:LRA=11", lufsStr)
	if m := jsonBlockRe.FindString(string(out1)); m != "" {
		var stats map[string]string
		if json.Unmarshal([]byte(m), &stats) == nil && stats["input_i"] != "" && stats["target_offset"] != "" {
			filter = fmt.Sprintf(
				"loudnorm=I=%s:TP=-1.5:LRA=11:measured_I=%s:measured_TP=%s:measured_LRA=%s:measured_thresh=%s:offset=%s:linear=true",
				lufsStr, stats["input_i"], stats["input_tp"], stats["input_lra"], stats["input_thresh"], stats["target_offset"],
			)
		}
	}

	cmd2 := exec.Command(ffmpeg, "-y", "-i", inputPath, "-vn", "-af", filter, "-acodec", "libmp3lame", "-ab", "192k", "-ar", "44100", outPath)
	out2, err2 := cmd2.CombinedOutput()
	if err2 != nil {
		return "", "", fmt.Errorf("FFmpeg no pudo procesar el audio: %s", string(out2))
	}
	return outPath, normName, nil
}
