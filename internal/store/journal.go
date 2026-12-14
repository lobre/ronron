package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// What the plush notes during its standby, sent at its next sync.
const (
	EventNap   = "sieste" // the automatic pause has faded out: the standby starts
	EventWake  = "reveil" // a noise woke it up: the music starts again
	EventPress = "fin"    // someone pressed a button
	EventSleep = "dodo"   // the nap time was over: it turned itself off
	EventCut   = "coupee" // cut (power button, empty battery): dated from the last minute seen
)

// Event is one line of a plush's journal.
type Event struct {
	At   time.Time `json:"t"`
	Kind string    `json:"k"`
}

func (s *Store) journalDir() string { return filepath.Join(s.dir, "journal") }

func (s *Store) journalPath(id string) string { return filepath.Join(s.journalDir(), id+".json") }

// Events returns the plush's whole journal, oldest first.
func (s *Store) Events(id string) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.eventsLocked(id)
}

func (s *Store) eventsLocked(id string) []Event {
	b, err := os.ReadFile(s.journalPath(id))
	if err != nil {
		return nil
	}
	var evs []Event
	json.Unmarshal(b, &evs)
	return evs
}

// AddEvents merges what the plush sent into its journal. The plush sends
// again what it could not be sure was received, so events already there are
// skipped. It returns how many were new.
func (s *Store) AddEvents(id string, evs []Event) (int, error) {
	s.mu.Lock()
	if _, ok := s.plushes[id]; !ok {
		s.mu.Unlock()
		return 0, ErrNotFound
	}
	all := s.eventsLocked(id)
	type key struct {
		at   int64
		kind string
	}
	known := map[key]bool{}
	for _, e := range all {
		known[key{e.At.Unix(), e.Kind}] = true
	}
	added := 0
	for _, e := range evs {
		e.At = time.Unix(e.At.Unix(), 0).UTC()
		if k := (key{e.At.Unix(), e.Kind}); !known[k] {
			known[k] = true
			all = append(all, e)
			added++
		}
	}
	var err error
	if added > 0 {
		slices.SortStableFunc(all, func(a, b Event) int { return a.At.Compare(b.At) })
		err = s.writeJournalLocked(id, all)
	}
	s.mu.Unlock()
	if added > 0 {
		s.notify()
	}
	return added, err
}

func (s *Store) writeJournalLocked(id string, evs []Event) error {
	if err := os.MkdirAll(s.journalDir(), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(evs)
	if err != nil {
		return err
	}
	tmp := s.journalPath(id) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.journalPath(id))
}

// deleteJournal goes with the plush: its history means nothing without it.
func (s *Store) deleteJournal(id string) { os.Remove(s.journalPath(id)) }
