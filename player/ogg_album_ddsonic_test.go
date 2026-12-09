package player

// ddsonic: the album a chained Ogg Vorbis station names for its current
// song (Cover Duck, #38). The ALBUM comment Xiph documents is carried beside
// the title of the same logical stream, under the same revision; the
// displayed title is vorbisCommentTitle's, unchanged. Synthetic chained
// streams (ogg_vorbis_fixture_ddsonic_test.go) on loopback; no live source.

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestVorbisCommentReportAlbum(t *testing.T) {
	tests := []struct {
		name     string
		comments []string
		album    string
	}{
		{"album", []string{"ARTIST=Example Artist", "TITLE=Example Song", "ALBUM=Example Album"}, "Example Album"},
		{"field names are case-insensitive", []string{"artist=Example Artist", "title=Example Song", "Album=Example Album"}, "Example Album"},
		{"surrounding space trimmed", []string{"TITLE=Example Song", "ALBUM=  Example Album "}, "Example Album"},
		{"the same album twice", []string{"TITLE=Example Song", "ALBUM=Example Album", "album=Example Album"}, "Example Album"},
		{"non-ASCII", []string{"TITLE=Ein Lied", "ALBUM=Grüße aus Köln"}, "Grüße aus Köln"},

		{"no album", []string{"ARTIST=Example Artist", "TITLE=Example Song"}, ""},
		{"two different albums", []string{"TITLE=Example Song", "ALBUM=First Album", "ALBUM=Second Album"}, ""},
		{"blank", []string{"TITLE=Example Song", "ALBUM=   "}, ""},
		{"empty", []string{"TITLE=Example Song", "ALBUM="}, ""},
		{"blank, then an album", []string{"TITLE=Example Song", "ALBUM= ", "ALBUM=Example Album"}, ""},
		{"no separator", []string{"TITLE=Example Song", "ALBUM"}, ""},
		{"a different field", []string{"TITLE=Example Song", "ALBUMARTIST=Example Artist", "ALBUM_ARTIST=Example Artist"}, ""},
		{"invalid UTF-8", []string{"TITLE=Example Song", "ALBUM=Bad \xff Album"}, ""},
		{"control character", []string{"TITLE=Example Song", "ALBUM=Line\nBreak"}, ""},
		{"overlong", []string{"TITLE=Example Song", "ALBUM=" + strings.Repeat("a", maxReportedAlbum+1)}, ""},
		{"longest kept", []string{"TITLE=Example Song", "ALBUM=" + strings.Repeat("a", maxReportedAlbum)}, strings.Repeat("a", maxReportedAlbum)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := vorbisCommentReport(tt.comments)
			if got.Title != vorbisCommentTitle(tt.comments) {
				t.Errorf("Title = %q, want the displayed %q", got.Title, vorbisCommentTitle(tt.comments))
			}
			if got.Album != tt.album {
				t.Errorf("Album = %q, want %q", got.Album, tt.album)
			}
			if got.Artwork != (BroadcasterArtwork{}) {
				t.Errorf("Artwork = %+v, want none from Vorbis comments", got.Artwork)
			}
		})
	}
}

