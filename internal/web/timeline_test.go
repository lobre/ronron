package web

import (
	"strings"
	"testing"
	"time"

	"github.com/lobre/ronron/internal/store"
)

func TestBuildNaps(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 10, h, m, 0, 0, time.Local) }
	evs := []store.Event{
		{At: at(13, 0), Kind: store.EventNap},
		{At: at(13, 40), Kind: store.EventWake},
		{At: at(14, 0), Kind: store.EventNap},
		{At: at(15, 10), Kind: store.EventPress},
		{At: at(16, 0), Kind: store.EventNap},
		{At: at(16, 10), Kind: store.EventSleep},
		{At: at(17, 0), Kind: store.EventNap},
		{At: at(17, 20), Kind: store.EventCut},
		{At: at(20, 0), Kind: store.EventNap}, // no end noted
		{At: at(21, 30), Kind: store.EventNap},
	}
	naps := buildNaps(evs, at(23, 0))
	want := []napEnd{endWoken, endPressed, endSlept, endCut, endUnknown, endUnknown}
	if len(naps) != len(want) {
		t.Fatalf("got %d naps, want %d: %+v", len(naps), len(want), naps)
	}
	for i, how := range want {
		if naps[i].How != how {
			t.Errorf("nap %d ended %v, want %v", i, naps[i].How, how)
		}
	}
	if !naps[0].End.Equal(at(13, 40)) || !naps[3].End.Equal(at(17, 20)) {
		t.Errorf("ends: %v, %v", naps[0].End, naps[3].End)
	}
	// Without an end: only a mark at its start.
	if !naps[4].End.Equal(at(20, 0)) || !naps[5].End.Equal(at(21, 30)) {
		t.Errorf("open naps: %v, %v", naps[4].End, naps[5].End)
	}
}

func TestBuildTimeline(t *testing.T) {
	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.Local)
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, time.Local) }
	evs := []store.Event{
		// 10 days ago: only in the week before.
		{At: at(4, 13, 0), Kind: store.EventNap},
		{At: at(4, 14, 0), Kind: store.EventSleep},
		// Yesterday, across midnight, woken just after.
		{At: at(13, 23, 0), Kind: store.EventNap},
		{At: at(14, 0, 30), Kind: store.EventWake},
		// Today, two short naps in the afternoon.
		{At: at(14, 13, 15), Kind: store.EventNap},
		{At: at(14, 13, 16), Kind: store.EventWake},
		{At: at(14, 13, 20), Kind: store.EventNap},
		{At: at(14, 13, 50), Kind: store.EventPress},
	}

	v := buildTimeline("p", evs, 0, "", now)
	if len(v.Pills) != 7 || !v.Pills[6].Today || !v.Pills[6].Selected || v.Day != "Aujourd'hui" {
		t.Fatalf("pills %+v, day %q", v.Pills, v.Day)
	}
	if !v.Older {
		t.Error("an older week should be reachable")
	}
	// A nap is counted on the day it starts, a wake on the day it rings.
	if v.Pills[5].Naps != 1 || v.Pills[5].Wakes != 0 || v.Pills[6].Naps != 2 || v.Pills[6].Wakes != 2 {
		t.Errorf("counts: yesterday %+v, today %+v", v.Pills[5], v.Pills[6])
	}
	// Today: the one across midnight, then the two of the afternoon.
	if len(v.Rows) != 3 || !strings.HasPrefix(v.Rows[0].From, "la veille") || v.Rows[2].Icon != "👆" {
		t.Errorf("rows: %+v", v.Rows)
	}
	// Zoomed: from midnight (the night nap) to 14 h 30, ticks every 3 h.
	if v.Ticks[0].Label != "0 h" || v.Ticks[len(v.Ticks)-1].Label != "12 h" {
		t.Errorf("ticks: %+v", v.Ticks)
	}

	// Asking for yesterday: zoomed on the evening, from 22 h 30.
	y := buildTimeline("p", evs, 0, "2026-12-13", now)
	if y.Day != "Hier" || len(y.Rows) != 1 || y.Ticks[0].Label != "22 h 30" || !strings.HasPrefix(y.Rows[0].To, "le lendemain") {
		t.Errorf("yesterday: day %q, rows %+v, ticks %+v", y.Day, y.Rows, y.Ticks)
	}

	// The week before opens on its newest day with a nap.
	prev := buildTimeline("p", evs, 1, "", now)
	if prev.Older || prev.Day != "Vendredi 4 décembre" || len(prev.Rows) != 1 || prev.Rows[0].Icon != "🌙" {
		t.Errorf("week before: older %v, day %q, rows %+v", prev.Older, prev.Day, prev.Rows)
	}
}
