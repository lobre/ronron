package web

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/lobre/ronron/internal/store"
	"github.com/starfederation/datastar-go/datastar"
)

// How a nap ended.
type napEnd int

const (
	endUnknown napEnd = iota // nothing noted (a cut before the plush saw its first minute)
	endWoken                 // a noise woke the plush up: the music started again
	endPressed               // someone pressed a button
	endSlept                 // the nap time was over: the plush turned itself off
	endCut                   // power button or empty battery, at the last minute seen
)

// nap is one standby, from the automatic pause to its end.
type nap struct {
	Start, End time.Time
	How        napEnd
}

// buildNaps pairs the journal's events into naps.
func buildNaps(evs []store.Event, now time.Time) []nap {
	var naps []nap
	var open *nap
	closeAt := func(t time.Time, how napEnd) {
		if open == nil {
			return
		}
		open.End, open.How = t, how
		naps = append(naps, *open)
		open = nil
	}
	ends := map[string]napEnd{store.EventWake: endWoken, store.EventPress: endPressed,
		store.EventSleep: endSlept, store.EventCut: endCut}
	// With no end noted, a nap is only a mark at its start: drawn longer,
	// it would say more than is known.
	for _, e := range evs {
		if e.Kind == store.EventNap {
			if open != nil { // the previous one has no end
				closeAt(open.Start, endUnknown)
			}
			open = &nap{Start: e.At}
		} else if how, ok := ends[e.Kind]; ok {
			closeAt(e.At, how)
		}
	}
	if open != nil {
		closeAt(open.Start, endUnknown)
	}
	return naps
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// --- view ---

// dayPill is one day of the week strip: click it to see that day.
type dayPill struct {
	Date     string // 2006-01-02
	Name     string // "lun."
	Num      int
	Naps     int
	Wakes    int
	Today    bool
	Selected bool
}

type napBar struct {
	Left, Width float64 // percent of the zoomed window
	Title       string
	Unknown     bool
	Woken       bool // a dot at its end
}

type napTick struct {
	Left  float64
	Label string
}

// napRow is one nap of the chosen day, in words.
type napRow struct {
	From, To string
	Length   string
	Icon     string
	How      string
}

type timelineView struct {
	PlushID string
	Week    int // 0 = the last 7 days, 1 = the 7 before…
	Range   string
	Older   bool // something to see before this week
	Empty   bool // nothing noted at all yet
	Summary string
	Pills   []dayPill
	Day     string // the chosen day, in words
	Bars    []napBar
	Ticks   []napTick
	Rows    []napRow
}

var frDays = []string{"dim.", "lun.", "mar.", "mer.", "jeu.", "ven.", "sam."}
var frDaysLong = []string{"Dimanche", "Lundi", "Mardi", "Mercredi", "Jeudi", "Vendredi", "Samedi"}
var frMonths = []string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."}
var frMonthsLong = []string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}

func hm(t time.Time) string { return fmt.Sprintf("%d h %02d", t.Hour(), t.Minute()) }

func midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func dayWords(day, today time.Time) string {
	switch {
	case day.Equal(today):
		return "Aujourd'hui"
	case day.Equal(today.AddDate(0, 0, -1)):
		return "Hier"
	}
	return fmt.Sprintf("%s %d %s", frDaysLong[day.Weekday()], day.Day(), frMonthsLong[day.Month()-1])
}

func length(d time.Duration) string {
	m := int(d.Round(time.Minute).Minutes())
	switch {
	case m < 1:
		return "moins d'1 min"
	case m < 60:
		return fmt.Sprintf("%d min", m)
	}
	return fmt.Sprintf("%d h %02d", m/60, m%60)
}

func endWords(how napEnd) (icon, words string) {
	switch how {
	case endWoken:
		return "🔔", "réveillée par un bruit"
	case endPressed:
		return "👆", "quelqu'un a appuyé"
	case endSlept:
		return "🌙", "endormie pour de bon"
	case endCut:
		return "⏻", "éteinte (bouton d'allumage ou batterie)"
	}
	return "❔", "fin pas notée"
}

func plural(n int) string {
	if n > 1 {
		return "s"
	}
	return ""
}

