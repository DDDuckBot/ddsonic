package spotify

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// catalogSyncCalls are the catalog sync's entry points that set up the
// session before their first request.
var catalogSyncCalls = map[string]func(p *SpotifyProvider, ctx context.Context) error{
	"SavedAlbumsHead": func(p *SpotifyProvider, ctx context.Context) error {
		_, err := p.SavedAlbumsHead(ctx)
		return err
	},
	"LikedTrackRecords": func(p *SpotifyProvider, ctx context.Context) error {
		_, err := p.LikedTrackRecords(ctx)
		return err
	},
	"PlaylistRecords": func(p *SpotifyProvider, ctx context.Context) error {
		_, err := p.PlaylistRecords(ctx)
		return err
	},
	"FollowedArtistRecords": func(p *SpotifyProvider, ctx context.Context) error {
		_, err := p.FollowedArtistRecords(ctx)
		return err
	},
	"AlbumTrackRecordsOnce": func(p *SpotifyProvider, ctx context.Context) error {
		_, err := p.AlbumTrackRecordsOnce(ctx, "album")
		return err
	},
}

// A catalog sync waiting for the shared stored session setup stops waiting
// when its context ends, whether it ended before the call or during the
// wait. The setup goes on for the caller that still waits on it: one build,
// installed, and that caller gets the session.
func TestCatalogSyncStopsWaitingForTheStoredBuildWhenCancelled(t *testing.T) {
	for name, call := range catalogSyncCalls {
		for _, when := range []string{"already cancelled", "cancelled mid-wait"} {
			t.Run(name+"/"+when, func(t *testing.T) {
				storeCreds(t)
				b := stubBuild(t)
				fakeSpotifyHTTP(t, tokenOK, apiOK)
				b.storedGate, b.storedEntered = make(chan struct{}), make(chan struct{})
				var gateOnce sync.Once
				openGate := func() { gateOnce.Do(func() { close(b.storedGate) }) }
				t.Cleanup(openGate)
				p := New(nil, "client", 320)

				// The unaffected caller starts the shared setup.
				other := make(chan error, 1)
				go func() { other <- p.ensureSession() }()
				arrive(t, "the stored build", b.storedEntered)

				ctx, cancel := context.WithCancel(context.Background())
				var err error
				if when == "already cancelled" {
					cancel()
					err = returnsWithin(t, 5*time.Second, name+" with a cancelled context",
						func() error { return call(p, ctx) })
				} else {
					joined := hookOnce(t, &storedJoined)
					syncErr := make(chan error, 1)
					go func() { syncErr <- call(p, ctx) }()
					arrive(t, "the sync to join the stored build", joined)
					cancel()
					err = returnsWithin(t, 5*time.Second, name+" after its cancellation",
						func() error { return <-syncErr })
				}
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("%s = %v, want its cancellation", name, err)
				}

				openGate()
				if err := returnsWithin(t, 5*time.Second, "the unaffected caller", func() error { return <-other }); err != nil {
					t.Fatalf("the unaffected caller got %v, want the shared session", err)
				}
				if p.sessionNow() == nil {
					t.Fatal("the shared build was not installed")
				}
				if n := b.librespotSessions.Load(); n != 1 {
					t.Errorf("%d builds ran, want the one shared build", n)
				}
			})
		}
	}
}
