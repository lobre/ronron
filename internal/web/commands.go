package web

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lobre/ronron/internal/audio"
	"github.com/lobre/ronron/internal/openverse"
	"github.com/lobre/ronron/internal/store"
	"github.com/starfederation/datastar-go/datastar"
)

// MaxUpload bounds one upload request.
const MaxUpload = 300 << 20

func toast(sse *datastar.ServerSentEventGenerator, kind, msg string) {
	face := "🧸"
	if kind == "error" {
		face = "🙈"
	}
	html := fmt.Sprintf(`<div class="toast %s" role="status" data-init__delay.6s="el.remove()"><span class="toast-face">%s</span><span>%s</span></div>`,
		kind, face, template.HTMLEscapeString(msg))
	sse.PatchElements(html, datastar.WithSelectorID("toasts"), datastar.WithModeAppend())
}

// done closes the "add a sound" dialog and resets its forms.
func done(sse *datastar.ServerSentEventGenerator) {
	sse.ExecuteScript("window.ronronDone && window.ronronDone()")
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	toast(datastar.NewSSE(w, r), "error", err.Error())
}

func (s *Server) cmdRename(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.FormValue("nom"))
	if name == "" {
		fail(w, r, errors.New("le nom ne peut pas être vide"))
		return
	}
	if len([]rune(name)) > 40 {
		name = string([]rune(name)[:40])
	}
	if err := s.store.Update(r.PathValue("id"), func(p *store.Plush) error {
		p.Name = name
		return nil
	}); err != nil {
		fail(w, r, err)
		return
	}
	toast(datastar.NewSSE(w, r), "ok", "Joli nom !")
}

