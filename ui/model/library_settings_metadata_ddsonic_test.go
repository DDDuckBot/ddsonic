package model

// ddsonic: Settings → Metadata Enrichment (#41, #318). The lookup is wired
// to the local httptest fixture service (fxService) before anyone opts in,
// as main wires it; nothing here reaches a real host.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/library"
)

// metadataSettingsModel is localSong queued on a fake engine, the library
// showing Settings, the lookup wired to fx with enrichment configured as on
// says, and changes saved by s.
func metadataSettingsModel(t *testing.T, fx *fxService, s *fakeArtworkSaver, on bool) (Model, inbox) {
	t.Helper()
	engine := &playbackFakeEngine{}
	m := newAdmissionModel(engine, localSong)
	m.SetLibrary(library.Menu("Music", library.Entry{Title: "Settings", Open: library.Settings()}))
	m.SetArtworkSetting(false, nil, nil)
	m.SetMetadataEnrichment(on)
	in := make(inbox, 16)
	if err := m.SetMetadataLookup(fx.client(t), in.send); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.CloseMetadataLookup)
	m.SetMetadataSetting(s.save)
	m = resized(t, m, 120, 40)
	for _, k := range []string{"l", "G", "k", "k", "l"} { // Settings, the category before Music Sources and Playback
		m = libPress(t, m, k)
	}
	if libCrumb(m) != "Music / Settings / Metadata & Lyrics" || m.libTop().entries[m.libTop().cursor].Setting != library.SettingMetadata {
		t.Fatalf("setup: at %q, want Settings → Metadata & Lyrics on Metadata Enrichment", libCrumb(m))
	}
	return m, in
}

// metadataRow is the Metadata Enrichment row as the screen shows it.
func metadataRow(t *testing.T, m Model) string {
	t.Helper()
	for line := range strings.SplitSeq(stripAnsi(m.View().Content), "\n") {
		if strings.Contains(line, "Metadata Enrichment") && !strings.Contains(line, "?") {
			return strings.Join(strings.Fields(strings.Trim(line, "│> ")), " ")
		}
	}
	t.Fatalf("no Metadata Enrichment row:\n%s", stripAnsi(m.View().Content))
	return ""
}

// The disclosure the question shows before enrichment can be turned on:
// what goes where, what stays, and what is never sent.
var metadataDisclosure = []string{
	"Artist and title go to MusicBrainz",
	"album stays on this machine",
	"release ID goes to the Cover Art Archive",
	"Spotify tracks are never sent",
}

// Off by default, with the lookup built and a track playing, nothing is
// sent. Enter asks first, saying what would be sent where; only y turns it
// on, saved and in effect at once. Any other answer keeps it off and
// sends nothing.
func TestMetadataSettingAsksBeforeTurningOn(t *testing.T) {
	fx := newFxService(t)
	s := &fakeArtworkSaver{}
	m, in := metadataSettingsModel(t, fx, s, false)
	m = playLocal(m, localSong)
	in.none(t, "off by default")
	if got := metadataRow(t, m); got != "Metadata Enrichment Off" {
		t.Fatalf("row = %q, want Off", got)
	}

	for _, answer := range []string{"n", "esc", "q", "enter"} {
		m = libPress(t, m, "enter")
		screen := stripAnsi(m.View().Content)
		for _, want := range metadataDisclosure {
			if !strings.Contains(screen, want) {
				t.Errorf("the question does not say %q:\n%s", want, screen)
			}
		}
		if m.quitting || len(s.saved) != 0 || len(fx.hits()) != 0 {
			t.Fatalf("asking: quitting %v, saved %v, requests %q", m.quitting, s.saved, fx.hits())
		}
		m = libPress(t, m, answer)
		m = playLocal(m, localSong)
		in.none(t, "answered "+answer)
		if got := metadataRow(t, m); got != "Metadata Enrichment Off" || len(s.saved) != 0 || len(fx.hits()) != 0 || m.quitting {
			t.Fatalf("answered %s: row %q, saved %v, requests %q, quitting %v", answer, got, s.saved, fx.hits(), m.quitting)
		}
		if strings.Contains(stripAnsi(m.View().Content), metadataDisclosure[0]) {
			t.Fatalf("answered %s: the question is still shown", answer)
		}
	}

	m = libPress(t, m, "enter")
	m = libPress(t, m, "y")
	if got := metadataRow(t, m); got != "Metadata Enrichment On" || !slices.Equal(s.saved, []bool{true}) {
		t.Fatalf("y: row %q, saved %v; want On, [true]", got, s.saved)
	}
	m = update(m, in.next(t)) // the track playing is looked up at once
	if got := infoText(m); !strings.Contains(got, "MusicBrainz recording") || strings.Contains(got, wantHint) {
		t.Errorf("on: Track Info shows no lookup:\n%s", got)
	}
}

