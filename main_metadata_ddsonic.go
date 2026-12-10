package main

// ddsonic: production wiring for Track Info's MusicBrainz lookup and Cover
// Art Archive front covers (#297, docs/ddsonic/musicbrainz.md). The lookup
// is built at start whatever metadata_enrichment says, so Settings can turn
// it on and off while ddsonic runs (#41); building it sends nothing, and
// nothing is sent unless metadata_enrichment is on, which it is not by
// default.

import (
	"context"
	"net/http"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/internal/httpclient"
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

// metadataService is Track Info's lookup service. Building it sends
// nothing. rt carries its requests; nil is metadataTransport, which
// honours the proxy environment. The
// User-Agent is the project's (appmeta.UserAgent), and Spotify-sourced
// tracks stay unsent (musicbrainz.DefaultDisabledSources).
func metadataService(rt http.RoundTripper) (*musicbrainz.Client, error) {
	if rt == nil {
		rt = metadataTransport()
	}
	return musicbrainz.New(musicbrainz.Config{
		BaseURL:         musicBrainzBaseURL,
		CoverArtBaseURL: coverArtBaseURL,
		Transport:       rt,
		Gate:            musicBrainzGate,
		CoverArtGate:    coverArtGate,
	})
}

// metadataTransport is metadataService's transport when none is given:
// http.DefaultTransport's, its proxy resolved per request as
// httpclient.EnvProxy resolves it (httpclient.ProxyFromEnvironment):
// ALL_PROXY honoured, and a proxy setting it cannot read refusing the
// request rather than letting it go directly.
func metadataTransport() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = httpclient.ProxyFromEnvironment
	return tr
}

// coverArtGuard is the station album cover's image transport policy (#38):
// only the Cover Art Archive's documented image hosts
// (musicbrainz.CoverArtImageHost), every request and redirect checked, only
// public addresses dialed, and the environment's proxy honoured by refusing
// through it (artwork.Guard). Any other host the chain reaches, an Internet
// Archive storage host included, leaves the station's artwork or none.
func coverArtGuard() *artwork.Guard {
	return &artwork.Guard{Allow: musicbrainz.CoverArtImageHost}
}

// albumCoverService fetches a confirmed album's representative front from the
// Cover Art Archive through g, sharing the process's gates and the
// project's User-Agent; its client refuses a redirect from https to http.
// It is asked only for covers: albums are resolved by metadataService.
func albumCoverService(g *artwork.Guard) (*musicbrainz.Client, error) {
	return musicbrainz.New(musicbrainz.Config{
		BaseURL:         musicBrainzBaseURL,
		CoverArtBaseURL: coverArtBaseURL,
		Transport:       g.RoundTripper(),
		Gate:            musicBrainzGate,
		CoverArtGate:    coverArtGate,
	})
}

// reasonCoverArtRefused: a station's album was not resolved because the
// guard would refuse the Cover Art Archive request its cover needs.
const reasonCoverArtRefused musicbrainz.Reason = "cover-art-refused"

// coverArtGated resolves a station's album only while guard would send a
// request to the Cover Art Archive (Guard.Permits, read afresh each time:
// today that is refused when a proxy applies to it). Otherwise the album,
// whose only use is that cover, is not sent to MusicBrainz: the answer is
// "no album" at once, and the station's artwork shows. NO_PROXY naming
// coverartarchive.org and archive.org lets it through, as it lets the
// guard. The text lookup does not go through it.
type coverArtGated struct {
	musicbrainz.Resolver
	guard *artwork.Guard
}

// stationAlbumResolver is svc's album resolver behind guard's gate.
func stationAlbumResolver(svc *musicbrainz.Client, guard *artwork.Guard) musicbrainz.Resolver {
	return coverArtGated{Resolver: svc.AlbumResolver(), guard: guard}
}

func (c coverArtGated) Resolve(ctx context.Context, q musicbrainz.Query) (musicbrainz.Resolution, error) {
	if c.guard.Permits(coverArtBaseURL+"/") != nil {
		return musicbrainz.Resolution{Reason: reasonCoverArtRefused}, nil
	}
	return c.Resolver.Resolve(ctx, q)
}

// programSend hands a message to the program once it exists, without
// blocking: Track Info's lookup is wired before the program is made.
type programSend struct{ p atomic.Pointer[tea.Program] }

func (s *programSend) send(msg tea.Msg) {
	if p := s.p.Load(); p != nil {
		go p.Send(msg) // returns once the program has ended
	}
}

// metadataWiring is what wireMetadataLookup wires into: *model.Model's
// lookup and station album cover setters.
type metadataWiring interface {
	SetMetadataLookup(svc model.MetadataService, send func(tea.Msg)) error
	SetRadioAlbumCover(resolve musicbrainz.Resolver, cover func(context.Context, *musicbrainz.VerifiedReleaseGroup) (musicbrainz.CoverImage, error), send func(tea.Msg)) error
}

// wireMetadataLookup gives Track Info its lookup service, its requests
// carried by rt (nil: metadataTransport), opted in only as
// SetMetadataEnrichment says, and a live station's album cover: the album
// resolved by the same service, its front fetched through coverArtGuard.
// Call it after SetMetadataEnrichment and before the program is made from
// m; send must not block (programSend's).
// Once the program has ended, the caller calls m.CloseMetadataLookup.
func wireMetadataLookup(m metadataWiring, send func(tea.Msg), rt http.RoundTripper) error {
	svc, err := metadataService(rt)
	if err != nil {
		return err
	}
	if err := m.SetMetadataLookup(svc, send); err != nil {
		return err
	}
	guard := coverArtGuard()
	caa, err := albumCoverService(guard)
	if err != nil {
		return err
	}
	return m.SetRadioAlbumCover(stationAlbumResolver(svc, guard), caa.ReleaseGroupFrontCover, send)
}