func (s *Server) cmdColor(w http.ResponseWriter, r *http.Request) {
	c := r.FormValue("couleur")
	if !slices.Contains(store.Colors, c) {
		fail(w, r, errors.New("couleur inconnue"))
		return
	}
	if err := s.store.Update(r.PathValue("id"), func(p *store.Plush) error {
		p.Color = c
		return nil
	}); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) cmdSettings(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	// Disabled fields are not sent: keep their current value.
	err := s.store.Update(r.PathValue("id"), func(p *store.Plush) error {
		set := &p.Settings
		num := func(k string, cur int) int {
			if n, err := strconv.Atoi(r.FormValue(k)); err == nil {
				return n
			}
			return cur
		}
		if m := r.FormValue("mode"); m == store.ModeOrder || m == store.ModeRandom {
			set.Mode = m
		}
		set.PauseAfter = max(0, min(240, num("pause", set.PauseAfter)))
		set.ShutdownAfter = max(1, min(240, num("extinction", set.ShutdownAfter)))
		set.IdleOff = max(1, min(60, num("inactif", set.IdleOff)))
		if b := r.FormValue("bruit"); store.ValidNoise(b) {
			set.NoiseWake = b
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	toast(datastar.NewSSE(w, r), "ok", "C'est noté !")
}

func (s *Server) cmdMove(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("sid")
	to, err := strconv.Atoi(r.URL.Query().Get("vers"))
	if err != nil {
		fail(w, r, errors.New("position invalide"))
		return
	}
	err = s.store.Update(r.PathValue("id"), func(p *store.Plush) error {
		from := -1
		for i, snd := range p.Sounds {
			if snd.ID == sid {
				from = i
			}
		}
		if from < 0 {
			return errors.New("son introuvable")
		}
		to = max(0, min(len(p.Sounds)-1, to))
		snd := p.Sounds[from]
		list := append(p.Sounds[:from:from], p.Sounds[from+1:]...)
		list = append(list[:to], append([]store.Sound{snd}, list[to:]...)...)
		p.Sounds = list
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) cmdDeleteSound(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("sid")
	var title string
	err := s.store.Update(r.PathValue("id"), func(p *store.Plush) error {
		for i, snd := range p.Sounds {
			if snd.ID == sid {
				title = snd.Title
				p.Sounds = append(p.Sounds[:i], p.Sounds[i+1:]...)
				return nil
			}
		}
		return errors.New("son introuvable")
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	toast(datastar.NewSSE(w, r), "ok", fmt.Sprintf("« %s » est parti", title))
}

// cmdCocon makes a sound of the list loop on itself, or not.
func (s *Server) cmdCocon(w http.ResponseWriter, r *http.Request) {
	s.toggleSound(w, r, func(snd *store.Sound) *bool { return &snd.Cocon },
		"🔁 « %s » tourne en boucle", "« %s » ne tourne plus en boucle")
}

// cmdNoNap keeps the plush from pausing by itself on a sound, or not.
func (s *Server) cmdNoNap(w http.ResponseWriter, r *http.Request) {
	s.toggleSound(w, r, func(snd *store.Sound) *bool { return &snd.NoNap },
		"☀️ Pas de dodo sur « %s »", "« %s » peut de nouveau mener au dodo")
}

// toggleSound flips one flag of a sound. A sound with a flag leaves the
// flowing loop; with none, it joins it again, which the message says.
func (s *Server) toggleSound(w http.ResponseWriter, r *http.Request, flag func(*store.Sound) *bool, onMsg, offMsg string) {
	sid := r.PathValue("sid")
	var snd store.Sound
	err := s.store.Update(r.PathValue("id"), func(p *store.Plush) error {
		for i := range p.Sounds {
			if p.Sounds[i].ID == sid {
				f := flag(&p.Sounds[i])
				*f = !*f
				snd = p.Sounds[i]
				return nil
			}
		}
		return errors.New("son introuvable")
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	msg := fmt.Sprintf(offMsg, snd.Title)
	switch {
	case *flag(&snd):
		msg = fmt.Sprintf(onMsg, snd.Title)
	case !snd.Special():
		msg = fmt.Sprintf("« %s » rejoint la ronde", snd.Title)
	}
	toast(datastar.NewSSE(w, r), "ok", msg)
}

func parseSlot(v string) (store.Slot, bool) {
	switch store.Slot(v) {
	case store.SlotList, "":
		return store.SlotList, true
	case store.SlotWelcome:
		return store.SlotWelcome, true
	case store.SlotGoodbye:
		return store.SlotGoodbye, true
	}
	return "", false
}

// addConverted converts r and attaches it; it reports a user-facing error.
func (s *Server) addConverted(ctx context.Context, id string, slot store.Slot, r io.Reader, snd store.Sound) (*store.Sound, error) {
	select {
	case s.convert <- struct{}{}:
		defer func() { <-s.convert }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	start := time.Now()
	res, err := audio.Convert(r)
	if err != nil {
		return nil, err
	}
	log.Printf("converti « %s » : %s, %s en %s", snd.Title, humanDuration(res.Duration), humanSize(int64(len(res.MP3))), time.Since(start).Round(time.Millisecond))
	snd.Duration = res.Duration
	if err := s.store.AddSound(id, slot, res.MP3, snd); err != nil {
		if errors.Is(err, store.ErrQuota) {
			p, _ := s.store.Plush(id)
			return nil, fmt.Errorf("« %s » ne rentre pas : il fait %s et il reste %s", snd.Title, humanSize(int64(len(res.MP3))), humanSize(p.Free()))
		}
		return nil, err
	}
	return &snd, nil
}

func (s *Server) cmdUpload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	r.Body = http.MaxBytesReader(w, r.Body, MaxUpload)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		fail(w, r, errors.New("envoi impossible (fichier trop gros ?)"))
		return
	}
	defer r.MultipartForm.RemoveAll()
	slot, ok := parseSlot(r.FormValue("slot"))
	if !ok {
		fail(w, r, errors.New("destination invalide"))
		return
	}
	files := r.MultipartForm.File["fichier"]
	sse := datastar.NewSSE(w, r)
	if len(files) == 0 {
		toast(sse, "error", "Aucun fichier choisi")
		return
	}
	source := store.SourceFile
	if r.FormValue("source") == store.SourceRecording {
		source = store.SourceRecording
	}
	added := 0
	for _, fh := range files {
		title := strings.TrimSpace(r.FormValue("titre"))
		if title == "" || len(files) > 1 {
			title = strings.TrimSuffix(fh.Filename, filepath.Ext(fh.Filename))
		}
		f, err := fh.Open()
		if err != nil {
			toast(sse, "error", err.Error())
			continue
		}
		_, err = s.addConverted(r.Context(), id, slot, f, store.Sound{Title: title, Source: source})
		f.Close()
		if err != nil {
			toast(sse, "error", fmt.Sprintf("%s : %v", fh.Filename, err))
			if errors.Is(err, store.ErrNotFound) {
				return
			}
			continue
		}
		added++
		toast(sse, "ok", fmt.Sprintf("Miam ! « %s » est dans mon ventre", title))
	}
	if added > 0 {
		done(sse)
	}
}

// --- Internet search (Openverse) ---

type netResult struct {
	openverse.Sound
	Estimated int64
	Fits      bool
}

type netData struct {
	ID      string
	Query   string
	Kind    string
	Page    int
	More    bool
	Results []netResult
	Error   string
}

func (s *Server) cmdSearch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := strings.TrimSpace(r.FormValue("q"))
	kind := openverse.Kind(r.FormValue("type"))
	if kind != openverse.Music && kind != openverse.Noises {
		kind = openverse.All
	}
	page, _ := strconv.Atoi(r.FormValue("page"))
	page = max(page, 1)
	data := netData{ID: id, Query: q, Kind: string(kind), Page: page}
	sse := datastar.NewSSE(w, r)
	if q == "" {
		data.Error = "Tape un mot à chercher, par exemple « berceuse » ou « pluie »."
	} else {
		p, _ := s.store.Plush(id)
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		results, count, err := s.search.Search(ctx, q, kind, page)
		if err != nil {
			data.Error = err.Error()
		}
		data.More = page*openverse.PageSize < count
		for _, res := range results {
			est := audio.EstimateSize(res.Seconds())
			data.Results = append(data.Results, netResult{Sound: res, Estimated: est, Fits: res.Duration > 0 && est <= p.Free()})
		}
	}
	html, err := s.render("net-results", data)
	if err != nil {
		log.Print(err)
		return
	}
	sse.PatchElements(html)
}

func (s *Server) cmdSearchAdd(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	slot, ok := parseSlot(r.URL.Query().Get("slot"))
	if !ok {
		fail(w, r, errors.New("destination invalide"))
		return
	}
	sse := datastar.NewSSE(w, r)
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	snd, err := s.search.Get(ctx, r.PathValue("oid"))
	if err != nil {
		toast(sse, "error", err.Error())
		return
	}
	body, err := s.search.Download(ctx, snd)
	if err != nil {
		toast(sse, "error", err.Error())
		return
	}
	defer body.Close()
	title := strings.TrimSuffix(snd.Title, filepath.Ext(snd.Title))
	if _, err := s.addConverted(ctx, id, slot, body, store.Sound{Title: title, Author: snd.Creator, Source: store.SourceInternet}); err != nil {
		toast(sse, "error", err.Error())
		return
	}
	toast(sse, "ok", fmt.Sprintf("Miam ! « %s » est dans mon ventre", title))
	done(sse)
}

// --- welcome / goodbye ---

func (s *Server) cmdToggleSlot(w http.ResponseWriter, r *http.Request) {
	slot, ok := parseSlot(r.PathValue("slot"))
	if !ok || slot == store.SlotList {
		http.NotFound(w, r)
		return
	}
	err := s.store.Update(r.PathValue("id"), func(p *store.Plush) error {
		if slot == store.SlotWelcome {
			p.WelcomeOn = !p.WelcomeOn
		} else {
			p.GoodbyeOn = !p.GoodbyeOn
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) cmdDeleteSlot(w http.ResponseWriter, r *http.Request) {
	slot, ok := parseSlot(r.PathValue("slot"))
	if !ok || slot == store.SlotList {
		http.NotFound(w, r)
		return
	}
	err := s.store.Update(r.PathValue("id"), func(p *store.Plush) error {
		if slot == store.SlotWelcome {
			p.Welcome = nil
		} else {
			p.Goodbye = nil
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	toast(datastar.NewSSE(w, r), "ok", "Son supprimé")
}

// cmdRelease asks the plush to free itself at its next start: it erases its
// sounds and settings, and may join another Ronron server.
func (s *Server) cmdRelease(w http.ResponseWriter, r *http.Request) {
	err := s.store.Update(r.PathValue("id"), func(p *store.Plush) error {
		p.ReleaseAsked = time.Now()
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	toast(datastar.NewSSE(w, r), "ok", "🕊️ C'est noté : elle sera libérée à son prochain démarrage")
}

// cmdKeep cancels a release that the plush has not heard yet.
func (s *Server) cmdKeep(w http.ResponseWriter, r *http.Request) {
	err := s.store.Update(r.PathValue("id"), func(p *store.Plush) error {
		p.ReleaseAsked = time.Time{}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	toast(datastar.NewSSE(w, r), "ok", "Elle reste ici 💚")
}

// cmdForget erases the plush right away, without waiting for it: for one
// that will never come back. If it does, it comes back as a new plush.
func (s *Server) cmdForget(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Delete(r.PathValue("id")); err != nil {
		fail(w, r, err)
		return
	}
	datastar.NewSSE(w, r).Redirect("/")
}
