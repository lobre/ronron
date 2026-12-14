package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// ManifestFile is one file the plush must have.
type ManifestFile struct {
	Hash  string `json:"hash"`
	Title string `json:"titre,omitempty"`
	Size  int64  `json:"taille"`
	Cocon bool   `json:"cocon,omitempty"`
	NoNap bool   `json:"sans_dodo,omitempty"`
}

// Manifest is what the plush downloads at boot.
type Manifest struct {
	Version  string         `json:"version"`
	Name     string         `json:"nom"`
	Color    string         `json:"couleur"`
	Settings Settings       `json:"settings"`
	Welcome  *ManifestFile  `json:"accueil,omitempty"`
	Goodbye  *ManifestFile  `json:"sortie,omitempty"`
	Sounds   []ManifestFile `json:"sons"`
}

// BuildManifest describes what the plush should hold. Version is a hash of
// the content, so it changes exactly when the plush has something to update.
func BuildManifest(p *Plush) Manifest {
	color := p.Color
	if color == "" {
		color = Colors[0]
	}
	m := Manifest{Name: p.Name, Color: color, Settings: p.Settings, Sounds: []ManifestFile{}}
	for _, s := range p.Sounds {
		m.Sounds = append(m.Sounds, ManifestFile{Hash: s.Hash, Title: s.Title, Size: s.Size, Cocon: s.Cocon, NoNap: s.NoNap})
	}
	if p.Welcome != nil && p.WelcomeOn {
		m.Welcome = &ManifestFile{Hash: p.Welcome.Hash, Size: p.Welcome.Size}
	}
	if p.Goodbye != nil && p.GoodbyeOn {
		m.Goodbye = &ManifestFile{Hash: p.Goodbye.Hash, Size: p.Goodbye.Size}
	}
	b, _ := json.Marshal(m)
	sum := sha256.Sum256(b)
	m.Version = hex.EncodeToString(sum[:6])
	return m
}

// UpToDate reports whether the plush already has the current content.
func (p *Plush) UpToDate() bool {
	return p.SyncedVersion != "" && p.SyncedVersion == BuildManifest(p).Version
}
