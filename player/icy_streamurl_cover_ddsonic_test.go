package player

// ddsonic: the one grounded ICY StreamUrl convention (Pretty Good Duck, #38;
// coordinator observation in Ducklab Report b39c9c58e7cf, OwnTone's
// published example): a block whose nonempty StreamTitle is paired with a
// StreamUrl naming a cover asset under img.radioparadise.com/covers/ with
// an image suffix, no query, fragment, port or userinfo. That StreamUrl is
// the station's current-track artwork; every other StreamUrl (a homepage,
// a link, any other host or path) stays ignored. Cover file names here are
// synthetic; no observed title or URL is retained.

import (
	"bytes"
	"io"
	"testing"
)

const rpCover = "http://img.radioparadise.com/covers/l/S000000001.jpg"

func rpBlock(title, streamURL string) string {
	return `StreamTitle='` + title + `';StreamUrl='` + streamURL + `';`
}

func TestICYStreamURLCoverConvention(t *testing.T) {
	const title = "Example Artist - Example Song"
	cover := func(u string) BroadcasterArtwork {
		return BroadcasterArtwork{URL: u, Field: ArtworkFieldICYStreamURLCover}
	}
	tests := []struct {
		name, meta string
		art        BroadcasterArtwork
	}{
		{"cover asset", rpBlock(title, rpCover), cover(rpCover)},
		{"https cover", rpBlock(title, "https://img.radioparadise.com/covers/l/S000000002.jpg"), cover("https://img.radioparadise.com/covers/l/S000000002.jpg")},
		{"other size directory", rpBlock(title, "http://img.radioparadise.com/covers/s/S000000003.png"), cover("http://img.radioparadise.com/covers/s/S000000003.png")},
		{"suffix case", rpBlock(title, "http://img.radioparadise.com/covers/l/S000000004.JPEG"), cover("http://img.radioparadise.com/covers/l/S000000004.JPEG")},
		{"no trailing semicolon", `StreamTitle='` + title + `';StreamUrl='` + rpCover + `'`, cover(rpCover)},

		// Generic StreamUrl values stay ignored.
		{"empty", rpBlock(title, ""), BroadcasterArtwork{}},
		{"station homepage", rpBlock(title, "https://radioparadise.com/"), BroadcasterArtwork{}},
		{"broadcaster link", rpBlock(title, "http://img.radioparadise.com/"), BroadcasterArtwork{}},
		{"covers directory", rpBlock(title, "http://img.radioparadise.com/covers/"), BroadcasterArtwork{}},
		{"another path", rpBlock(title, "http://img.radioparadise.com/logos/l/S000000001.jpg"), BroadcasterArtwork{}},
		{"another host, same path", rpBlock(title, "http://img.example.invalid/covers/l/S000000001.jpg"), BroadcasterArtwork{}},
		{"generic image elsewhere", rpBlock(title, synthArt), BroadcasterArtwork{}},
		{"not an image suffix", rpBlock(title, "http://img.radioparadise.com/covers/l/S000000001.html"), BroadcasterArtwork{}},
		{"query", rpBlock(title, rpCover+"?v=1"), BroadcasterArtwork{}},
		{"fragment", rpBlock(title, rpCover+"#x"), BroadcasterArtwork{}},
		{"port", rpBlock(title, "http://img.radioparadise.com:8080/covers/l/S000000001.jpg"), BroadcasterArtwork{}},
		{"userinfo", rpBlock(title, "http://user@img.radioparadise.com/covers/l/S000000001.jpg"), BroadcasterArtwork{}},
		{"other scheme", rpBlock(title, "ftp://img.radioparadise.com/covers/l/S000000001.jpg"), BroadcasterArtwork{}},
		{"two StreamUrl fields", rpBlock(title, rpCover) + `StreamUrl='http://img.radioparadise.com/covers/l/S000000009.jpg';`, BroadcasterArtwork{}},
		{"URL in the title text", `StreamTitle='` + title + ` StreamUrl=` + rpCover + `';`, BroadcasterArtwork{}},
		{"no StreamTitle field", `StreamUrl='` + rpCover + `';`, BroadcasterArtwork{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseICYMetadata(tt.meta)
			if got.Artwork != tt.art {
				t.Errorf("Artwork = %+v, want %+v", got.Artwork, tt.art)
			}
			if got.Title != parseStreamTitle(tt.meta) {
				t.Errorf("Title %q differs from the displayed %q", got.Title, parseStreamTitle(tt.meta))
			}
		})
	}
}