// A save that fails turning it on keeps it off: nothing is sent, and the
// status line says why.
func TestMetadataSettingFailedSaveStaysOff(t *testing.T) {
	fx := newFxService(t)
	m, in := metadataSettingsModel(t, fx, &fakeArtworkSaver{err: errors.New("disk full")}, false)
	m = playLocal(m, localSong)
	m = libPress(t, m, "enter")
	m = libPress(t, m, "y")
	m = playLocal(m, localSong)
	in.none(t, "save failed")
	if got := metadataRow(t, m); got != "Metadata Enrichment Off" || len(fx.hits()) != 0 {
		t.Errorf("row %q, requests %q; want Off and none", got, fx.hits())
	}
	if screen := stripAnsi(m.View().Content); !strings.Contains(screen, "disk full") {
		t.Errorf("the failure is not shown:\n%s", screen)
	}
}

// Turning it off needs no question and takes effect at once: the lookup in
// flight is cancelled, its answer is refused, and no later playback is
// sent. A save that fails still turns it off for this session, and says
// it was not saved.
func TestMetadataSettingOffCancelsInFlight(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
	}{{"saved", nil}, {"save failed", errors.New("disk full")}} {
		t.Run(tt.name, func(t *testing.T) {
			fx := newFxService(t)
			s := &fakeArtworkSaver{err: tt.err}
			m, in := metadataSettingsModel(t, fx, s, true)
			fx.held()
			m = playLocal(m, localSong)
			fx.waitHits(t, 1)

			m = libPress(t, m, "enter")
			if got := metadataRow(t, m); got != "Metadata Enrichment Off" {
				t.Fatalf("row = %q, want Off at once", got)
			}
			fx.waitCancelled(t, 1)
			if tt.err == nil && !slices.Equal(s.saved, []bool{false}) {
				t.Errorf("saved %v, want [false]", s.saved)
			}
			if tt.err != nil && !strings.Contains(stripAnsi(m.View().Content), "not saved: disk full") {
				t.Errorf("the failure is not shown:\n%s", stripAnsi(m.View().Content))
			}
			select { // a cancelled lookup may still answer; it is refused
			case msg := <-in:
				m = update(m, msg)
			default:
			}
			m = playLocal(m, localSong)
			in.none(t, "off")
			if n := len(fx.hits()); n != 1 {
				t.Errorf("%d requests, want only the cancelled one: %q", n, fx.hits())
			}
			if got := infoText(m); strings.Contains(got, "MusicBrainz") || !strings.Contains(got, wantHint) {
				t.Errorf("off: Track Info\n%s", got)
			}
		})
	}
}

// Turning enrichment off cancels a verified release's front cover still on
// its way: the load ends with the cancellation, not at its timeout, and the
// Cover Art Archive request is cancelled.
func TestMetadataOffCancelsCoverInFlight(t *testing.T) {
	fx := newFxService(t)
	fx.cover = fxCoverPNG(t)
	m, _ := coverModel(t, fx, &fakeArt{})
	key := m.lookupCoverKey()
	load := m.lookupCoverLoad(key)
	if load == nil {
		t.Fatal("setup: no cover load")
	}
	fx.held()
	done := make(chan error, 1)
	go func() {
		_, err := load(context.Background(), artwork.Ref{Key: key})
		done <- err
	}()
	fx.waitHits(t, 2) // the search, then the cover
	m.SetMetadataEnrichment(false)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("cover load ended with %v, want it cancelled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the cover load was not cancelled")
	}
	fx.waitCancelled(t, 1)
}
