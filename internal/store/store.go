// Package store keeps the plushes and their sounds on disk,
// under a single data directory, and notifies listeners on every change.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Quota is the space available for sounds on one plush (welcome and
// goodbye sounds included). Centralized here; to be confirmed with the
// firmware partition table.
const Quota int64 = 5 * 1024 * 1024

// Sound sources.
const (
	SourceFile      = "fichier"
	SourceInternet  = "internet" // found through Openverse
	SourceRecording = "enregistrement"
)

// Playback modes.
const (
	ModeOrder  = "ordre"
	ModeRandom = "aleatoire"
)

// Noise wake levels: how loud a noise must be, above the room's background,
// to bring the music back during the standby.
const (
	NoiseOff    = "non"
	NoiseBig    = "gros"  // only loud noises
	NoiseMedium = "moyen" // a cry, a call
	NoiseSmall  = "petit" // smaller noises too
)

// ValidNoise reports whether v is a noise wake level.
func ValidNoise(v string) bool {
	return v == NoiseOff || v == NoiseBig || v == NoiseMedium || v == NoiseSmall
}

// normalizeNoise maps the values of earlier versions.
func normalizeNoise(v string) string {
	switch {
	case ValidNoise(v):
		return v
	case v == "peu":
		return NoiseBig
	}
	return NoiseMedium
}

// Colors a plush can be drawn in, in the UI.
var Colors = []string{"miel", "rose", "menthe", "lilas", "ciel", "nuage"}

// Sound is one converted MP3 attached to a plush.
type Sound struct {
	ID       string    `json:"id"`
	Hash     string    `json:"hash"`
	Title    string    `json:"titre"`
	Author   string    `json:"auteur,omitempty"`
	Source   string    `json:"source"`
	Size     int64     `json:"taille"`
	Duration float64   `json:"duree"`
	Added    time.Time `json:"ajout"`
	// Cocon: the sound loops on itself, and never comes up by itself (only
	// a double click on the plush's big button reaches it).
	Cocon bool `json:"cocon,omitempty"`
	// NoNap: no automatic pause while it plays (a nursery rhyme to listen
	// to). It never comes up by itself either; without Cocon it plays once,
	// then the plush pauses.
	NoNap bool `json:"sans_dodo,omitempty"`
}

// Special: chosen on purpose on the plush, never in the flowing loop.
func (s Sound) Special() bool { return s.Cocon || s.NoNap }

// Settings are sent to the plush at every boot.
type Settings struct {
	Mode          string `json:"mode"`
	PauseAfter    int    `json:"pause_apres_min"`      // 0 = disabled
	ShutdownAfter int    `json:"extinction_apres_min"` // listening after the automatic pause: the nap
	NoiseWake     string `json:"relance_bruit"`
	// IdleOff turns the plush off when nothing happens: paused by hand, no
	// sounds, the mic screen. Short, unlike the nap.
	IdleOff int `json:"inactif_apres_min"`
}

// DefaultSettings are applied to a new plush.
func DefaultSettings() Settings {
	return Settings{Mode: ModeOrder, PauseAfter: 5, ShutdownAfter: 10, NoiseWake: NoiseMedium, IdleOff: 1}
}

// Plush is one device, identified by its MAC address.
type Plush struct {
	ID        string   `json:"id"`
	Name      string   `json:"nom"`
	Color     string   `json:"couleur"`
	Sounds    []Sound  `json:"sons"`
	Welcome   *Sound   `json:"accueil,omitempty"`
	WelcomeOn bool     `json:"accueil_actif"`
	Goodbye   *Sound   `json:"sortie,omitempty"`
	GoodbyeOn bool     `json:"sortie_actif"`
	Settings  Settings `json:"reglages"`

	Created  time.Time `json:"creation"`
	LastSeen time.Time `json:"vu,omitempty"`
	LastIP   string    `json:"ip,omitempty"`
	Battery  int       `json:"batterie"` // -1 = unknown
	Firmware string    `json:"firmware,omitempty"`
	// SyncedVersion is the manifest version the plush last downloaded.
	SyncedVersion string `json:"version_synchro,omitempty"`

	// What the plush said about itself at its last sync, for its page.
	Wifis    []string `json:"wifis,omitempty"`   // remembered networks, most recent first
	Network  string   `json:"reseau,omitempty"`  // the one it used
	ServerOf string   `json:"serveur,omitempty"` // ID of the server it adopted

	// ReleaseAsked is set when someone asked to release the plush. The plush
	// only hears it at its next start: until then it stays listed, waiting.
	ReleaseAsked time.Time `json:"liberation,omitempty"`
}

// Releasing tells whether the plush is waiting to be released.
// (A value receiver, so templates can call it.)
func (p Plush) Releasing() bool { return !p.ReleaseAsked.IsZero() }