// Each logical stream reports its own album; one without ALBUM reports
// none, so the previous song's album does not outlive it.
func TestChainedOggReportsTheAlbumOfEachLogicalStream(t *testing.T) {
	var chained []byte
	chained = append(chained, synthVorbisStream(1, "ARTIST=Artist A", "TITLE=One", "ALBUM=Album X")...)
	chained = append(chained, synthVorbisStream(2, "ARTIST=Artist B", "TITLE=Two")...)
	chained = append(chained, synthVorbisStream(3, "ARTIST=Artist C", "TITLE=Three", "ALBUM=Album Y")...)

	var got []streamReport
	cs, _, err := newChainedOggStreamer(io.NopCloser(bytes.NewReader(chained)), 44100, 0, func(r streamReport) { got = append(got, r) })
	if err != nil {
		t.Fatalf("synthetic chained stream: %v", err)
	}
	buf := make([][2]float64, 64)
	for range 1000 {
		if _, ok := cs.Stream(buf); !ok {
			break
		}
	}
	want := []streamReport{
		{Title: "Artist A - One", Album: "Album X", from: reportOgg},
		{Title: "Artist B - Two", from: reportOgg},
		{Title: "Artist C - Three", Album: "Album Y", from: reportOgg},
	}
	if len(got) != len(want) {
		t.Fatalf("reports = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("report %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// The slot publishes the album with its title under one revision: a change
// of either is a new revision, and an Ogg report without it, or any report
// of a new title, clears it.
func TestStreamTitleSlotCarriesAlbumInOneRevision(t *testing.T) {
	p := &Player{}
	s := p.newStreamTitleSlotFor("https://station.example.invalid/live.ogg")
	p.commitStreamTitleLocked(s, 3)
	steps := []struct {
		name   string
		report func()
		rev    uint64
		title  string
		album  string
	}{
		{"song with album", func() { s.setReport(streamReport{Title: "A - One", Album: "X", from: reportOgg}) }, 1, "A - One", "X"},
		{"repeated", func() { s.setReport(streamReport{Title: "A - One", Album: "X", from: reportOgg}) }, 1, "A - One", "X"},
		{"same title, other album", func() { s.setReport(streamReport{Title: "A - One", Album: "Y", from: reportOgg}) }, 2, "A - One", "Y"},
		{"next song without album", func() { s.setReport(streamReport{Title: "B - Two", from: reportOgg}) }, 3, "B - Two", ""},
		{"back, with album", func() { s.setReport(streamReport{Title: "A - One", Album: "X", from: reportOgg}) }, 4, "A - One", "X"},
		{"a title-only source, same title, keeps it", func() { s.set("A - One") }, 4, "A - One", "X"},
		{"a title-only source, new title, clears it", func() { s.set("C - Three") }, 5, "C - Three", ""},
	}
	for _, st := range steps {
		st.report()
		e := p.StreamTitleEvidence()
		if e.Pipeline != s.id || e.Generation != 3 || !e.Installed {
			t.Fatalf("%s: identity = %+v", st.name, e)
		}
		if e.Revision != st.rev || e.Title != st.title || e.Album != st.album {
			t.Errorf("%s: evidence = rev %d %q %q; want rev %d %q %q", st.name, e.Revision, e.Title, e.Album, st.rev, st.title, st.album)
		}
	}
}

// chainedOggStation serves logical streams as one live chained Ogg response, each
// after the test releases it.
type chainedOggStation struct {
	srv    *httptest.Server
	chains chan []byte
}

func newChainedOggStation(t *testing.T) *chainedOggStation {
	t.Helper()
	s := &chainedOggStation{chains: make(chan []byte, 4)}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/ogg")
		w.Header().Set("Icy-Name", "Example Ogg Station")
		w.WriteHeader(http.StatusOK)
		for {
			select {
			case c := <-s.chains:
				if _, err := w.Write(c); err != nil {
					return
				}
				w.(http.Flusher).Flush()
			case <-r.Context().Done():
				return
			}
		}
	}))
	t.Cleanup(func() {
		s.srv.CloseClientConnections()
		s.srv.Close()
	})
	return s
}

func waitAlbumEvidence(t *testing.T, p *Player, title, album string) StreamTitleEvidence {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		e := p.StreamTitleEvidence()
		if e.Title == title && e.Album == album {
			return e
		}
		if time.Now().After(deadline) {
			t.Fatalf("evidence = %q %q, want %q %q", e.Title, e.Album, title, album)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A live chained Ogg station's album reaches the evidence with its title,
// from the same pipeline, and the next song without one clears it.
func TestChainedOggStationAlbumReachesTheEvidence(t *testing.T) {
	p, _ := newModelPlayer(t, r12BufferMs, 2, 0, false)
	t.Cleanup(p.Stop)
	s := newChainedOggStation(t)
	s.chains <- synthVorbisStream(1, "ARTIST=Artist A", "TITLE=One", "ALBUM=Album X")
	if err := p.PlayAt(s.srv.URL+"/live.ogg", 0, 0); err != nil {
		t.Fatal(err)
	}
	first := waitAlbumEvidence(t, p, "Artist A - One", "Album X")
	if p.StreamTitle() != "Artist A - One" {
		t.Errorf("StreamTitle() = %q, want the title alone", p.StreamTitle())
	}

	s.chains <- synthVorbisStream(2, "ARTIST=Artist B", "TITLE=Two")
	next := waitAlbumEvidence(t, p, "Artist B - Two", "")
	if next.Pipeline != first.Pipeline || next.Revision <= first.Revision {
		t.Fatalf("next song: %+v after %+v; want the same pipeline, a later revision", next, first)
	}
}
