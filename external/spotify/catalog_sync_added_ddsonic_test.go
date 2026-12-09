//go:build !windows

// ddsonic: saved-album added dates are Spotify's own or unknown (#294).

package spotify

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// Only a date Spotify sent becomes an added date: a missing, empty or
// unparseable added_at is unknown (the zero time), never a local time.
func TestSavedAlbumAddedAtIsSpotifysOrUnknown(t *testing.T) {
	p := fakeSpotifyAPI(t, func(*http.Request) (any, int) {
		return map[string]any{"total": 4, "items": []map[string]any{
			{"added_at": "2024-05-06T07:08:09Z", "album": map[string]any{"id": "dated", "name": "Dated"}},
			{"album": map[string]any{"id": "missing", "name": "Missing"}},
			{"added_at": "", "album": map[string]any{"id": "empty", "name": "Empty"}},
			{"added_at": "last Tuesday", "album": map[string]any{"id": "garbled", "name": "Garbled"}},
		}}, 0
	})
	got, err := p.SavedAlbumRecords(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("albums = %+v, want 4", got)
	}
	if want := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC); !got[0].AddedAt.Equal(want) {
		t.Errorf("dated AddedAt = %v, want %v", got[0].AddedAt, want)
	}
	for _, a := range got[1:] {
		if !a.AddedAt.IsZero() {
			t.Errorf("%s AddedAt = %v, want unknown", a.Ref.ProviderID, a.AddedAt)
		}
	}
}
