package player

// ddsonic: the title identity a metadata lookup follows (Cover Duck, #38,
// review N1/N2). Revision counts every observed change. TitleRevision counts
// only the title, and a present album replaced or withdrawn under the same
// title: an artwork-only update, or an album first named for a title already
// shown, is not a new song. A report clears only the field its own source
// names, so ICY and Ogg reports of one title do not undo each other.
// Synthetic reports and a loopback station; no live source.

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStreamTitleRevisionFollowsTitleAndAlbumOnly(t *testing.T) {
	p := &Player{}
	s := p.newStreamTitleSlotFor("https://station.example.invalid/live.ogg")
	p.commitStreamTitleLocked(s, 5)
	art := BroadcasterArtwork{URL: synthArt, Field: ArtworkFieldICYAmg}
	icy := func(title string, a BroadcasterArtwork) func() {
		return func() { s.setReport(streamReport{Title: title, Artwork: a, from: reportICY}) }
	}
	ogg := func(title, album string) func() {
		return func() { s.setReport(streamReport{Title: title, Album: album, from: reportOgg}) }
	}
	steps := []struct {
		name       string
		report     func()
		rev, idRev uint64
		title, alb string
		artwork    BroadcasterArtwork
	}{
		{"first song", icy("A - One", BroadcasterArtwork{}), 1, 1, "A - One", "", BroadcasterArtwork{}},
		{"artwork named: observed only", icy("A - One", art), 2, 1, "A - One", "", art},
		{"artwork withdrawn: observed only", icy("A - One", BroadcasterArtwork{}), 3, 1, "A - One", "", BroadcasterArtwork{}},
		{"album first named: observed only", ogg("A - One", "X"), 4, 1, "A - One", "X", BroadcasterArtwork{}},
		{"an ICY report of the title keeps the album", icy("A - One", art), 5, 1, "A - One", "X", art},
		{"an Ogg report of the title keeps the artwork", ogg("A - One", "X"), 5, 1, "A - One", "X", art},
		{"a poll of the title keeps both", func() { s.set("A - One") }, 5, 1, "A - One", "X", art},
		{"album replaced: a new identity", ogg("A - One", "Y"), 6, 2, "A - One", "Y", art},
		{"album withdrawn: a new identity", ogg("A - One", ""), 7, 3, "A - One", "", art},
		{"next song clears both", icy("B - Two", BroadcasterArtwork{}), 8, 4, "B - Two", "", BroadcasterArtwork{}},
		{"A again: a new identity", ogg("A - One", "X"), 9, 5, "A - One", "X", BroadcasterArtwork{}},
	}
	for _, st := range steps {
		st.report()
		e := p.StreamTitleEvidence()
		if e.Pipeline != s.id || e.Generation != 5 || !e.Installed {
			t.Fatalf("%s: identity = %+v", st.name, e)
		}
		if e.Revision != st.rev || e.TitleRevision != st.idRev || e.Title != st.title || e.Album != st.alb || e.Artwork != st.artwork {
			t.Errorf("%s: evidence = rev %d id %d %q %q %+v; want rev %d id %d %q %q %+v", st.name,
				e.Revision, e.TitleRevision, e.Title, e.Album, e.Artwork, st.rev, st.idRev, st.title, st.alb, st.artwork)
		}
	}
}

// One stream with both ICY and Ogg metadata (N2) reports the same title
// from each, one carrying artwork and the other an album. Alternating, in
// either order and any number of times, they settle: neither revision moves
// after both have reported once.
func TestDuplicateTitlesFromICYAndOggSettle(t *testing.T) {
	art := BroadcasterArtwork{URL: synthArt, Field: ArtworkFieldICYAmg}
	fromICY := streamReport{Title: "A - One", Artwork: art, from: reportICY}
	fromOgg := streamReport{Title: "A - One", Album: "X", from: reportOgg}
	for _, order := range []struct {
		name          string
		first, second streamReport
		rev           uint64
	}{
		{"ICY first", fromICY, fromOgg, 2},
		{"Ogg first", fromOgg, fromICY, 2},
	} {
		t.Run(order.name, func(t *testing.T) {
			p := &Player{}
			s := p.newStreamTitleSlotFor("https://station.example.invalid/live.ogg")
			p.commitStreamTitleLocked(s, 1)
			for range 20 {
				s.setReport(order.first)
				s.setReport(order.second)
			}
			e := p.StreamTitleEvidence()
			if e.Revision != order.rev || e.TitleRevision != 1 || e.Artwork != art || e.Album != "X" || e.Title != "A - One" {
				t.Fatalf("after 20 alternations: %+v; want rev %d, title revision 1, both fields", e, order.rev)
			}
		})
	}
}

// interleaveICY inserts an ICY block with title before every metaInt bytes
// of audio after the first, as a server sending Icy-Metaint does.
func interleaveICY(audio []byte, metaInt int, meta string) []byte {
	var out bytes.Buffer
	for off := 0; off < len(audio); off += metaInt {
		out.Write(audio[off:min(off+metaInt, len(audio))])
		if off+metaInt <= len(audio) {
			out.Write(icyBlock(meta))
		}
	}
	return out.Bytes()
}

// The N2 route through the real pipeline: a live chained Ogg station whose
// server also interleaves ICY metadata, both naming the same song. The
// evidence carries the ICY artwork and the Ogg album together, under one
// title identity, however many ICY blocks repeat the title.
func TestOggStationWithICYMetadataSettles(t *testing.T) {
	const metaInt = 64
	ogg := synthVorbisStream(1, "ARTIST=Artist A", "TITLE=One", "ALBUM=Album X")
	body := interleaveICY(ogg, metaInt, envelopeTitle("Artist A", "One", synthArt))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/ogg")
		w.Header().Set("Icy-Metaint", "64")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })

	p, _ := newModelPlayer(t, r12BufferMs, 2, 0, false)
	t.Cleanup(p.Stop)
	if err := p.PlayAt(srv.URL+"/live.ogg", 0, 0); err != nil {
		t.Fatal(err)
	}
	want := BroadcasterArtwork{URL: synthArt, Field: ArtworkFieldICYAmg}
	deadline := time.Now().Add(5 * time.Second)
	var e StreamTitleEvidence
	for {
		e = p.StreamTitleEvidence()
		if e.Title == "Artist A - One" && e.Album == "Album X" && e.Artwork == want {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("evidence = %+v; want the title with both the ICY artwork and the Ogg album", e)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if blocks := len(ogg) / metaInt; blocks < 3 {
		t.Fatalf("fixture has %d ICY blocks; want repeats", blocks)
	}
	if e.TitleRevision != 1 || e.Revision > 2 {
		t.Errorf("evidence = rev %d, title revision %d; want at most 2 and exactly 1", e.Revision, e.TitleRevision)
	}
	if p.StreamTitle() != "Artist A - One" {
		t.Errorf("StreamTitle() = %q", p.StreamTitle())
	}
}

// envelopeTitle is an ICY StreamTitle in the #84 envelope shape.
func envelopeTitle(artist, title, art string) string {
	return `StreamTitle='` + artist + ` - text="` + title + `" song_spot="M" cartcutId="0000000001" amgArtworkURL="` + art + `"';`
}
