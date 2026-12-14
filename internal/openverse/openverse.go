// Package openverse searches free audio through the Openverse API
// (api.openverse.org), which needs no key. It gathers songs from Jamendo
// and sounds from Freesound and Wikimedia, under free licenses. Anonymous
// use is limited to 100 requests a minute and 1000 a day, plenty for a
// family.
package openverse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const base = "https://api.openverse.org/v1/audio/"

// PageSize is the number of results per page.
const PageSize = 15

// MaxDuration filters out sounds that could never fit on a plush.
const MaxDuration = 15 * time.Minute

// Kind narrows a search.
type Kind string

const (
	All    Kind = ""
	Music  Kind = "musique" // songs, from Jamendo
	Noises Kind = "bruits"  // sound effects and nature, from Freesound and Wikimedia
)

func (k Kind) sources() string {
	switch k {
	case Music:
		return "jamendo"
	case Noises:
		return "freesound,wikimedia_audio"
	}
	return "jamendo,freesound,wikimedia_audio"
}

// Sound is a search result.
type Sound struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Creator  string `json:"creator"`
	Source   string `json:"source"`
	License  string `json:"license"`
	URL      string `json:"url"`
	Duration int    `json:"duration"` // milliseconds, 0 if unknown
}

// Seconds is the duration in seconds.
func (s Sound) Seconds() float64 { return float64(s.Duration) / 1000 }

// Client talks to Openverse.
type Client struct {
	HTTP *http.Client
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// Search runs a text search. It returns the results and the total count.
func (c *Client) Search(ctx context.Context, query string, kind Kind, page int) ([]Sound, int, error) {
	q := url.Values{
		"q":         {query},
		"source":    {kind.sources()},
		"page_size": {fmt.Sprint(PageSize)},
		"page":      {fmt.Sprint(max(page, 1))},
		"mature":    {"false"},
	}
	var res struct {
		Count   int     `json:"result_count"`
		Results []Sound `json:"results"`
	}
	if err := c.get(ctx, base+"?"+q.Encode(), &res); err != nil {
		return nil, 0, err
	}
	var out []Sound
	for _, s := range res.Results {
		if s.Duration > 0 && time.Duration(s.Duration)*time.Millisecond > MaxDuration {
			continue
		}
		s.Title = strings.TrimSpace(s.Title)
		out = append(out, s)
	}
	return out, res.Count, nil
}

// Get fetches one sound by its Openverse id.
func (c *Client) Get(ctx context.Context, id string) (*Sound, error) {
	var s Sound
	if err := c.get(ctx, base+url.PathEscape(id)+"/", &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// allowedHost reports whether audio may be downloaded from host: only the
// sources this package searches.
func allowedHost(host string) bool {
	for _, h := range []string{"jamendo.com", "freesound.org", "wikimedia.org"} {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// MaxDownload caps a download: a 15-minute WAV is about 160 MB, real files
// are much smaller.
const MaxDownload = 200 << 20

// Download returns the audio file's body. The caller closes it.
func (c *Client) Download(ctx context.Context, s *Sound) (io.ReadCloser, error) {
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "https" || !allowedHost(u.Hostname()) {
		return nil, errors.New("ce son n'est pas téléchargeable")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Ronron/1.0")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("téléchargement impossible : %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("téléchargement impossible (code %d)", resp.StatusCode)
	}
	return struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, MaxDownload), resp.Body}, nil
}

func (c *Client) get(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Ronron/1.0")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return errors.New("la recherche ne répond pas, vérifie la connexion internet")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return errors.New("trop de recherches d'un coup, réessaie dans une minute")
	case resp.StatusCode == http.StatusNotFound:
		return errors.New("ce son n'existe plus")
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("la recherche a répondu avec une erreur (code %d)", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
