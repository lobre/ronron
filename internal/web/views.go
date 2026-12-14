package web

import (
	"fmt"
	"html/template"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/lobre/ronron/internal/audio"
	"github.com/lobre/ronron/internal/store"
	"github.com/starfederation/datastar-go/datastar"
)

var funcs = template.FuncMap{
	"size":  humanSize,
	"dur":   humanDuration,
	"ago":   ago,
	"add":   func(a, b int) int { return a + b },
	"mul":   func(a, b int) int { return a * b },
	"quota": func() int64 { return store.Quota },
	"seq": func(n int) []int {
		s := make([]int, n)
		for i := range s {
			s[i] = i + 1
		}
		return s
	},
	"pauseOptions":    func() []int { return []int{0, 1, 5, 15, 30, 45, 60} },
	"colors":          func() []string { return store.Colors },
	"tint":            func(i int) int { return i % 6 },
	"wobble":          wobble,
	"emoji":           emoji,
	"battery":         batteryIcon,
	"suggestions":     func() []suggestion { return suggestions },
	"shutdownOptions": func() []int { return []int{1, 5, 10, 20, 30} },
	"idleOptions":     func() []int { return []int{1, 2, 5, 10, 15} },
}

// suggestion is a ready-made search: a French label, and the words that
// find the most in Openverse (often English ones).
type suggestion struct {
	Label, Query, Kind string
}

var suggestions = []suggestion{
	{"🌙 Berceuses", "lullaby", "musique"},
	{"🎵 Comptines", "comptine", ""},
	{"🎁 Boîte à musique", "music box", ""},
	{"🎹 Piano doux", "calm piano", "musique"},
	{"🌧️ Pluie", "rain", "bruits"},
	{"🌊 Vagues", "ocean waves", "bruits"},
	{"🐦 Oiseaux", "birds", "bruits"},
	{"🐱 Chat qui ronronne", "cat purring", "bruits"},
	{"🌲 Forêt la nuit", "forest night", "bruits"},
}

func humanSize(n int64) string {
	switch {
	case n >= 1024*1024:
		mo := strings.Replace(fmt.Sprintf("%.1f", float64(n)/1024/1024), ".", ",", 1)
		return strings.TrimSuffix(mo, ",0") + " Mo"
	case n >= 1024:
		return fmt.Sprintf("%d Ko", n/1024)
	}
	return fmt.Sprintf("%d o", n)
}

func humanDuration(sec float64) string {
	t := int(math.Round(sec))
	switch {
	case t < 60:
		return fmt.Sprintf("%d s", t)
	case t%60 == 0:
		return fmt.Sprintf("%d min", t/60)
	}
	return fmt.Sprintf("%d min %02d s", t/60, t%60)
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "jamais"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "à l'instant"
	case d < time.Hour:
		return fmt.Sprintf("il y a %d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("il y a %d h", int(d.Hours()))
	case d < 48*time.Hour:
		return "hier"
	}
	return "le " + t.Format("02/01/2006")
}

var emojis = []rune("🎵🎶🌙⭐🐦🌊🐱🎹🌈🫧🐳🍃🦊🐻🌸🎈🐝🦉🌻🐢")

// emoji picks a stable, playful emoji for a sound.
func emoji(hash string) string {
	if len(hash) < 2 {
		return "🎵"
	}
	n := int(hash[0])*31 + int(hash[1])
	return string(emojis[n%len(emojis)])
}

// wobble gives each pebble a small, stable tilt.
func wobble(hash string) int {
	if hash == "" {
		return 0
	}
	return int(hash[len(hash)-1])%7 - 3
}

func batteryIcon(b int) string {
	if b < 20 {
		return "🪫"
	}
	return "🔋"
}

// plushView adds what templates need to display a plush.
type plushView struct {
	store.Plush
	Used      int64
	Free      int64
	Pct       int
	Level     string // ok, warn, full
	UpToDate  bool
	Total     float64
	Remaining float64 // seconds of sound that still fit
	Extras    []extraView
	ColorName string
	BellyY    float64 // top of the liquid in the teddy's belly (SVG units)
}

// extraView is the welcome or goodbye sound card.
type extraView struct {
	PlushID string
	Slot    store.Slot
	Icon    string
	Label   string
	Help    string
	Sound   *store.Sound
	On      bool
}