// Used returns the bytes the plush's sounds take, welcome and goodbye included.
func (p *Plush) Used() int64 {
	var n int64
	for _, s := range p.Sounds {
		n += s.Size
	}
	if p.Welcome != nil {
		n += p.Welcome.Size
	}
	if p.Goodbye != nil {
		n += p.Goodbye.Size
	}
	return n
}

// Free returns the bytes still available.
func (p *Plush) Free() int64 { return max(0, Quota-p.Used()) }

// TotalDuration of the playlist (welcome and goodbye excluded).
func (p *Plush) TotalDuration() float64 {
	var d float64
	for _, s := range p.Sounds {
		d += s.Duration
	}
	return d
}

// Store is safe for concurrent use. Readers get deep copies.
type Store struct {
	dir string
	id  string // this server's identity, kept across restarts

	mu      sync.Mutex
	plushes map[string]*Plush

	subMu sync.Mutex
	subs  map[chan struct{}]struct{}
}

var ErrQuota = errors.New("pas assez de place sur la peluche")
var ErrNotFound = errors.New("peluche introuvable")

// Open loads (or creates) the data directory.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, plushes: map[string]*Plush{}, subs: map[chan struct{}]struct{}{}}
	for _, d := range []string{dir, s.soundsDir(), s.plushDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	entries, err := os.ReadDir(s.plushDir())
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.plushDir(), e.Name()))
		if err != nil {
			return nil, err
		}
		var p Plush
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		p.Settings.NoiseWake = normalizeNoise(p.Settings.NoiseWake)
		if p.Settings.IdleOff <= 0 {
			p.Settings.IdleOff = DefaultSettings().IdleOff // saved before the setting existed
		}
		s.plushes[p.ID] = &p
	}
	if s.id, err = loadServerID(filepath.Join(dir, "serveur-id")); err != nil {
		return nil, err
	}
	return s, nil
}

// loadServerID reads this server's identity, or creates it. A plush
// remembers the identity of the server it belongs to, so that another
// Ronron on the same network never takes it over.
func loadServerID(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(b)); len(id) == 12 {
			return id, nil
		}
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b)
	return id, os.WriteFile(path, []byte(id+"\n"), 0o644)
}

// ServerID is this server's identity, sent to the plushes.
func (s *Store) ServerID() string { return s.id }

func (s *Store) Dir() string       { return s.dir }
func (s *Store) soundsDir() string { return filepath.Join(s.dir, "sons") }
func (s *Store) plushDir() string  { return filepath.Join(s.dir, "peluches") }
func (s *Store) SoundPath(hash string) string {
	return filepath.Join(s.soundsDir(), hash+".mp3")
}

// Subscribe returns a channel notified (coalesced) after every change.
func (s *Store) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.subMu.Lock()
	s.subs[ch] = struct{}{}
	s.subMu.Unlock()
	return ch, func() {
		s.subMu.Lock()
		delete(s.subs, ch)
		s.subMu.Unlock()
	}
}

