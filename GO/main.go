package main

import (
	"embed"
	"flag"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"time"
)

//go:embed static web/templates/*.html
var embeddedFS embed.FS

type App struct {
	cfg       Config
	sessions  *SessionManager
	podcasts  *PodcastsStore
	drafts    *LocalDraftsStore
	templates *TemplatesStore
	tmpl      *template.Template
	staticFS  http.Handler
}

func main() {
	cfgPath := flag.String("config", "config.json", "Ruta al archivo config.json")
	flag.Parse()

	cfg := LoadConfig(*cfgPath)
	_ = os.MkdirAll(cfg.DataDir, 0750)
	_ = os.MkdirAll(cfg.TmpDir(), 0750)

	funcMap := template.FuncMap{
		"base": func(p string) string { return cfg.BasePath + p },
	}
	tmpl, err := template.New("").Funcs(funcMap).ParseFS(embeddedFS, "web/templates/*.html")
	if err != nil {
		log.Fatalf("Error cargando plantillas: %v", err)
	}

	staticSub, err := fs.Sub(embeddedFS, "static")
	if err != nil {
		log.Fatalf("Error cargando estáticos: %v", err)
	}

	app := &App{
		cfg:       cfg,
		sessions:  NewSessionManager(time.Duration(cfg.SessionHours) * time.Hour),
		podcasts:  NewPodcastsStore(cfg.PodcastsFile()),
		drafts:    NewLocalDraftsStore(cfg.DraftsFile()),
		templates: NewTemplatesStore(cfg.TemplatesFile()),
		tmpl:      tmpl,
		staticFS:  http.FileServer(http.FS(staticSub)),
	}

	mux := http.NewServeMux()
	app.registerRoutes(mux)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       600 * time.Second,
		WriteTimeout:      600 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	log.Printf("KutFast (Go) escuchando en http://%s%s (datos en %s)", cfg.ListenAddr, cfg.BasePath, cfg.DataDir)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