func viewOf(p store.Plush) plushView {
	used := p.Used()
	pct := int(math.Round(float64(used) * 100 / float64(store.Quota)))
	level := "ok"
	switch {
	case pct >= 95:
		level = "full"
	case pct >= 80:
		level = "warn"
	}
	color := p.Color
	if color == "" {
		color = store.Colors[0]
	}
	// belly patch: circle at y=170, r=33 → spans 137..203
	fill := float64(pct)
	if pct > 0 {
		fill = max(fill, 6)
	}
	belly := 203 - 66*min(fill, 100)/100
	return plushView{
		ColorName: color,
		BellyY:    belly,
		Plush:     p,
		Used:      used,
		Free:      p.Free(),
		Pct:       min(pct, 100),
		Level:     level,
		UpToDate:  p.UpToDate(),
		Total:     p.TotalDuration(),
		Remaining: float64(p.Free()) / audio.BytesPerSecond,
		Extras: []extraView{
			{PlushID: p.ID, Slot: store.SlotWelcome, Icon: "☀️", Label: "Bonjour !", Sound: p.Welcome, On: p.WelcomeOn,
				Help: "Ce que je dis en me réveillant, avant la musique."},
			{PlushID: p.ID, Slot: store.SlotGoodbye, Icon: "🌙", Label: "Bonne nuit !", Sound: p.Goodbye, On: p.GoodbyeOn,
				Help: "Ce que je dis avant de m'endormir, quand on appuie 2 secondes sur mon gros bouton."},
		},
	}
}

// --- home ---

type homeData struct {
	Plushes []plushView
}

func (s *Server) homeData() homeData {
	d := homeData{}
	for _, p := range s.store.Plushes() {
		d.Plushes = append(d.Plushes, viewOf(p))
	}
	return d
}

func (s *Server) pageHome(w http.ResponseWriter, r *http.Request) {
	s.page(w, "home", s.homeData())
}

func (s *Server) sseHome(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, func(sse *datastar.ServerSentEventGenerator) error {
		html, err := s.render("home-live", s.homeData())
		if err != nil {
			return err
		}
		return sse.PatchElements(html)
	})
}

// --- plush ---

type plushData struct {
	P plushView
	T timelineView
}

func (s *Server) pagePlush(w http.ResponseWriter, r *http.Request) {
	p, ok := s.store.Plush(r.PathValue("id"))
	if !ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.page(w, "plush", plushData{P: viewOf(p), T: s.timelineFor(p.ID, 0, "")})
}

func (s *Server) ssePlush(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// The timeline is not in plush-live: redrawing it would bring someone
	// looking at an older week back to this one. It is redrawn only when the
	// plush has sent new events.
	events := len(s.store.Events(id))
	s.stream(w, r, func(sse *datastar.ServerSentEventGenerator) error {
		p, ok := s.store.Plush(id)
		if !ok {
			return sse.Redirect("/")
		}
		html, err := s.render("plush-live", plushData{P: viewOf(p)})
		if err != nil {
			return err
		}
		if err := sse.PatchElements(html); err != nil {
			return err
		}
		if n := len(s.store.Events(id)); n != events {
			events = n
			html, err := s.render("plush-siestes", s.timelineFor(id, 0, ""))
			if err != nil {
				return err
			}
			return sse.PatchElements(html)
		}
		return nil
	})
}

// --- settings ---

type settingsData struct {
	Port    int
	Addrs   []lanAddr
	DataDir string
}

func (s *Server) settingsData() settingsData {
	return settingsData{Port: s.port, Addrs: lanAddrs(), DataDir: s.store.Dir()}
}

func (s *Server) pageSettings(w http.ResponseWriter, r *http.Request) {
	s.page(w, "settings", s.settingsData())
}

func (s *Server) sseSettings(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, func(sse *datastar.ServerSentEventGenerator) error {
		html, err := s.render("settings-live", s.settingsData())
		if err != nil {
			return err
		}
		return sse.PatchElements(html)
	})
}

// lanAddr is an address of this computer on the local network, with how
// it is connected: "wifi", "cable", or "" when it cannot be told.
type lanAddr struct {
	IP   string
	Link string
}

// lanAddrs lists the IPv4 addresses of this computer on the local network.
func lanAddrs() []lanAddr {
	var out []lanAddr
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || virtual(ifc.Name) {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && ipn.IP.IsPrivate() {
				out = append(out, lanAddr{IP: ipn.IP.String(), Link: linkKind(ifc.Name)})
			}
		}
	}
	return out
}

// linkKind guesses whether an interface is Wi-Fi or a cable. Linux says it
// for sure; elsewhere only the name hints at it ("Wi-Fi", "Ethernet" on
// Windows). On macOS every interface is "en…": no guess there.
func linkKind(name string) string {
	if runtime.GOOS == "linux" {
		if _, err := os.Stat(filepath.Join("/sys/class/net", name, "wireless")); err == nil {
			return "wifi"
		}
		if _, err := os.Stat(filepath.Join("/sys/class/net", name, "device")); err == nil {
			return "cable" // a real card or adapter that is not wireless
		}
		return ""
	}
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "wi-fi") || strings.Contains(n, "wifi") || strings.Contains(n, "wlan") || strings.Contains(n, "wireless"):
		return "wifi"
	case strings.Contains(n, "ethernet"):
		return "cable"
	}
	return ""
}

// virtual tells apart container and VM interfaces, which plushes cannot reach.
func virtual(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "vmnet", "vboxnet", "vEthernet", "tailscale", "zt", "utun"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