func (s *Store) notify() {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// --- plush reads ---

// Plushes returns all plushes, oldest first.
func (s *Store) Plushes() []Plush {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Plush, 0, len(s.plushes))
	for _, p := range s.plushes {
		out = append(out, clone(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

func (s *Store) Plush(id string) (Plush, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.plushes[id]
	if !ok {
		return Plush{}, false
	}
	return clone(p), true
}

// --- plush writes ---

var macRe = regexp.MustCompile(`^[0-9a-f]{12}$`)

// NormalizeID turns "AA:BB:CC:DD:EE:FF" into "aabbccddeeff".
func NormalizeID(mac string) (string, bool) {
	id := strings.ToLower(strings.NewReplacer(":", "", "-", "").Replace(mac))
	return id, macRe.MatchString(id)
}

// DeviceInfo is what the plush reports when it fetches its manifest.
type DeviceInfo struct {
	IP       string
	Battery  int // -1 if not reported
	Firmware string
	Version  string // manifest version the plush holds, "" if none
	// Reported reports whether the fields below were sent: older firmware
	// does not, and then what is known stays.
	Reported bool
	Wifis    []string
	Network  string
	ServerOf string
}

// Seen registers the plush if new and records the device info, including
// the manifest version it currently holds.
func (s *Store) Seen(id string, info DeviceInfo) (Plush, error) {
	s.mu.Lock()
	p, ok := s.plushes[id]
	if !ok {
		p = &Plush{
			ID:        id,
			Name:      s.nextNameLocked(),
			Color:     Colors[len(s.plushes)%len(Colors)],
			Sounds:    []Sound{},
			WelcomeOn: true,
			GoodbyeOn: true,
			Settings:  DefaultSettings(),
			Created:   time.Now(),
			Battery:   -1,
		}
		s.plushes[id] = p
	}
	p.LastSeen = time.Now()
	p.LastIP = info.IP
	if info.Battery >= 0 {
		p.Battery = info.Battery
	}
	if info.Firmware != "" {
		p.Firmware = info.Firmware
	}
	p.SyncedVersion = info.Version
	if info.Reported {
		p.Wifis, p.Network, p.ServerOf = info.Wifis, info.Network, info.ServerOf
	}
	err := s.savePlushLocked(p)
	out := clone(p)
	s.mu.Unlock()
	s.notify()
	return out, err
}

// Synced records that the plush now holds the given manifest version.
func (s *Store) Synced(id, version string) error {
	s.mu.Lock()
	p, ok := s.plushes[id]
	if !ok {
		s.mu.Unlock()
		return ErrNotFound
	}
	p.SyncedVersion = version
	p.LastSeen = time.Now()
	err := s.savePlushLocked(p)
	s.mu.Unlock()
	s.notify()
	return err
}

func (s *Store) nextNameLocked() string {
	used := map[string]bool{}
	for _, p := range s.plushes {
		used[p.Name] = true
	}
	for i := 1; ; i++ {
		n := fmt.Sprintf("Peluche %d", i)
		if !used[n] {
			return n
		}
	}
}

// Update applies fn to the plush under lock, then saves and notifies.
func (s *Store) Update(id string, fn func(p *Plush) error) error {
	s.mu.Lock()
	p, ok := s.plushes[id]
	if !ok {
		s.mu.Unlock()
		return ErrNotFound
	}
	backup := clone(p)
	if err := fn(p); err != nil {
		*p = backup
		s.mu.Unlock()
		return err
	}
	err := s.savePlushLocked(p)
	s.mu.Unlock()
	s.gc()
	s.notify()
	return err
}

// Delete forgets a plush.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	delete(s.plushes, id)
	err := os.Remove(filepath.Join(s.plushDir(), id+".json"))
	s.deleteJournal(id)
	s.mu.Unlock()
	s.gc()
	s.notify()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Slot says where a new sound goes.
type Slot string

const (
	SlotList    Slot = "liste"
	SlotWelcome Slot = "accueil"
	SlotGoodbye Slot = "sortie"
)

// AddSound stores the MP3 and attaches it to the plush, enforcing the quota.
func (s *Store) AddSound(id string, slot Slot, mp3 []byte, snd Sound) error {
	sum := sha256.Sum256(mp3)
	snd.Hash = hex.EncodeToString(sum[:16])
	snd.Size = int64(len(mp3))
	snd.ID = newID()
	snd.Added = time.Now()
	if strings.TrimSpace(snd.Title) == "" {
		snd.Title = "Sans titre"
	}

	path := s.SoundPath(snd.Hash)
	if _, err := os.Stat(path); err != nil {
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, mp3, 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, path); err != nil {
			return err
		}
	}
	return s.Update(id, func(p *Plush) error {
		used := p.Used()
		switch slot {
		case SlotWelcome:
			if p.Welcome != nil {
				used -= p.Welcome.Size
			}
		case SlotGoodbye:
			if p.Goodbye != nil {
				used -= p.Goodbye.Size
			}
		}
		if used+snd.Size > Quota {
			return ErrQuota
		}
		switch slot {
		case SlotWelcome:
			p.Welcome, p.WelcomeOn = &snd, true
		case SlotGoodbye:
			p.Goodbye, p.GoodbyeOn = &snd, true
		default:
			p.Sounds = append(p.Sounds, snd)
		}
		return nil
	})
}

// gc removes sound files no plush references anymore.
func (s *Store) gc() {
	s.mu.Lock()
	keep := map[string]bool{}
	for _, p := range s.plushes {
		for _, snd := range p.Sounds {
			keep[snd.Hash] = true
		}
		if p.Welcome != nil {
			keep[p.Welcome.Hash] = true
		}
		if p.Goodbye != nil {
			keep[p.Goodbye.Hash] = true
		}
	}
	s.mu.Unlock()
	entries, _ := os.ReadDir(s.soundsDir())
	for _, e := range entries {
		hash, ok := strings.CutSuffix(e.Name(), ".mp3")
		// skip fresh files: they may be about to be attached by AddSound
		if info, err := e.Info(); err != nil || time.Since(info.ModTime()) < time.Minute {
			continue
		}
		if ok && !keep[hash] {
			os.Remove(filepath.Join(s.soundsDir(), e.Name()))
		}
	}
}

func (s *Store) savePlushLocked(p *Plush) error {
	return writeJSON(filepath.Join(s.plushDir(), p.ID+".json"), p)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func clone(p *Plush) Plush {
	c := *p
	c.Sounds = append([]Sound{}, p.Sounds...)
	c.Wifis = append([]string(nil), p.Wifis...)
	if p.Welcome != nil {
		w := *p.Welcome
		c.Welcome = &w
	}
	if p.Goodbye != nil {
		g := *p.Goodbye
		c.Goodbye = &g
	}
	return c
}

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}