// The envelope's own artwork field keeps precedence over a StreamUrl cover.
func TestICYEnvelopeArtworkBeforeStreamURLCover(t *testing.T) {
	meta := `StreamTitle='Example Artist - text="Example Song" song_spot="M" amgArtworkURL="` + synthArt + `"';StreamUrl='` + rpCover + `';`
	got := parseICYMetadata(meta)
	if got.Artwork != (BroadcasterArtwork{URL: synthArt, Field: ArtworkFieldICYAmg}) {
		t.Fatalf("Artwork = %+v", got.Artwork)
	}
}

// The reader reports a cover with its title in one value; a block with an
// empty title reports nothing, cover or not.
func TestICYReaderReportsStreamURLCoverWithTitle(t *testing.T) {
	const metaInt = 2
	var raw bytes.Buffer
	raw.WriteString("ab")
	raw.Write(icyBlock(rpBlock("", rpCover)))
	raw.WriteString("cd")
	raw.Write(icyBlock(rpBlock("A - One", rpCover)))
	raw.WriteString("ef")
	raw.Write(icyBlock(rpBlock("A - One", "https://radioparadise.com/")))
	raw.WriteString("gh")
	var got []streamReport
	r := newIcyReader(io.NopCloser(&raw), metaInt, func(m streamReport) { got = append(got, m) })
	if _, err := io.ReadAll(r); err != nil {
		t.Fatal(err)
	}
	want := []streamReport{
		{Title: "A - One", Artwork: BroadcasterArtwork{URL: rpCover, Field: ArtworkFieldICYStreamURLCover}, from: reportICY},
		{Title: "A - One", from: reportICY},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("reports = %+v, want %+v", got, want)
	}
}

// A cover changing under the same title is a new revision but the same
// title identity (no new lookup); a new title with its own cover replaces
// it; a new title without one clears it.
func TestStreamTitleSlotCarriesStreamURLCover(t *testing.T) {
	p := &Player{}
	s := p.newStreamTitleSlotFor("https://station.example.invalid/aac")
	p.commitStreamTitleLocked(s, 4)
	c1 := BroadcasterArtwork{URL: rpCover, Field: ArtworkFieldICYStreamURLCover}
	c2 := BroadcasterArtwork{URL: "http://img.radioparadise.com/covers/l/S000000002.jpg", Field: ArtworkFieldICYStreamURLCover}
	steps := []struct {
		name          string
		meta          string
		rev, titleRev uint64
		art           BroadcasterArtwork
	}{
		{"song with cover", rpBlock("A - One", c1.URL), 1, 1, c1},
		{"repeated", rpBlock("A - One", c1.URL), 1, 1, c1},
		{"same title, cover changed", rpBlock("A - One", c2.URL), 2, 1, c2},
		{"next song, its cover", rpBlock("B - Two", c1.URL), 3, 2, c1},
		{"next song, homepage only", rpBlock("C - Three", "https://radioparadise.com/"), 4, 3, BroadcasterArtwork{}},
	}
	for _, st := range steps {
		s.setReport(parseICYMetadata(st.meta))
		e := p.StreamTitleEvidence()
		if e.Revision != st.rev || e.TitleRevision != st.titleRev || e.Artwork != st.art || e.Generation != 4 {
			t.Errorf("%s: rev %d title rev %d art %+v gen %d; want %d %d %+v 4", st.name, e.Revision, e.TitleRevision, e.Artwork, e.Generation, st.rev, st.titleRev, st.art)
		}
	}
}
