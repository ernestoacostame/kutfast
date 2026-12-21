package main

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type PodcastNavItem struct {
	Name    string
	Handle  string
	Default bool
	Color   string
}

type PageData struct {
	Page            string
	PageTitle       string
	BasePath        string
	CSRFToken       string
	Error           string
	Success         string
	LoggedIn        bool
	RequiresTotp    bool
	LoginKutPodURL  string
	LoginUser       string
	LoginPassword   string
	ActivePodcast   string
	PodcastNav      []PodcastNavItem
	PodcastInfo     *PodcastInfo
	Episodes        []Episode
	Drafts          []Episode
	LocalDrafts     []LocalDraft
	Templates       []TemplateEntry
	AllPodcasts     []PodcastEntry
	EditDraft       *LocalDraft
	HasEditDraft    bool
	NextEpisodeNum  int
	DefaultSeason   int
	DefaultEpisode  int
	EpisodesBySeasonJSON string
	TmpFiles        []TmpFileInfo
}

type TmpFileInfo struct {
	Name string
	Size string
}

var pageTitles = map[string]string{
	"login":        "Acceso",
	"dashboard":    "Panel",
	"publish":      "Nuevo episodio",
	"episodes":     "Episodios",
	"drafts":       "Borradores",
	"local_drafts": "Borradores locales",
	"podcasts":     "Podcasts",
	"templates":    "Plantillas",
}

var tabColors = []string{
	"#2d6a4f", "#1d3557", "#6d2b3d", "#4a3728",
	"#2d4356", "#4a235a", "#1b4332", "#7b3f00",
}

func (a *App) registerRoutes(mux *http.ServeMux) {
	bp := a.cfg.BasePath
	handle := func(suffix string, h http.HandlerFunc) {
		mux.HandleFunc(bp+suffix, h)
		if bp != "" {
			mux.HandleFunc(suffix, h)
		}
	}

	staticHandler := http.StripPrefix(bp+"/", a.staticFS)
	if bp != "" {
		mux.Handle(bp+"/assets/", staticHandler)
		mux.HandleFunc(bp+"/manifest.json", func(w http.ResponseWriter, r *http.Request) {
			http.StripPrefix(bp+"/", a.staticFS).ServeHTTP(w, r)
		})
		mux.HandleFunc(bp+"/sw.js", func(w http.ResponseWriter, r *http.Request) {
			http.StripPrefix(bp+"/", a.staticFS).ServeHTTP(w, r)
		})
	}
	mux.Handle("/assets/", a.staticFS)
	mux.HandleFunc("/manifest.json", a.staticFS.ServeHTTP)
	mux.HandleFunc("/sw.js", a.staticFS.ServeHTTP)

	handle("/", a.handleMain)
	handle("/index.php", a.handleMain)
}

func (a *App) routeURL(page string, params ...string) string {
	u := a.cfg.BasePath + "/index.php?page=" + url.QueryEscape(page)
	for i := 0; i+1 < len(params); i += 2 {
		if params[i+1] != "" {
			u += "&" + url.QueryEscape(params[i]) + "=" + url.QueryEscape(params[i+1])
		}
	}
	return u
}

func verifyCSRF(sess *Session, r *http.Request) bool {
	tok := r.FormValue("csrf_token")
	if tok == "" || sess.CSRFToken == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(sess.CSRFToken)) == 1
}

