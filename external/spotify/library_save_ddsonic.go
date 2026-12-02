package spotify

// ddsonic: saving one album to the user's Spotify library (#163).
//
// Spotify's documented library write is Save Items to Library,
// PUT /v1/me/library?uris=spotify:album:{id}, with the user-library-modify
// scope (https://developer.spotify.com/documentation/web-api/reference/save-library-items).
// It replaces PUT /v1/me/albums, which the February 2026 Development Mode
// migration removed (https://developer.spotify.com/documentation/web-api/tutorials/february-2026-migration-guide).
// user-library-modify has been in oauthScopes since ddsonic v1.0.0, so every
// sign-in, with the built-in client or the user's own, already grants it:
// nothing asks for a new scope or a new sign-in.
//
// The save is one request, on the user's explicit action, and is sent once:
// a 401 is dealt with as for every write (request_ddsonic.go), a 429 closes
// the rate-limit gate, and nothing is retried or polled. Saving an album
// already saved changes nothing. There is no removal.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/provider"
)

// libraryPath is Save Items to Library.
const libraryPath = "/v1/me/library"

// SaveAlbum saves the album albumID (bare base62, as an album placeholder's
// AlbumID) to the user's Spotify library. Implements provider.AlbumSaver.
func (p *SpotifyProvider) SaveAlbum(ctx context.Context, albumID string) error {
	// As in AddTrackToPlaylist: the save is an action from here, and is not
	// sent under a sign-in that replaces this one before it is.
	ctx = p.WithSignIn(ctx)
	if !isBase62ID(albumID) {
		return notSent(fmt.Sprintf("spotify: %q is not a Spotify album ID; nothing was sent", albumID))
	}
	if err := p.ensureSession(); err != nil {
		return err
	}
	query := url.Values{"uris": {savedAlbumIDPrefix + albumID}}
	resp, err := p.webAPIWithBody(ctx, http.MethodPut, libraryPath, query, nil, "", http.StatusOK, http.StatusNoContent)
	if err != nil {
		return saveAlbumError(err)
	}
	resp.Body.Close()

	// The provider's list of saved albums is out of date now. The library's
	// catalog catches up at its next sync; nothing is fetched here.
	p.mu.Lock()
	p.listCache = nil
	p.mu.Unlock()
	return nil
}

// saveAlbumError says what is known of a save that failed. Spotify's refusal
// (a 4xx, including a 429) and a request the rate-limit gate kept back are
// certainly not applied (provider.ErrNotApplied). A 5xx, a timeout or a lost
// connection may have been applied all the same, and is returned as it is.
func saveAlbumError(err error) error {
	var se *StatusError
	var rl *catalog.RateLimitError
	switch {
	case errors.As(err, &se) && se.Code == http.StatusForbidden:
		return &albumNotSaved{msg: "Spotify did not allow this sign-in to change your library (403 Forbidden), so the album was not saved", err: err}
	case errors.As(err, &se) && se.Code >= 400 && se.Code < 500:
		return &albumNotSaved{msg: "Spotify refused to save the album, so it was not saved", err: err}
	case errors.As(err, &rl):
		return &albumNotSaved{msg: "Spotify is rate limiting requests, so the album was not saved", err: err}
	}
	return fmt.Errorf("spotify: save album: %w", err)
}

// albumNotSaved is a save Spotify refused, or that was not sent.
type albumNotSaved struct {
	msg string
	err error
}

func (e *albumNotSaved) Error() string        { return "spotify: " + e.msg + ": " + e.err.Error() }
func (e *albumNotSaved) Unwrap() error        { return e.err }
func (e *albumNotSaved) Is(target error) bool { return target == provider.ErrNotApplied }

// isBase62ID reports whether id looks like a Spotify ID: non-empty base62.
func isBase62ID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z') {
			return false
		}
	}
	return true
}
