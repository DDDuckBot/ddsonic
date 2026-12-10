package player

// ddsonic: broadcaster-supplied current-track artwork from ICY metadata
// (Cover Duck, #38). Only a field the station names as artwork, in the
// key=value StreamTitle envelope #84 recorded (`text`, `song_spot`,
// `cartcutId`, `amgArtworkURL`), is a candidate; a URL anywhere else, in the
// title or in a generic StreamUrl, never is (the one grounded StreamUrl
// cover form is icy_streamurl_cover_ddsonic_test.go's). The displayed title is unchanged. Every
// value here is synthetic: no real station's sample is retained, so the
// envelope's shape follows #84's recorded key names and nothing more.

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

const synthArt = "https://art.example.invalid/covers/0001.jpg"

func envelope(artURL string) string {
	return `StreamTitle='Example Artist - text="Example Song" song_spot="M" cartcutId="0000000001" amgArtworkURL="` + artURL + `"';StreamUrl='';`
}

func TestICYMetadataArtworkIsOnlyTheNamedField(t *testing.T) {
	const want = "Example Artist - Example Song"
	tests := []struct {
		name, meta, title, art string
	}{
		{"named https field", envelope(synthArt), want, synthArt},
		{"named http field", envelope("http://art.example.invalid/a.jpg"), want, "http://art.example.invalid/a.jpg"},
		{"field first in the tail", `StreamTitle='text="Example Song" amgArtworkURL="` + synthArt + `" song_spot="M"';`, "Example Song", synthArt},

		// Never artwork: a URL that is not the named field.
		{"url in a plain title", `StreamTitle='Example Artist - Example Song ` + synthArt + `';`, "Example Artist - Example Song " + synthArt, ""},
		{"url in StreamUrl", `StreamTitle='Example Artist - Example Song';StreamUrl='` + synthArt + `';`, "Example Artist - Example Song", ""},
		// Pretty Good Duck: no StreamUrl convention is grounded, so neither
		// an image-shaped cover path nor a station homepage is artwork.
		{"cover-shaped StreamUrl", `StreamTitle='Example Artist - Example Song';StreamUrl='https://img.example.invalid/covers/l/B000000001.jpg';`, "Example Artist - Example Song", ""},
		{"homepage StreamUrl", `StreamTitle='Example Artist - Example Song';StreamUrl='https://station.example.invalid/';`, "Example Artist - Example Song", ""},
		{"StreamUrl beside an envelope", `StreamTitle='Example Artist - text="Example Song" song_spot="M"';StreamUrl='` + synthArt + `';`, "Example Artist - Example Song", ""},
		{"field before the envelope", `StreamTitle='amgArtworkURL="` + synthArt + `" text="Example Song" song_spot="M"';`, `amgArtworkURL="` + synthArt + `" Example Song`, ""},
		{"field without text=", `StreamTitle='Example Song amgArtworkURL="` + synthArt + `"';`, `Example Song amgArtworkURL="` + synthArt + `"`, ""},
		{"field quoted inside text", `StreamTitle='text="Song amgArtworkURL=" song_spot="M"';`, "Song amgArtworkURL=", ""},
		{"similar key", `StreamTitle='text="Example Song" song_spot="M" xamgArtworkURL="` + synthArt + `"';`, "Example Song", ""},

		// Missing and malformed.
		{"empty field", envelope(""), want, ""},
		{"no field", `StreamTitle='text="Example Show" song_spot="T" cartcutId="0"';`, "Example Show", ""},
		{"unterminated tail", `StreamTitle='text="Example Song" song_spot="M" amgArtworkURL="` + synthArt + `';`, "Example Song", ""},
		{"duplicate field", `StreamTitle='text="Example Song" song_spot="M" amgArtworkURL="` + synthArt + `" amgArtworkURL="https://other.example.invalid/b.jpg"';`, "Example Song", ""},
		{"no stream title", `StreamUrl='` + synthArt + `';`, "", ""},

		// Unsafe or unusable addresses.
		{"file scheme", envelope("file:///etc/passwd"), want, ""},
		{"data scheme", envelope("data:image/png;base64,AAAA"), want, ""},
		{"javascript scheme", envelope("javascript:alert(1)"), want, ""},
		{"ftp scheme", envelope("ftp://art.example.invalid/a.jpg"), want, ""},
		{"relative", envelope("/covers/0001.jpg"), want, ""},
		{"scheme-relative", envelope("//art.example.invalid/a.jpg"), want, ""},
		{"no host", envelope("https:///a.jpg"), want, ""},
		{"userinfo", envelope("https://user:secret@art.example.invalid/a.jpg"), want, ""},
		{"space", envelope("https://art.example.invalid/a b.jpg"), want, ""},
		{"control byte", envelope("https://art.example.invalid/a\x01.jpg"), want, ""},
		{"overlong", envelope("https://art.example.invalid/" + strings.Repeat("a", maxBroadcasterArtworkURL)), want, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseICYMetadata(tt.meta)
			if got.Title != tt.title {
				t.Errorf("Title = %q, want %q", got.Title, tt.title)
			}
			if got.Title != parseStreamTitle(tt.meta) {
				t.Errorf("Title %q differs from the displayed title %q", got.Title, parseStreamTitle(tt.meta))
			}
			if got.Artwork.URL != tt.art {
				t.Errorf("Artwork.URL = %q, want %q", got.Artwork.URL, tt.art)
			}
			wantField := ""
			if tt.art != "" {
				wantField = ArtworkFieldICYAmg
			}
			if got.Artwork.Field != wantField {
				t.Errorf("Artwork.Field = %q, want %q", got.Artwork.Field, wantField)
			}
		})
	}
}