func (a *App) handleMain(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != a.cfg.BasePath+"/" &&
		r.URL.Path != a.cfg.BasePath &&
		r.URL.Path != a.cfg.BasePath+"/index.php" &&
		r.URL.Path != "/" &&
		r.URL.Path != "/index.php" {
		http.NotFound(w, r)
		return
	}

	sess := a.sessions.GetOrCreate(w, r, a.cfg.KutPodURL, a.cfg.DefaultSlug, a.cfg.BasePath)
	page := r.URL.Query().Get("page")
	if page == "" {
		page = "dashboard"
	}
	errMsg := r.URL.Query().Get("error")
	okMsg := r.URL.Query().Get("success")

	if page == "logout" {
		a.sessions.Destroy(w, r, a.cfg.BasePath)
		http.Redirect(w, r, a.routeURL("login"), http.StatusFound)
		return
	}

	var requiresTotp bool
	var loginURL, loginUser, loginPass string

	if r.Method == http.MethodPost && page == "login" {
		_ = r.ParseForm()
		user := strings.TrimSpace(r.FormValue("user"))
		pass := r.FormValue("password")
		totp := strings.TrimSpace(r.FormValue("totp_code"))
		srvURL := strings.TrimSpace(r.FormValue("kutpod_url"))
		if srvURL != "" && !strings.HasPrefix(strings.ToLower(srvURL), "http://") && !strings.HasPrefix(strings.ToLower(srvURL), "https://") {
			srvURL = "https://" + strings.TrimLeft(srvURL, "/")
		}
		srvURL = strings.TrimRight(srvURL, "/")
		if srvURL != "" {
			sess.KutPodURL = srvURL
		}
		loginURL, loginUser, loginPass = sess.KutPodURL, user, pass

		api := NewKutPodClient(sess.KutPodURL, "", a.cfg.TmpDir(), a.cfg.MaxAudioBytes(), a.cfg.Debug)
		tok, err := api.Authenticate(user, pass, totp)
		if err == nil && tok != "" {
			sess = a.sessions.Regenerate(w, r, sess, a.cfg.BasePath)
			sess.LoggedIn = true
			sess.APIToken = tok
			http.Redirect(w, r, a.routeURL("dashboard"), http.StatusFound)
			return
		}
		if errors.Is(err, ErrTotpRequired) {
			requiresTotp = true
			if totp != "" {
				errMsg = "Código 2FA (TOTP) incorrecto o expirado."
			}
		} else if err != nil {
			errMsg = "Error de acceso: " + err.Error()
		} else {
			errMsg = "Usuario, contraseña inválidos o conexión fallida."
		}
	}

	if page != "login" && !sess.LoggedIn {
		http.Redirect(w, r, a.routeURL("login"), http.StatusFound)
		return
	}

	if p := r.URL.Query().Get("podcast"); p != "" {
		sess.ActivePodcast = p
	}
	if sess.ActivePodcast == "" {
		sess.ActivePodcast = a.cfg.DefaultSlug
	}
	activePodcast := sess.ActivePodcast
	api := NewKutPodClient(sess.KutPodURL, sess.APIToken, a.cfg.TmpDir(), a.cfg.MaxAudioBytes(), a.cfg.Debug)

	// POST actions
	if r.Method == http.MethodPost && page != "login" {
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			_ = r.ParseMultipartForm(64 << 20)
		} else {
			_ = r.ParseForm()
		}

		isAjax := r.FormValue("ajax") != "" || strings.EqualFold(r.Header.Get("X-Requested-With"), "XMLHttpRequest")
		if !verifyCSRF(sess, r) {
			errMsg = "Token CSRF inválido."
			if isAjax {
				writeJSONResp(w, http.StatusBadRequest, map[string]any{"success": false, "error": errMsg})
				return
			}
		} else {
			switch page {
			case "podcasts":
				act := r.FormValue("action")
				if act == "add" {
					name := strings.TrimSpace(r.FormValue("name"))
					handle := strings.TrimSpace(r.FormValue("handle"))
					if name != "" && handle != "" {
						if _, err := api.GetPodcastIDByHandle(sess, handle); err != nil {
							errMsg = err.Error()
						} else {
							_ = a.podcasts.Add(name, handle)
							okMsg = fmt.Sprintf("Podcast '%s' añadido.", name)
						}
					} else {
						errMsg = "Nombre y handle son obligatorios."
					}
				} else if act == "delete" {
					_ = a.podcasts.Remove(r.FormValue("handle"))
					okMsg = "Podcast eliminado."
				}

			case "templates":
				act := r.FormValue("action")
				if act == "add" {
					name := strings.TrimSpace(r.FormValue("tpl_name"))
					body := r.FormValue("tpl_body")
					if name != "" && body != "" {
						_, _ = a.templates.Add(name, body)
						okMsg = fmt.Sprintf("Plantilla '%s' guardada.", name)
					} else {
						errMsg = "Nombre y contenido son obligatorios."
					}
				} else if act == "update" {
					_ = a.templates.Update(r.FormValue("tpl_id"), strings.TrimSpace(r.FormValue("tpl_name")), r.FormValue("tpl_body"))
					okMsg = "Plantilla actualizada."
				} else if act == "delete" {
					_ = a.templates.Delete(r.FormValue("tpl_id"))
					okMsg = "Plantilla eliminada."
				}

			case "save_draft":
				exp := ""
				if r.FormValue("explicit") != "" {
					exp = "1"
				}
				lufs := r.FormValue("lufs_level")
				if lufs == "" {
					lufs = "-16"
				}
				epType := r.FormValue("episode_type")
				if epType == "" {
					epType = "full"
				}
				id, _ := a.drafts.SaveDraft(activePodcast, LocalDraft{
					DraftID:       r.FormValue("draft_id"),
					Title:         strings.TrimSpace(r.FormValue("title")),
					Description:   strings.TrimSpace(r.FormValue("description")),
					Slug:          strings.TrimSpace(r.FormValue("slug")),
					SeasonNumber:  r.FormValue("season_number"),
					EpisodeNumber: r.FormValue("episode_number"),
					EpisodeType:   epType,
					PublishedAt:   r.FormValue("published_at"),
					Explicit:      exp,
					LufsLevel:     lufs,
				})
				http.Redirect(w, r, a.routeURL("publish", "podcast", activePodcast, "draft_id", id), http.StatusFound)
				return

			case "delete_draft":
				_ = a.drafts.DeleteDraft(activePodcast, r.FormValue("draft_id"))
				http.Redirect(w, r, a.routeURL("local_drafts", "podcast", activePodcast), http.StatusFound)
				return

			case "publish_draft":
				epID, _ := strconv.Atoi(r.FormValue("episode_id"))
				if epID > 0 {
					podID, err := api.GetPodcastIDByHandle(sess, activePodcast)
					if err == nil {
						err = api.PublishDraft(podID, epID)
					}
					if err != nil {
						http.Redirect(w, r, a.routeURL("drafts", "podcast", activePodcast, "error", "Error al publicar borrador: "+err.Error()), http.StatusFound)
					} else {
						http.Redirect(w, r, a.routeURL("drafts", "podcast", activePodcast, "success", fmt.Sprintf("Borrador #%d publicado correctamente.", epID)), http.StatusFound)
					}
					return
				}

			case "publish":
				msg, redir, pubErr := a.handlePublishPost(r, sess, api, activePodcast)
				if pubErr != nil {
					errMsg = pubErr.Error()
					if isAjax {
						writeJSONResp(w, http.StatusBadRequest, map[string]any{"success": false, "error": errMsg})
						return
					}
				} else {
					okMsg = msg
					if isAjax {
						writeJSONResp(w, http.StatusOK, map[string]any{"success": true, "message": msg, "redirect": redir})
						return
					}
				}

			default:
				if deltmp := r.FormValue("deltmp"); deltmp != "" {
					p := filepath.Join(a.cfg.TmpDir(), filepath.Base(deltmp))
					_ = os.Remove(p)
					http.Redirect(w, r, a.routeURL("dashboard", "podcast", activePodcast), http.StatusFound)
					return
				}
				if r.FormValue("deltmpall") != "" {
					entries, _ := os.ReadDir(a.cfg.TmpDir())
					for _, e := range entries {
						if !e.IsDir() {
							_ = os.Remove(filepath.Join(a.cfg.TmpDir(), e.Name()))
						}
					}
					http.Redirect(w, r, a.routeURL("dashboard", "podcast", activePodcast), http.StatusFound)
					return
				}
			}
		}
	}

	// Build PageData
	title := pageTitles[page]
	if title == "" {
		title = "KutFast"
	}
	if loginURL == "" {
		loginURL = sess.KutPodURL
	}

	allPods := a.podcasts.All()
	nav := []PodcastNavItem{{
		Name:    a.cfg.DefaultSlug,
		Handle:  a.cfg.DefaultSlug,
		Default: true,
		Color:   tabColors[0],
	}}
	for _, p := range allPods {
		if p.Handle != a.cfg.DefaultSlug {
			nav = append(nav, PodcastNavItem{
				Name:   p.Name,
				Handle: p.Handle,
				Color:  tabColors[len(nav)%len(tabColors)],
			})
		}
	}

	var episodes, drafts []Episode
	var podInfo *PodcastInfo
	var podID int
	if sess.LoggedIn && (page == "dashboard" || page == "episodes" || page == "drafts" || page == "publish" || page == "local_drafts") {
		if id, err := api.GetPodcastIDByHandle(sess, activePodcast); err != nil {
			errMsg = err.Error()
		} else {
			podID = id
			podInfo = api.GetPodcastByID(sess, podID)
			var all []Episode
			if page == "dashboard" {
				all, err = api.GetRecentEpisodes(podID, 5)
			} else {
				all, err = api.GetAllEpisodes(podID)
			}
			if err != nil {
				errMsg = err.Error()
			} else {
				for _, ep := range all {
					if ep.Status == "draft" {
						drafts = append(drafts, ep)
					} else {
						episodes = append(episodes, ep)
					}
				}
			}
		}
	}

	nextEp := 1
	episodesBySeason := map[int]int{}
	lastSeason, lastEp := 0, 0
	var scanList []Episode
	if page == "publish" && podID > 0 {
		scanList, _ = api.GetRecentEpisodes(podID, 20)
	} else {
		scanList = episodes
	}
	for _, ep := range scanList {
		n := ep.EffectiveNumber()
		if n >= nextEp {
			nextEp = n + 1
		}
		s := ep.EffectiveSeason()
		if s > 0 && n > 0 {
			if n > episodesBySeason[s] {
				episodesBySeason[s] = n
			}
			if s > lastSeason || (s == lastSeason && n > lastEp) {
				lastSeason, lastEp = s, n
			}
		}
	}
	defSeason, defEp := 0, 0
	if lastSeason > 0 && lastEp > 0 {
		defSeason = lastSeason
		defEp = lastEp + 1
	}
	bySeasonBytes, _ := json.Marshal(episodesBySeason)

	var editDraftPtr *LocalDraft
	if page == "publish" {
		if did := r.URL.Query().Get("draft_id"); did != "" {
			if d, ok := a.drafts.GetDraft(activePodcast, did); ok {
				editDraftPtr = &d
			} else {
				errMsg = fmt.Sprintf("No se encontró el borrador solicitado (ID: %s).", did)
			}
		}
	}

	var tmpInfos []TmpFileInfo
	if page == "dashboard" {
		entries, _ := os.ReadDir(a.cfg.TmpDir())
		for _, e := range entries {
			if !e.IsDir() {
				if info, err := e.Info(); err == nil {
					tmpInfos = append(tmpInfos, TmpFileInfo{
						Name: e.Name(),
						Size: fmt.Sprintf("%.1f MB", float64(info.Size())/1024/1024),
					})
				}
			}
		}
	}

	data := PageData{
		Page:                 page,
		PageTitle:            title,
		BasePath:             a.cfg.BasePath,
		CSRFToken:            sess.CSRFToken,
		Error:                errMsg,
		Success:              okMsg,
		LoggedIn:             sess.LoggedIn,
		RequiresTotp:         requiresTotp,
		LoginKutPodURL:       loginURL,
		LoginUser:            loginUser,
		LoginPassword:        loginPass,
		ActivePodcast:        activePodcast,
		PodcastNav:           nav,
		PodcastInfo:          podInfo,
		Episodes:             episodes,
		Drafts:               drafts,
		LocalDrafts:          a.drafts.GetDrafts(activePodcast),
		Templates:            a.templates.All(),
		AllPodcasts:          allPods,
		EditDraft:            editDraftPtr,
		HasEditDraft:         editDraftPtr != nil,
		NextEpisodeNum:       nextEp,
		DefaultSeason:        defSeason,
		DefaultEpisode:       defEp,
		EpisodesBySeasonJSON: string(bySeasonBytes),
		TmpFiles:             tmpInfos,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := a.tmpl.ExecuteTemplate(w, "layout.html", data); err != nil {
		log.Printf("template error (%s): %v", page, err)
		http.Error(w, "Error interno de plantilla", http.StatusInternalServerError)
	}
}

