package player

// ddsonic: the stream title shown while one station replaces another. Station
// A's pipeline keeps playing, and its ICY reader and now-playing poller keep
// reading, while station B connects; what they report then is A's, not B's.
// Synthetic WAV radio over httptest with ICY metadata; no live station.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

const titleMetaInt = 4096

// icyStation serves a WAV fixture as live ICY radio. Before each metadata
// block it waits for the next entry of titles: "" sends an empty (unchanged)
// block, anything else a StreamTitle. hold delays the response headers until
// it is closed, as a slow connect does; connecting is closed when the request
// arrives.
type icyStation struct {
	srv        *httptest.Server
	titles     chan string
	connecting chan struct{}
	hold       chan struct{}
	status     int
}

func newIcyStation(t *testing.T, audio []byte, held bool, status int) *icyStation {
	t.Helper()
	s := &icyStation{
		titles:     make(chan string, 16),
		connecting: make(chan struct{}),
		hold:       make(chan struct{}),
		status:     status,
	}
	if !held {
		close(s.hold)
	}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-s.connecting:
		default:
			close(s.connecting)
		}
		select {
		case <-s.hold:
		case <-r.Context().Done():
			return
		}
		if s.status != http.StatusOK {
			w.WriteHeader(s.status)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Icy-Name", "Example Station")
		w.Header().Set("Icy-Metaint", "4096")
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		for off := 0; off < len(audio); off += titleMetaInt {
			if _, err := w.Write(audio[off:min(off+titleMetaInt, len(audio))]); err != nil {
				return
			}
			flusher.Flush()
			var title string
			select {
			case title = <-s.titles:
			case <-r.Context().Done():
				return
			}
			meta := ""
			if title != "" {
				meta = "StreamTitle='" + title + "';"
			}
			if _, err := w.Write(icyBlock(meta)); err != nil {
				return
			}
		}
		<-r.Context().Done()
	}))
	t.Cleanup(func() {
		s.srv.CloseClientConnections() // the player may still hold one
		s.srv.Close()
	})
	return s
}

func (s *icyStation) url() string { return s.srv.URL + "/live.wav" }