// The ICY reader reports the parsed block, artwork with title, as one value.
func TestICYReaderReportsArtworkWithTitle(t *testing.T) {
	const metaInt = 4
	var raw bytes.Buffer
	raw.WriteString("abcd")
	raw.Write(icyBlock(envelope(synthArt)))
	raw.WriteString("efgh")
	raw.Write(icyBlock(`StreamTitle='Next Artist - Next Song';`))
	raw.WriteString("ijkl")

	var got []streamReport
	r := newIcyReader(io.NopCloser(&raw), metaInt, func(m streamReport) { got = append(got, m) })
	audio, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if string(audio) != "abcdefghijkl" {
		t.Fatalf("audio = %q", audio)
	}
	want := []streamReport{
		{Title: "Example Artist - Example Song", Artwork: BroadcasterArtwork{URL: synthArt, Field: ArtworkFieldICYAmg}, from: reportICY},
		{Title: "Next Artist - Next Song", from: reportICY},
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

// The slot publishes artwork in the same evidence value as its title, under
// the same revision: a change of either is a new revision, and an ICY report
// without artwork, or any report of a new title, clears it, so a previous
// song's artwork never outlives it.
func TestStreamTitleSlotCarriesArtworkInOneRevision(t *testing.T) {
	p := &Player{}
	s := p.newStreamTitleSlotFor("https://station.example.invalid/stream")
	p.commitStreamTitleLocked(s, 7)

	art := BroadcasterArtwork{URL: synthArt, Field: ArtworkFieldICYAmg}
	steps := []struct {
		name    string
		report  func()
		rev     uint64
		title   string
		artwork BroadcasterArtwork
	}{
		{"first song with artwork", func() { s.setReport(streamReport{Title: "A - One", Artwork: art, from: reportICY}) }, 1, "A - One", art},
		{"same block repeated", func() { s.setReport(streamReport{Title: "A - One", Artwork: art, from: reportICY}) }, 1, "A - One", art},
		{"same title, artwork withdrawn", func() { s.setReport(streamReport{Title: "A - One", from: reportICY}) }, 2, "A - One", BroadcasterArtwork{}},
		{"same title, artwork again", func() { s.setReport(streamReport{Title: "A - One", Artwork: art, from: reportICY}) }, 3, "A - One", art},
		{"next song without artwork", func() { s.setReport(streamReport{Title: "B - Two", from: reportICY}) }, 4, "B - Two", BroadcasterArtwork{}},
		{"back to the first song", func() { s.setReport(streamReport{Title: "A - One", Artwork: art, from: reportICY}) }, 5, "A - One", art},
		{"a title-only source, same title, keeps it", func() { s.set("A - One") }, 5, "A - One", art},
		{"a title-only source, new title, clears it", func() { s.set("C - Three") }, 6, "C - Three", BroadcasterArtwork{}},
	}
	for _, st := range steps {
		st.report()
		e := p.StreamTitleEvidence()
		if e.Pipeline != s.id || e.Generation != 7 || !e.Installed {
			t.Fatalf("%s: identity = %+v", st.name, e)
		}
		if e.Revision != st.rev || e.Title != st.title || e.Artwork != st.artwork {
			t.Errorf("%s: evidence = rev %d %q %+v; want rev %d %q %+v", st.name, e.Revision, e.Title, e.Artwork, st.rev, st.title, st.artwork)
		}
	}
}

// An empty title is never reported, so artwork without a title is not either.
func TestICYArtworkWithoutTitleIsNotReported(t *testing.T) {
	const metaInt = 2
	var raw bytes.Buffer
	raw.WriteString("ab")
	raw.Write(icyBlock(`StreamTitle='';StreamUrl='` + synthArt + `';`))
	raw.WriteString("cd")
	called := false
	r := newIcyReader(io.NopCloser(&raw), metaInt, func(streamReport) { called = true })
	if _, err := io.ReadAll(r); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("an empty StreamTitle was reported")
	}
}