var dataURLPrefixRe = regexp.MustCompile(`^data:([^;]+);base64,`)

func (a *App) handlePublishPost(r *http.Request, sess *Session, api *KutPodClient, activePodcast string) (string, string, error) {
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		return "", "", errors.New("El título es obligatorio.")
	}
	desc := strings.TrimSpace(r.FormValue("description"))
	if desc == "" {
		desc = "Episodio publicado desde KutFast el " + time.Now().Format("02/01/2006 15:04")
	}
	lufs := -16.0
	if v, err := strconv.ParseFloat(r.FormValue("lufs_level"), 64); err == nil {
		lufs = v
	}
	podHandle := strings.TrimSpace(r.FormValue("podcast_handle"))
	if podHandle == "" {
		podHandle = activePodcast
	}

	var audioPath, audioName string
	if fh, hdr, err := r.FormFile("audio_file"); err == nil && hdr != nil && hdr.Filename != "" {
		defer fh.Close()
		tmpPath := filepath.Join(a.cfg.TmpDir(), "up_"+randomHex(6)+filepath.Ext(hdr.Filename))
		out, err := os.Create(tmpPath)
		if err != nil {
			return "", "", err
		}
		_, copyErr := io.Copy(out, fh)
		_ = out.Close()
		if copyErr != nil {
			_ = os.Remove(tmpPath)
			return "", "", copyErr
		}
		defer os.Remove(tmpPath)
		audioPath = tmpPath
		audioName = hdr.Filename
	} else if rawData := r.FormValue("recorded_audio_data"); rawData != "" {
		if len(rawData) < 100 {
			return "", "", errors.New("Los datos de audio grabado son demasiado cortos.")
		}
		mimeType := r.FormValue("recorded_audio_mime")
		if m := dataURLPrefixRe.FindStringSubmatch(rawData); len(m) == 2 && mimeType == "" {
			mimeType = m[1]
		}
		b64 := dataURLPrefixRe.ReplaceAllString(rawData, "")
		b64 = strings.NewReplacer("\r", "", "\n", "", " ", "").Replace(b64)
		decoded, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(decoded) < 100 {
			return "", "", errors.New("Error al decodificar el audio grabado.")
		}
		ext := "webm"
		switch {
		case strings.Contains(mimeType, "ogg"):
			ext = "ogg"
		case strings.Contains(mimeType, "mp4"), strings.Contains(mimeType, "m4a"):
			ext = "m4a"
		case strings.Contains(mimeType, "mpeg"), strings.Contains(mimeType, "mp3"):
			ext = "mp3"
		case strings.Contains(mimeType, "wav"):
			ext = "wav"
		}
		tmpPath := filepath.Join(a.cfg.TmpDir(), "rec_"+randomHex(6)+"."+ext)
		if err := os.WriteFile(tmpPath, decoded, 0640); err != nil {
			return "", "", err
		}
		defer os.Remove(tmpPath)
		audioPath = tmpPath
		audioName = "grabacion." + ext
	} else {
		return "", "", errors.New("Debes grabar o subir un archivo de audio.")
	}

	var coverPath, coverName, coverMime string
	if cf, chdr, err := r.FormFile("cover_image"); err == nil && chdr != nil && chdr.Filename != "" {
		defer cf.Close()
		tmpCov := filepath.Join(a.cfg.TmpDir(), "cov_"+randomHex(6)+filepath.Ext(chdr.Filename))
		out, err := os.Create(tmpCov)
		if err == nil {
			_, _ = io.Copy(out, cf)
			_ = out.Close()
			defer os.Remove(tmpCov)
			coverPath = tmpCov
			coverName = chdr.Filename
			coverMime = chdr.Header.Get("Content-Type")
		}
	}

	fields := PublishFields{
		Title:         title,
		Description:   desc,
		SeasonNumber:  r.FormValue("season_number"),
		EpisodeNumber: r.FormValue("episode_number"),
		EpisodeType:   r.FormValue("episode_type"),
		Explicit:      r.FormValue("explicit") != "",
		PublishedAt:   r.FormValue("published_at"),
		LufsLevel:     lufs,
		AudioPath:     audioPath,
		AudioName:     audioName,
		CoverPath:     coverPath,
		CoverName:     coverName,
		CoverMime:     coverMime,
	}

	if err := api.PublishEpisode(sess, podHandle, fields); err != nil {
		return "", "", err
	}
	if did := r.FormValue("draft_id"); did != "" {
		_ = a.drafts.DeleteDraft(podHandle, did)
	}
	return "Episodio publicado correctamente.", a.routeURL("dashboard", "podcast", podHandle), nil
}

func writeJSONResp(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
