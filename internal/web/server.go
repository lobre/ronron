// Package web serves the Datastar UI for parents and the small API used by
// the plushes.
package web

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/lobre/ronron/internal/openverse"
	"github.com/lobre/ronron/internal/store"
	"github.com/starfederation/datastar-go/datastar"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// Server holds the app state.
type Server struct {
	store  *store.Store
	search *openverse.Client
	port   int
	tmpl   *template.Template
	// convert limits concurrent audio conversions (CPU heavy).
	convert chan struct{}
}

func New(st *store.Store, port int) (*Server, error) {
	s := &Server{store: st, search: openverse.New(), port: port, convert: make(chan struct{}, 2)}
	t, err := template.New("").Funcs(funcs).Funcs(template.FuncMap{"server": s.identity}).
		ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	s.tmpl = t
	return s, nil
}

// serverIdentity names this Ronron server in the pages: the computer it
// runs on, and the ID plushes remember it by.
type serverIdentity struct {
	Name string
	ID   string
}

func (s *Server) identity() serverIdentity {
	name, _ := os.Hostname()
	name, _, _ = strings.Cut(name, ".")
	if name == "" {
		name = "cet ordi"
	}
	return serverIdentity{Name: name, ID: s.store.ServerID()}
}

// Handler returns the HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	// Embedded files carry no date, so browsers would keep an old copy after
	// an update: make them check every time (it is all local, so it is cheap).
	files := http.StripPrefix("/static/", http.FileServerFS(static))
	mux.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	}))

	// API for plushes
	mux.HandleFunc("GET /api/ping", s.handlePing)
	mux.HandleFunc("GET /api/peluches/{id}/manifest", s.handleManifest)
	mux.HandleFunc("POST /api/peluches/{id}/synchro", s.handleSynced)
	mux.HandleFunc("POST /api/peluches/{id}/journal", s.handleJournal)
	mux.HandleFunc("GET /api/sons/{file}", s.handleSoundFile)

	// pages
	mux.HandleFunc("GET /{$}", s.pageHome)
	mux.HandleFunc("GET /peluche/{id}", s.pagePlush)
	mux.HandleFunc("GET /reglages", s.pageSettings)

	// live streams (one long-lived SSE per page)
	mux.HandleFunc("GET /sse/accueil", s.sseHome)
	mux.HandleFunc("GET /sse/peluche/{id}", s.ssePlush)
	mux.HandleFunc("GET /sse/reglages", s.sseSettings)

	// commands
	mux.HandleFunc("POST /peluche/{id}/nom", s.cmdRename)
	mux.HandleFunc("POST /peluche/{id}/reglages", s.cmdSettings)
	mux.HandleFunc("POST /peluche/{id}/couleur", s.cmdColor)
	mux.HandleFunc("POST /peluche/{id}/sons/{sid}/deplacer", s.cmdMove)
	mux.HandleFunc("DELETE /peluche/{id}/sons/{sid}", s.cmdDeleteSound)
	mux.HandleFunc("POST /peluche/{id}/sons/{sid}/cocon", s.cmdCocon)
	mux.HandleFunc("POST /peluche/{id}/sons/{sid}/sansdodo", s.cmdNoNap)
	mux.HandleFunc("POST /peluche/{id}/ajout", s.cmdUpload)
	mux.HandleFunc("POST /peluche/{id}/internet/recherche", s.cmdSearch)
	mux.HandleFunc("POST /peluche/{id}/internet/ajout/{oid}", s.cmdSearchAdd)
	mux.HandleFunc("POST /peluche/{id}/{slot}/bascule", s.cmdToggleSlot)
	mux.HandleFunc("DELETE /peluche/{id}/{slot}", s.cmdDeleteSlot)
	mux.HandleFunc("GET /peluche/{id}/siestes", s.cmdTimeline)
	mux.HandleFunc("POST /peluche/{id}/liberer", s.cmdRelease)
	mux.HandleFunc("POST /peluche/{id}/garder", s.cmdKeep)
	mux.HandleFunc("DELETE /peluche/{id}", s.cmdForget)

	return mux
}

// StartDiscovery runs the UDP discovery responder in the background.
func (s *Server) StartDiscovery(ctx context.Context) { go s.discovery(ctx) }

// render executes a named template into a string.
func (s *Server) render(name string, data any) (string, error) {
	var b bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&b, name, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

func (s *Server) page(w http.ResponseWriter, name string, data any) {
	html, err := s.render(name, data)
	if err != nil {
		log.Printf("template %s : %v", name, err)
		http.Error(w, "erreur interne", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, html)
}

// stream keeps an SSE open and re-renders the live parts of a page every
// time the store changes (and periodically, for relative times). Morphing
// makes this cheap: only what changed is touched in the DOM.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, render func(sse *datastar.ServerSentEventGenerator) error) {
	sse := datastar.NewSSE(w, r)
	changes, unsubscribe := s.store.Subscribe()
	defer unsubscribe()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		if err := render(sse); err != nil {
			log.Printf("rendu : %v", err)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-changes:
		case <-tick.C:
		}
	}
}
