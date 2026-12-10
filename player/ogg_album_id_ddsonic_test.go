package player

// ddsonic: definitive album identity a chained Ogg station names for its
// current song (Pretty Good Duck, #38): the MusicBrainz release and
// release-group IDs MusicBrainz Picard writes as MUSICBRAINZ_ALBUMID and
// MUSICBRAINZ_RELEASEGROUPID Vorbis comments. A recording ID
// (MUSICBRAINZ_TRACKID) names no album and is not read. Synthetic streams on
// loopback; no live source.

import (
	"strings"
	"testing"
)

const (
	exampleRelease = "c1000000-0000-4000-8000-000000000001"
	exampleGroup   = "c0000000-0000-4000-8000-000000000001"
	otherGroup     = "c0000000-0000-4000-8000-000000000006"
)

func TestVorbisCommentReportAlbumID(t *testing.T) {
	tests := []struct {
		name     string
		comments []string
		want     AlbumID
	}{
		{"release and group", []string{"TITLE=Song", "MUSICBRAINZ_ALBUMID=" + exampleRelease, "MUSICBRAINZ_RELEASEGROUPID=" + exampleGroup}, AlbumID{exampleRelease, exampleGroup}},
		{"names are case-insensitive, IDs folded", []string{"TITLE=Song", "musicbrainz_albumid=" + strings.ToUpper(exampleRelease)}, AlbumID{Release: exampleRelease}},
		{"group alone", []string{"TITLE=Song", "MUSICBRAINZ_RELEASEGROUPID= " + exampleGroup + " "}, AlbumID{ReleaseGroup: exampleGroup}},
		{"the same ID twice", []string{"TITLE=Song", "MUSICBRAINZ_RELEASEGROUPID=" + exampleGroup, "MUSICBRAINZ_RELEASEGROUPID=" + exampleGroup}, AlbumID{ReleaseGroup: exampleGroup}},

		{"recording ID names no album", []string{"TITLE=Song", "MUSICBRAINZ_TRACKID=" + exampleRelease}, AlbumID{}},
		{"two different groups: neither", []string{"TITLE=Song", "MUSICBRAINZ_RELEASEGROUPID=" + exampleGroup, "MUSICBRAINZ_RELEASEGROUPID=" + otherGroup}, AlbumID{}},
		{"two groups, release kept", []string{"TITLE=Song", "MUSICBRAINZ_ALBUMID=" + exampleRelease, "MUSICBRAINZ_RELEASEGROUPID=" + exampleGroup, "MUSICBRAINZ_RELEASEGROUPID=" + otherGroup}, AlbumID{Release: exampleRelease}},
		{"not an ID", []string{"TITLE=Song", "MUSICBRAINZ_ALBUMID=https://example.invalid/release/1"}, AlbumID{}},
		{"invalid, then valid: neither", []string{"TITLE=Song", "MUSICBRAINZ_ALBUMID=x", "MUSICBRAINZ_ALBUMID=" + exampleRelease}, AlbumID{}},
		{"empty", []string{"TITLE=Song", "MUSICBRAINZ_ALBUMID="}, AlbumID{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := vorbisCommentReport(tt.comments)
			if got.AlbumID != tt.want {
				t.Errorf("AlbumID = %+v, want %+v", got.AlbumID, tt.want)
			}
			if got.Title != vorbisCommentTitle(tt.comments) {
				t.Errorf("Title = %q, want the displayed %q", got.Title, vorbisCommentTitle(tt.comments))
			}
		})
	}
}

// An album identity travels with its title in one revision, a different one
// under the same title is a new title identity, and the next song without
// one clears it. ICY and poll reports of the same title keep it.
func TestStreamTitleSlotCarriesAlbumIDInOneRevision(t *testing.T) {
	p := &Player{}
	s := p.newStreamTitleSlotFor("https://station.example.invalid/live.ogg")
	p.commitStreamTitleLocked(s, 3)
	a := AlbumID{Release: exampleRelease, ReleaseGroup: exampleGroup}
	b := AlbumID{ReleaseGroup: otherGroup}
	steps := []struct {
		name     string
		report   func()
		rev      uint64
		titleRev uint64
		id       AlbumID
	}{
		{"song with IDs", func() { s.setReport(streamReport{Title: "A - One", AlbumID: a, from: reportOgg}) }, 1, 1, a},
		{"repeated", func() { s.setReport(streamReport{Title: "A - One", AlbumID: a, from: reportOgg}) }, 1, 1, a},
		{"ICY of the same title keeps it", func() { s.setReport(streamReport{Title: "A - One", from: reportICY}) }, 1, 1, a},
		{"poll of the same title keeps it", func() { s.set("A - One") }, 1, 1, a},
		{"same title, other album identity", func() { s.setReport(streamReport{Title: "A - One", AlbumID: b, from: reportOgg}) }, 2, 2, b},
		{"withdrawn under the same title", func() { s.setReport(streamReport{Title: "A - One", from: reportOgg}) }, 3, 3, AlbumID{}},
		{"first named for the same title", func() { s.setReport(streamReport{Title: "A - One", AlbumID: a, from: reportOgg}) }, 4, 3, a},
		{"next song without IDs", func() { s.setReport(streamReport{Title: "B - Two", from: reportOgg}) }, 5, 4, AlbumID{}},
	}
	for _, st := range steps {
		st.report()
		e := p.StreamTitleEvidence()
		if e.Revision != st.rev || e.TitleRevision != st.titleRev || e.AlbumID != st.id {
			t.Errorf("%s: rev %d title rev %d id %+v; want %d %d %+v", st.name, e.Revision, e.TitleRevision, e.AlbumID, st.rev, st.titleRev, st.id)
		}
	}
}

// A live chained Ogg station's album identity reaches the evidence with its
// title from the same pipeline.
func TestChainedOggStationAlbumIDReachesTheEvidence(t *testing.T) {
	p, _ := newModelPlayer(t, r12BufferMs, 2, 0, false)
	t.Cleanup(p.Stop)
	s := newChainedOggStation(t)
	s.chains <- synthVorbisStream(1, "ARTIST=Artist A", "TITLE=One", "MUSICBRAINZ_RELEASEGROUPID="+exampleGroup)
	if err := p.PlayAt(s.srv.URL+"/live.ogg", 0, 0); err != nil {
		t.Fatal(err)
	}
	e := waitAlbumEvidence(t, p, "Artist A - One", "")
	if e.AlbumID != (AlbumID{ReleaseGroup: exampleGroup}) {
		t.Fatalf("AlbumID = %+v", e.AlbumID)
	}
}
