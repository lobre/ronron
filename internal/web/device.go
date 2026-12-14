package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lobre/ronron/internal/store"
)

// DiscoveryPort is the UDP port the plush broadcasts "RONRON?" to.
const DiscoveryPort = 41234

// handlePing lets a plush check that a remembered address still answers,
// and that it is still its own server: "ronron <server id>".
func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprint(w, "ronron ", s.store.ServerID())
}

// handleManifest registers the plush if needed and returns what it must hold.
func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	id, ok := store.NormalizeID(r.PathValue("id"))
	if !ok {
		http.Error(w, "identifiant invalide", http.StatusBadRequest)
		return
	}
	// Released from the page: tell the plush it is free, then forget it.
	if p, ok := s.store.Plush(id); ok && p.Releasing() {
		if err := s.store.Delete(id); err != nil {
			log.Printf("peluche %s : %v", id, err)
		}
		log.Printf("peluche %s libérée", id)
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusGone)
		fmt.Fprint(w, "libre")
		return
	}
	info := store.DeviceInfo{
		Battery:  -1,
		Firmware: r.Header.Get("X-Ronron-Firmware"),
		Version:  r.Header.Get("X-Ronron-Version"),
	}
	if b, err := strconv.Atoi(r.Header.Get("X-Ronron-Batterie")); err == nil && b >= 0 && b <= 100 {
		info.Battery = b
	}
	if wifis, ok := r.Header["X-Ronron-Wifi"]; ok {
		info.Reported = true
		for _, w := range strings.Split(strings.Join(wifis, ","), ",") {
			if w, err := url.PathUnescape(w); err == nil && w != "" {
				info.Wifis = append(info.Wifis, w)
			}
		}
		info.Network, _ = url.PathUnescape(r.Header.Get("X-Ronron-Reseau"))
		info.ServerOf = r.Header.Get("X-Ronron-Serveur")
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		info.IP = host
	}
	p, err := s.store.Seen(id, info)
	if err != nil {
		log.Printf("peluche %s : %v", id, err)
	}
	// The plush sets its clock from this, to date its naps and wakes.
	w.Header().Set("X-Ronron-Heure", strconv.FormatInt(time.Now().Unix(), 10))
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(store.BuildManifest(&p))
}

// handleJournal receives what the plush noted since its last sync: one
// event per line, "<unix time> <kind>": S nap, R wake, E pressed, O asleep for
// good, X cut. Replies 204 once
// stored: only then does the plush forget them.
func (s *Server) handleJournal(w http.ResponseWriter, r *http.Request) {
	id, ok := store.NormalizeID(r.PathValue("id"))
	if !ok {
		http.Error(w, "identifiant invalide", http.StatusBadRequest)
		return
	}
	kinds := map[string]string{"S": store.EventNap, "R": store.EventWake, "E": store.EventPress,
		"O": store.EventSleep, "X": store.EventCut}
	// Dates outside of these are a clock gone wrong.
	oldest, newest := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), time.Now().Add(24*time.Hour)
	var evs []store.Event
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	for _, line := range strings.Split(string(body), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		sec, err := strconv.ParseInt(f[0], 10, 64)
		kind, known := kinds[f[1]]
		at := time.Unix(sec, 0)
		if err != nil || !known || at.Before(oldest) || at.After(newest) {
			continue
		}
		evs = append(evs, store.Event{At: at, Kind: kind})
	}
	added, err := s.store.AddEvents(id, evs)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	log.Printf("peluche %s : %d événement(s) reçu(s), %d nouveau(x)", id, len(evs), added)
	w.WriteHeader(http.StatusNoContent)
}

// handleSynced is called by the plush once it holds every file of a
// manifest version.
func (s *Server) handleSynced(w http.ResponseWriter, r *http.Request) {
	id, ok := store.NormalizeID(r.PathValue("id"))
	version := r.URL.Query().Get("version")
	if !ok || version == "" {
		http.Error(w, "requête invalide", http.StatusBadRequest)
		return
	}
	if err := s.store.Synced(id, version); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSoundFile serves a converted MP3, to the plush and to the UI player.
func (s *Server) handleSoundFile(w http.ResponseWriter, r *http.Request) {
	hash, ok := strings.CutSuffix(r.PathValue("file"), ".mp3")
	if !ok || len(hash) != 32 || strings.Trim(hash, "0123456789abcdef") != "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, s.store.SoundPath(hash))
}

// discovery answers "RONRON?" broadcasts with "RONRON <http port> <server id>".
func (s *Server) discovery(ctx context.Context) {
	conn, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", DiscoveryPort))
	if err != nil {
		log.Printf("découverte UDP indisponible (port %d) : %v", DiscoveryPort, err)
		return
	}
	go func() {
		<-ctx.Done()
		conn.Close()
	}()
	buf := make([]byte, 64)
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		if bytes.HasPrefix(buf[:n], []byte("RONRON?")) {
			conn.WriteTo(fmt.Appendf(nil, "RONRON %d %s", s.port, s.store.ServerID()), addr)
		}
	}
}
