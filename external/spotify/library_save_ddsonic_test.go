//go:build !windows

package spotify

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// saveAlbumAPI answers every request with status and counts the requests.
func saveAlbumAPI(t *testing.T, status int, check func(*http.Request)) (*SpotifyProvider, *[]string) {
	t.Helper()
	var sent []string
	p := fakeSpotifyAPI(t, func(req *http.Request) (any, int) {
		sent = append(sent, req.Method+" "+req.URL.Path)
		if check != nil {
			check(req)
		}
		if status == http.StatusOK {
			return nil, status
		}
		return map[string]any{"error": map[string]any{"status": status, "message": http.StatusText(status)}}, status
	})
	return p, &sent
}

func TestSaveAlbumPutsTheAlbumURIToTheLibrary(t *testing.T) {
	p, sent := saveAlbumAPI(t, http.StatusOK, func(req *http.Request) {
		if got := req.URL.Query()["uris"]; len(got) != 1 || got[0] != "spotify:album:4aawyAB9vmqN3uQ7FjRGTy" {
			t.Errorf("uris = %q, want the one album URI", got)
		}
		if req.ContentLength > 0 {
			t.Errorf("request has a body of %d bytes", req.ContentLength)
		}
	})
	p.listCache = []playlist.PlaylistInfo{{ID: "x"}}

	if err := p.SaveAlbum(context.Background(), "4aawyAB9vmqN3uQ7FjRGTy"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(*sent, ",") != "PUT /v1/me/library" {
		t.Fatalf("sent %v, want one PUT /v1/me/library", *sent)
	}
	if p.listCache != nil {
		t.Error("the provider's list cache was kept after the save")
	}
}

func TestSaveAlbumRefusalIsNotAppliedAndNotRetried(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusBadRequest, http.StatusNotFound} {
		p, sent := saveAlbumAPI(t, status, nil)
		err := p.SaveAlbum(context.Background(), "album1")
		var se *StatusError
		if !errors.As(err, &se) || se.Code != status || !provider.NotApplied(err) {
			t.Errorf("%d: err = %v, want the status, not applied", status, err)
		}
		if len(*sent) != 1 {
			t.Errorf("%d: sent %v, want one request", status, *sent)
		}
	}
	p, _ := saveAlbumAPI(t, http.StatusForbidden, nil)
	if err := p.SaveAlbum(context.Background(), "album1"); !strings.Contains(err.Error(), "did not allow this sign-in to change your library") {
		t.Errorf("403 = %v, want it to say the library change was not allowed", err)
	}
}

func TestSaveAlbumServerErrorMayHaveBeenApplied(t *testing.T) {
	p, sent := saveAlbumAPI(t, http.StatusBadGateway, nil)
	err := p.SaveAlbum(context.Background(), "album1")
	if err == nil || provider.NotApplied(err) {
		t.Fatalf("err = %v, want an error that does not claim the save was not applied", err)
	}
	if len(*sent) != 1 {
		t.Fatalf("sent %v, want one request", *sent)
	}
}

func TestSaveAlbum429ClosesTheGateAndIsNotRetried(t *testing.T) {
	p, sent := saveAlbumAPI(t, http.StatusTooManyRequests, nil)
	err := p.SaveAlbum(context.Background(), "album1")
	var rl *catalog.RateLimitError
	if !errors.As(err, &rl) || !provider.NotApplied(err) {
		t.Fatalf("err = %v, want a rate limit, not applied", err)
	}
	// The gate is closed: a second save is held back, unsent.
	err = p.SaveAlbum(context.Background(), "album2")
	if !errors.As(err, &rl) || !provider.NotApplied(err) {
		t.Fatalf("second save err = %v, want the held rate limit, not applied", err)
	}
	if len(*sent) != 1 {
		t.Fatalf("sent %v, want only the first request", *sent)
	}
}

func TestSaveAlbum401IsNotSentAgain(t *testing.T) {
	p, sent := saveAlbumAPI(t, http.StatusUnauthorized, nil)
	err := p.SaveAlbum(context.Background(), "album1")
	if !provider.NotApplied(err) {
		t.Fatalf("err = %v, want not applied", err)
	}
	if !errors.Is(err, playlist.ErrNeedsAuth) {
		t.Errorf("err = %v, want it to ask for sign-in (the static token cannot be renewed)", err)
	}
	puts := 0
	for _, s := range *sent {
		if strings.HasPrefix(s, "PUT ") {
			puts++
		}
	}
	if puts != 1 {
		t.Fatalf("sent %v, want the PUT once", *sent)
	}
}

func TestSaveAlbumRejectsANonSpotifyID(t *testing.T) {
	p, sent := saveAlbumAPI(t, http.StatusOK, nil)
	for _, id := range []string{"", "spotify:album:x", "a/b", "a,b"} {
		if err := p.SaveAlbum(context.Background(), id); !provider.NotApplied(err) {
			t.Errorf("%q: err = %v, want not applied", id, err)
		}
	}
	if len(*sent) != 0 {
		t.Fatalf("sent %v, want nothing", *sent)
	}
}
