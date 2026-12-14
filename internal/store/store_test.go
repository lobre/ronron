package store

import (
	"bytes"
	"testing"
	"time"
)

func TestQuotaAndManifest(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.Seen("aabbccddeeff", DeviceInfo{Battery: 50})
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Peluche 1" || p.UpToDate() {
		t.Fatalf("new plush: %+v", p)
	}
	if err := st.Synced(p.ID, BuildManifest(&p).Version); err != nil {
		t.Fatal(err)
	}
	if p, _ = st.Plush(p.ID); !p.UpToDate() {
		t.Fatal("plush should be up to date after Synced")
	}

	big := bytes.Repeat([]byte{1}, int(Quota)-1000)
	if err := st.AddSound(p.ID, SlotList, big, Sound{Title: "gros"}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddSound(p.ID, SlotWelcome, make([]byte, 2000), Sound{Title: "trop"}); err != ErrQuota {
		t.Fatalf("err = %v, want ErrQuota", err)
	}
	if err := st.AddSound(p.ID, SlotWelcome, make([]byte, 500), Sound{Title: "ok"}); err != nil {
		t.Fatal(err)
	}
	// replacing the welcome sound only counts the difference
	if err := st.AddSound(p.ID, SlotWelcome, make([]byte, 900), Sound{Title: "remplace"}); err != nil {
		t.Fatal(err)
	}

	p, _ = st.Plush(p.ID)
	if p.UpToDate() {
		t.Error("changes should be pending")
	}
	m := BuildManifest(&p)
	if m.Name != "Peluche 1" || m.Color == "" {
		t.Errorf("manifest name/color = %q/%q", m.Name, m.Color)
	}
	if len(m.Sounds) != 1 || m.Welcome == nil || m.Goodbye != nil {
		t.Errorf("manifest = %+v", m)
	}

	// disabling the welcome sound removes it from the manifest
	st.Update(p.ID, func(p *Plush) error { p.WelcomeOn = false; return nil })
	p, _ = st.Plush(p.ID)
	if BuildManifest(&p).Welcome != nil {
		t.Error("disabled welcome sound must not be sent")
	}

	// data survives a reopen
	st2, err := Open(st.Dir())
	if err != nil {
		t.Fatal(err)
	}
	p2, ok := st2.Plush(p.ID)
	if !ok || p2.Used() != p.Used() || p2.Battery != 50 {
		t.Errorf("reopened plush = %+v", p2)
	}
}

func TestNormalizeID(t *testing.T) {
	if id, ok := NormalizeID("AA:BB:CC:DD:EE:FF"); !ok || id != "aabbccddeeff" {
		t.Errorf("got %q %v", id, ok)
	}
	if _, ok := NormalizeID("../etc/passwd"); ok {
		t.Error("path accepted as id")
	}
}

func TestCoconChangesVersion(t *testing.T) {
	p := Plush{ID: "aabbccddeeff", Sounds: []Sound{{ID: "a", Hash: "h1", Size: 10}, {ID: "b", Hash: "h2", Size: 10}}}
	before := BuildManifest(&p)
	p.Sounds[0].Cocon = true
	after := BuildManifest(&p)
	if before.Version == after.Version {
		t.Fatal("making a sound cocon must change the manifest version")
	}
	if !after.Sounds[0].Cocon || after.Sounds[1].Cocon {
		t.Errorf("cocon flags = %v %v", after.Sounds[0].Cocon, after.Sounds[1].Cocon)
	}
}

func TestDeviceReport(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const id = "aabbccddeeff"
	info := DeviceInfo{Battery: -1, Reported: true, Wifis: []string{"Maison", "Chez mamie"}, Network: "Maison", ServerOf: st.ServerID()}
	if _, err := st.Seen(id, info); err != nil {
		t.Fatal(err)
	}
	// Older firmware sends nothing: what is known stays.
	p, _ := st.Seen(id, DeviceInfo{Battery: -1})
	if len(p.Wifis) != 2 || p.Network != "Maison" || p.ServerOf != st.ServerID() {
		t.Fatalf("report lost: %+v", p)
	}
	// A new report replaces it, even with no network left.
	p, _ = st.Seen(id, DeviceInfo{Battery: -1, Reported: true})
	if len(p.Wifis) != 0 || p.Network != "" {
		t.Fatalf("report not replaced: %+v", p)
	}
}

func TestReleaseSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	const id = "aabbccddeeff"
	st.Seen(id, DeviceInfo{Battery: -1})
	if err := st.Update(id, func(p *Plush) error { p.ReleaseAsked = time.Now(); return nil }); err != nil {
		t.Fatal(err)
	}
	// The plush may come back months later: the request must still be there.
	st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := st2.Plush(id); !ok || !p.Releasing() {
		t.Fatal("release request lost")
	}
}

func TestIdleOffDefaultForOldPlushes(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	const id = "aabbccddeeff"
	st.Seen(id, DeviceInfo{Battery: -1})
	// A plush saved before the setting existed has none.
	st.Update(id, func(p *Plush) error { p.Settings.IdleOff = 0; return nil })
	st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := st2.Plush(id); p.Settings.IdleOff != 1 {
		t.Fatalf("idle off = %d, want 1", p.Settings.IdleOff)
	}
}

func TestJournalSkipsResent(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const id = "aabbccddeeff"
	st.Seen(id, DeviceInfo{Battery: -1})
	at := time.Unix(1765700000, 0)
	evs := []Event{{At: at, Kind: EventNap}, {At: at.Add(time.Minute), Kind: EventWake}}
	if n, _ := st.AddEvents(id, evs); n != 2 {
		t.Fatalf("added %d, want 2", n)
	}
	// The plush did not hear the reply and sends them again, with one more.
	evs = append(evs, Event{At: at.Add(time.Hour), Kind: EventNap})
	if n, _ := st.AddEvents(id, evs); n != 1 {
		t.Fatalf("added %d, want 1", n)
	}
	if got := len(st.Events(id)); got != 3 {
		t.Fatalf("journal has %d events, want 3", got)
	}
	if _, err := st.AddEvents("000000000000", evs); err != ErrNotFound {
		t.Fatalf("unknown plush: %v", err)
	}
}

func TestManifestCarriesSoundFlags(t *testing.T) {
	p := &Plush{Sounds: []Sound{
		{Hash: "a", Cocon: true},
		{Hash: "b", NoNap: true},
		{Hash: "c"},
	}}
	m := BuildManifest(p)
	if !m.Sounds[0].Cocon || m.Sounds[0].NoNap || !m.Sounds[1].NoNap || m.Sounds[2].Cocon || m.Sounds[2].NoNap {
		t.Fatalf("flags lost: %+v", m.Sounds)
	}
	if !p.Sounds[0].Special() || !p.Sounds[1].Special() || p.Sounds[2].Special() {
		t.Fatal("Special is wrong")
	}
	before := m.Version
	p.Sounds[2].NoNap = true
	if BuildManifest(p).Version == before {
		t.Fatal("a flag change must change the version, or the plush would not fetch it")
	}
}