// send queues n metadata blocks with title, each after a 4 KiB audio block.
func (s *icyStation) send(title string, n int) {
	for range n {
		s.titles <- title
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(writeFixture(t, name, 1, 3))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func waitTitle(t *testing.T, p *Player, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for p.StreamTitle() != want {
		if time.Now().After(deadline) {
			t.Fatalf("StreamTitle() = %q, want %q", p.StreamTitle(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// playingA starts station A and waits until its first title shows.
func playingA(t *testing.T) (*Player, *icyStation) {
	t.Helper()
	p, _ := newModelPlayer(t, r12BufferMs, 2, 0, false)
	t.Cleanup(p.Stop)
	a := newIcyStation(t, readFixture(t, "a.wav"), false, http.StatusOK)
	a.send("Artist A - First Song", 1)
	if err := p.PlayAt(a.url(), 0, 0); err != nil {
		t.Fatal(err)
	}
	waitTitle(t, p, "Artist A - First Song")
	return p, a
}

// switchHeld starts station b, whose response is held, and returns the
// channel that reports PlayAt's result.
func switchHeld(t *testing.T, p *Player, b *icyStation) chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- p.PlayAt(b.url(), 0, 0) }()
	select {
	case <-b.connecting:
	case <-time.After(5 * time.Second):
		t.Fatal("station B was not requested")
	}
	return done
}

// A title station A's reader parses while station B connects is not shown
// for B, which sends none of its own.
func TestStreamTitleOfTheOldStationIsNotShownForTheNewOne(t *testing.T) {
	p, a := playingA(t)
	b := newIcyStation(t, readFixture(t, "b.wav"), true, http.StatusOK)
	done := switchHeld(t, p, b)

	a.send("Artist A - Late Song", 1)
	a.send("", 2)
	time.Sleep(200 * time.Millisecond) // A's reader parses it while B connects
	if got := p.StreamTitle(); got != "" {
		t.Errorf("while B connects, StreamTitle() = %q, want empty", got)
	}

	b.send("", 4)
	close(b.hold)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := p.StreamTitle(); got != "" {
		t.Errorf("playing B, which sent no title, StreamTitle() = %q, want empty", got)
	}
}

// Station B's own title, even one parsed before B replaces A, is shown.
func TestStreamTitleOfTheNewStationIsShown(t *testing.T) {
	p, _ := playingA(t)
	b := newIcyStation(t, readFixture(t, "b.wav"), false, http.StatusOK)
	b.send("Artist B - Opening Song", 1)
	b.send("", 4)
	if err := p.PlayAt(b.url(), 0, 0); err != nil {
		t.Fatal(err)
	}
	waitTitle(t, p, "Artist B - Opening Song")
}

// When B fails to start, A plays on, and so do its titles.
func TestStreamTitleOfTheStationStillPlayingSurvivesAFailedSwitch(t *testing.T) {
	p, a := playingA(t)
	b := newIcyStation(t, nil, false, http.StatusServiceUnavailable)
	if err := p.PlayAt(b.url(), 0, 0); err == nil {
		t.Fatal("PlayAt of an unavailable station succeeded")
	}
	waitTitle(t, p, "Artist A - First Song")
	a.send("Artist A - Next Song", 1)
	a.send("", 2)
	waitTitle(t, p, "Artist A - Next Song")
}

// A now-playing poller (as for NTS and FIP) still publishes for its own
// stream, but a fetch that completes while the next station connects is not
// shown for that station.
func TestStreamTitleFromThePollerOfTheOldStationIsNotShownForTheNewOne(t *testing.T) {
	p, _ := newModelPlayer(t, r12BufferMs, 2, 0, false)
	t.Cleanup(p.Stop)
	a := newIcyStation(t, readFixture(t, "a.wav"), false, http.StatusOK)
	a.send("", 4)
	release := make(chan struct{})
	fetches := 0
	p.RegisterStreamMetadataResolver(func(u string) (func(context.Context) (string, error), time.Duration, bool) {
		if u != a.url() {
			return nil, 0, false
		}
		return func(ctx context.Context) (string, error) {
			fetches++
			if fetches == 1 {
				return "Show A - From The API", nil
			}
			select { // the second fetch completes only when released
			case <-release:
				return "Show A - Late From The API", nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}, 10 * time.Millisecond, true
	})
	if err := p.PlayAt(a.url(), 0, 0); err != nil {
		t.Fatal(err)
	}
	waitTitle(t, p, "Show A - From The API")

	b := newIcyStation(t, readFixture(t, "b.wav"), true, http.StatusOK)
	done := switchHeld(t, p, b)
	close(release)
	time.Sleep(200 * time.Millisecond)
	if got := p.StreamTitle(); got != "" {
		t.Errorf("while B connects, StreamTitle() = %q, want empty", got)
	}
	b.send("", 4)
	close(b.hold)
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := p.StreamTitle(); got != "" {
		t.Errorf("playing B, StreamTitle() = %q, want empty", got)
	}
}

// A preloaded stream's titles, reported before the gapless swap, show once it
// plays, and the finished track's titles no longer do.
func TestStreamTitleFollowsTheGaplessSwap(t *testing.T) {
	p := newTestPlayer()
	finished, next := p.newStreamTitleSlot(), p.newStreamTitleSlot()
	p.showStreamTitle(finished) // the finished track's pipeline is left out: the swap only closes it
	finished.set("Artist A - Last Song")
	next.set("Artist B - Preloaded Song")
	waitTitle(t, p, "Artist A - Last Song")

	p.nextPipeline = &trackPipeline{gaplessToken: 1, title: next}
	p.handleGaplessSwap(1)
	waitTitle(t, p, "Artist B - Preloaded Song")
	finished.set("Artist A - Too Late")
	waitTitle(t, p, "Artist B - Preloaded Song")
}
