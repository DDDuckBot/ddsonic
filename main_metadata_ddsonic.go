package main

// ddsonic: production wiring for Track Info's MusicBrainz lookup and Cover
// Art Archive front covers (#297, docs/ddsonic/musicbrainz.md). Nothing is
// built, and nothing can be sent, unless metadata_enrichment is on in
// config.toml; it is off by default and has no in-app setting.

import (
	"net/http"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/internal/musicbrainz"
	"github.com/bjarneo/cliamp/ui/model"
)

// The documented public endpoints, HTTPS only: the MusicBrainz web service
// (https://musicbrainz.org/doc/MusicBrainz_API) and the Cover Art Archive
// (https://musicbrainz.org/doc/Cover_Art_Archive/API), which answers an
// image request with a redirect to the Internet Archive host that serves it.
const (
	musicBrainzBaseURL = "https://musicbrainz.org/ws/2"
	coverArtBaseURL    = "https://coverartarchive.org"
)

// One gate per service for the whole process: every service built here
// shares them, so requests to each service start at least a second apart
// whatever asks (lookups, cover loads, a retry after a failure, or a
// second service). A 503 or 429 holds the service's gate back further.
var (
	musicBrainzGate = musicbrainz.NewGate(musicbrainz.DefaultRateInterval)
	coverArtGate    = musicbrainz.NewGate(musicbrainz.DefaultRateInterval)
)

// metadataService is Track Info's lookup service, or nil while
// metadata_enrichment is off. rt carries its requests; nil is
// http.DefaultTransport, which honours the proxy environment. The
// User-Agent is the project's (appmeta.UserAgent), and Spotify-sourced
// tracks stay unsent (musicbrainz.DefaultDisabledSources).
func metadataService(enabled bool, rt http.RoundTripper) (*musicbrainz.Client, error) {
	if !enabled {
		return nil, nil
	}
	return musicbrainz.New(musicbrainz.Config{
		BaseURL:         musicBrainzBaseURL,
		CoverArtBaseURL: coverArtBaseURL,
		Transport:       rt,
		Gate:            musicBrainzGate,
		CoverArtGate:    coverArtGate,
	})
}

// programSend hands a message to the program once it exists, without
// blocking: Track Info's lookup is wired before the program is made.
type programSend struct{ p atomic.Pointer[tea.Program] }

func (s *programSend) send(msg tea.Msg) {
	if p := s.p.Load(); p != nil {
		go p.Send(msg) // returns once the program has ended
	}
}

// wireMetadataLookup gives Track Info its lookup service when
// metadata_enrichment is on; off, it does nothing. Call it after
// SetMetadataEnrichment and before the program is made from m; the caller
// sets send's program and, once the program has ended, calls
// m.CloseMetadataLookup.
func wireMetadataLookup(m *model.Model, enabled bool, send *programSend) error {
	svc, err := metadataService(enabled, nil)
	if err != nil || svc == nil {
		return err
	}
	return m.SetMetadataLookup(svc, send.send)
}