// buildTimeline lays out one week as a strip of days, and one chosen day in
// detail: a timeline zoomed on its naps, and the naps in words. day is
// "2006-01-02", or "" for the newest day worth seeing. Hours are the
// computer's.
func buildTimeline(plushID string, evs []store.Event, week int, day string, now time.Time) timelineView {
	now = now.In(time.Local)
	naps := buildNaps(evs, now)
	for i := range naps {
		naps[i].Start, naps[i].End = naps[i].Start.In(time.Local), naps[i].End.In(time.Local)
	}
	today := midnight(now)
	last := today.AddDate(0, 0, -7*week) // the newest day shown
	first := last.AddDate(0, 0, -6)
	v := timelineView{PlushID: plushID, Week: week, Empty: len(evs) == 0}
	if week == 0 {
		v.Range = "Ces 7 derniers jours"
	} else {
		v.Range = fmt.Sprintf("Du %d %s au %d %s", first.Day(), frMonths[first.Month()-1], last.Day(), frMonths[last.Month()-1])
	}
	v.Older = len(evs) > 0 && evs[0].At.Before(first)

	// The week: naps counted on the day they start, wakes on the day they ring.
	naps7, wakes7 := 0, 0
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		p := dayPill{Date: d.Format(time.DateOnly), Name: frDays[d.Weekday()], Num: d.Day(), Today: d.Equal(today)}
		for _, n := range naps {
			if midnight(n.Start).Equal(d) {
				p.Naps++
			}
			if n.How == endWoken && midnight(n.End).Equal(d) {
				p.Wakes++
			}
		}
		naps7 += p.Naps
		wakes7 += p.Wakes
		v.Pills = append(v.Pills, p)
	}
	if naps7 == 0 {
		v.Summary = "Pas de sieste notée sur ces jours-là."
	} else {
		v.Summary = fmt.Sprintf("%d sieste%s, %d réveil%s au bruit", naps7, plural(naps7), wakes7, plural(wakes7))
	}

	// The chosen day: the one asked, else today, else the newest with naps.
	sel := -1
	for i, p := range v.Pills {
		if p.Date == day {
			sel = i
		}
	}
	if sel < 0 {
		sel = len(v.Pills) - 1
		if week > 0 {
			for i := len(v.Pills) - 1; i >= 0; i-- {
				if v.Pills[i].Naps > 0 {
					sel = i
					break
				}
			}
		}
	}
	v.Pills[sel].Selected = true
	d := first.AddDate(0, 0, sel)
	dayEnd := d.AddDate(0, 0, 1)
	v.Day = dayWords(d, today)

	var mine []nap
	for _, n := range naps {
		if (n.End.After(d) || n.Start.Equal(d)) && n.Start.Before(dayEnd) {
			mine = append(mine, n)
		}
	}
	if len(mine) == 0 {
		return v
	}

	// Zoomed on the naps: a quarter of an hour around them, on half hours,
	// an hour at least.
	const pad, grid = 15 * time.Minute, 30 * time.Minute
	from := latest(d, mine[0].Start.Add(-pad).Truncate(grid))
	to := mine[0].End
	for _, n := range mine {
		to = latest(to, n.End)
	}
	to = earliest(dayEnd, to.Add(pad+grid-time.Nanosecond).Truncate(grid))
	if to.Sub(from) < time.Hour {
		to = earliest(dayEnd, from.Add(time.Hour))
		from = latest(d, to.Add(-time.Hour))
	}
	span := to.Sub(from)
	pct := func(t time.Time) float64 { return float64(t.Sub(from)) / float64(span) * 100 }
	step := 30 * time.Minute
	switch {
	case span > 12*time.Hour:
		step = 3 * time.Hour
	case span > 6*time.Hour:
		step = 2 * time.Hour
	case span > 2*time.Hour:
		step = time.Hour
	}
	// Ticks on whole steps of the day: from 13 h 30 every hour, the first
	// is 14 h. Counted from midnight here (Truncate would count in UTC).
	tick0 := d.Add((from.Sub(d) + step - 1) / step * step)
	for t := tick0; !t.After(to); t = t.Add(step) {
		label := hm(t)
		if t.Minute() == 0 {
			label = fmt.Sprintf("%d h", t.Hour())
		}
		if t.Equal(dayEnd) {
			label = "24 h"
		}
		v.Ticks = append(v.Ticks, napTick{Left: pct(t), Label: label})
	}

	for _, n := range mine {
		a, b := latest(n.Start, from), earliest(n.End, to)
		icon, how := endWords(n.How)
		title := fmt.Sprintf("Sieste de %s à %s, %s", hm(n.Start), hm(n.End), how)
		if n.How == endUnknown {
			title = fmt.Sprintf("Sieste depuis %s, fin pas notée", hm(n.Start))
		}
		v.Bars = append(v.Bars, napBar{Left: pct(a), Width: max(pct(b)-pct(a), 1), Title: title,
			Unknown: n.How == endUnknown, Woken: n.How == endWoken && !n.End.After(to)})
		row := napRow{From: hm(n.Start), To: hm(n.End), Length: length(n.End.Sub(n.Start)), Icon: icon, How: how}
		if !midnight(n.Start).Equal(d) {
			row.From = "la veille, " + row.From
		}
		if !n.End.Before(dayEnd) {
			row.To = "le lendemain, " + row.To
		}
		if n.How == endUnknown {
			row.To, row.Length = "?", ""
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

// timelineFor renders the week and day asked, for the plush page.
func (s *Server) timelineFor(id string, week int, day string) timelineView {
	return buildTimeline(id, s.store.Events(id), max(0, week), day, time.Now())
}

// cmdTimeline moves the timeline to another week (?semaine=) or day (?jour=).
func (s *Server) cmdTimeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.store.Plush(id); !ok {
		http.NotFound(w, r)
		return
	}
	week, _ := strconv.Atoi(r.URL.Query().Get("semaine"))
	html, err := s.render("plush-siestes", s.timelineFor(id, week, r.URL.Query().Get("jour")))
	if err != nil {
		fail(w, r, err)
		return
	}
	datastar.NewSSE(w, r).PatchElements(html)
}
