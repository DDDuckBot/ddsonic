package spotify

// ddsonic: Liked Songs carry Spotify's added_at from the response they are
// read in (§11, #301), for Favorites' Newest and Oldest First without a
// catalog. No request is added.

import "testing"

func TestLikedSongsCarryWhenLiked(t *testing.T) {
	calls := 0
	p := stubSavedTracks(t, &calls, func(offset, limit int) string {
		return `{"total": 2, "items": [
			{"added_at": "2024-05-06T07:08:09Z", "track": {"id": "a", "name": "A", "uri": "spotify:track:a"}},
			{"track": {"id": "b", "name": "B", "uri": "spotify:track:b"}}]}`
	})
	tracks, err := p.Tracks(savedTracksPlaylistID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 || tracks[0].Meta(MetaLikedAt) != "2024-05-06T07:08:09Z" || tracks[1].Meta(MetaLikedAt) != "" {
		t.Errorf("tracks = %+v, want a liked at its added_at and b undated", tracks)
	}
	if calls != 1 {
		t.Errorf("made %d requests, want 1", calls)
	}
}
