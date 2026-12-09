package model

// ddsonic: Station Details shows what playback detected about the station
// playing, kept apart from what the directory reported, and only while that
// exact station is the one playing (#297).

import (
	"testing"

	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

// detectingEngine is the fake engine with the player's detected source.
type detectingEngine struct {
	playbackFakeEngine
	path   string // the current pipeline's address; "" when none
	format player.SourceFormat
}

func (e *detectingEngine) DetectedSource() (string, player.SourceFormat, bool) {
	if e.path == "" || e.format.Codec == "" {
		return "", player.SourceFormat{}, false
	}
	return e.path, e.format, true
}

func (e *detectingEngine) Stop() {
	e.playbackFakeEngine.Stop()
	e.path, e.format = "", player.SourceFormat{}
}

// customStation is a station of your own, as radios.toml gives it: a name
// and an address, nothing a directory reported.
func customStation() playlist.Track {
	return playlist.Track{Path: "https://mine.example/stream", Title: "My Station", Stream: true, Realtime: true}
}

func stationDetailsView(t *testing.T, m Model, title string) string {
	t.Helper()
	libSelect(t, &m, title)
	m = libPress(t, m, "i")
	if m.infoTitle() != "Station Details" {
		t.Fatalf("i on %q opened %q", title, m.infoTitle())
	}
	return viewText(m)
}

func TestStationDetailsShowsWhatPlaybackDetected(t *testing.T) {
	mine, uno := customStation(), detailedStation()
	m := openTrending(t, mine, uno)
	eng := &detectingEngine{}
	m.player = eng

	// My Station plays: its decoder read MP3 at 44.1 kHz (not its channels),
	// and its stream sent a title.
	m.setPlaybackTrack(mine)
	eng.playing = true
	eng.path, eng.format = mine.Path, player.SourceFormat{Codec: "MP3", SampleRate: 44100}
	m.streamTitle = "Artist - Song"
	wantInView(t, stationDetailsView(t, m, "My Station"),
		[]string{"Title: My Station", "Type: Live radio", "Playing: Artist - Song",
			"Detected codec: MP3", "Detected sample rate: 44.1 kHz"},
		[]string{"Reported", "Detected channels", "Detected bitrate", "Country:", "Homepage:"})
	// The station not playing shows what the directory reported, nothing detected.
	wantInView(t, stationDetailsView(t, m, "Radio Uno"),
		[]string{"Reported codec: MP3", "Reported bitrate: 128 kbps"},
		[]string{"Detected", "Playing:"})

	// Switching to Radio Uno: its stream is not open yet, the player still
	// has My Station's. Neither station shows it.
	m.setPlaybackTrack(uno)
	m.streamTitle = ""
	for _, title := range []string{"My Station", "Radio Uno"} {
		wantInView(t, stationDetailsView(t, m, title), nil, []string{"Detected", "Playing:"})
	}

	// Radio Uno plays, FLAC 48 kHz stereo, and has sent no title yet.
	eng.path, eng.format = uno.Path, player.SourceFormat{Codec: "FLAC", SampleRate: 48000, Channels: 2}
	wantInView(t, stationDetailsView(t, m, "Radio Uno"),
		[]string{"Reported codec: MP3", "Reported bitrate: 128 kbps",
			"Detected codec: FLAC", "Detected sample rate: 48 kHz", "Detected channels: Stereo"},
		[]string{"Playing:"})
	wantInView(t, stationDetailsView(t, m, "My Station"), nil, []string{"Detected", "Playing:"})

	// Stopped: nothing is detected about anything.
	m.handleKey(libKey("s"))
	if eng.stopCalls == 0 || eng.playing {
		t.Fatalf("s did not stop playback: %d stops, playing %v", eng.stopCalls, eng.playing)
	}
	wantInView(t, stationDetailsView(t, m, "Radio Uno"), []string{"Reported codec: MP3"}, []string{"Detected", "Playing:"})
}

func TestDetectedStationValues(t *testing.T) {
	for _, tt := range []struct {
		rate, channels   int
		rateText, chText string
	}{
		{44100, 1, "44.1 kHz", "Mono"},
		{22050, 2, "22.05 kHz", "Stereo"},
		{96000, 6, "96 kHz", "6"},
		{0, 0, "", ""},
	} {
		if got := detectedRate(tt.rate); got != tt.rateText {
			t.Errorf("detectedRate(%d) = %q, want %q", tt.rate, got, tt.rateText)
		}
		if got := detectedChannels(tt.channels); got != tt.chText {
			t.Errorf("detectedChannels(%d) = %q, want %q", tt.channels, got, tt.chText)
		}
	}
}

// An Ogg FLAC station's own STREAMINFO: its codec, rate and bit depth, not
// the device's output.
func TestStationDetailsShowsADeclaredBitDepth(t *testing.T) {
	mine, uno := customStation(), detailedStation()
	m := openTrending(t, mine, uno)
	eng := &detectingEngine{}
	m.player = eng
	m.setPlaybackTrack(uno)
	eng.playing = true
	eng.path, eng.format = uno.Path, player.SourceFormat{Codec: "Ogg FLAC", SampleRate: 48000, Channels: 2, BitDepth: 24}
	wantInView(t, stationDetailsView(t, m, "Radio Uno"),
		[]string{"Title: Radio Uno", "Detected codec: Ogg FLAC", "Detected sample rate: 48 kHz",
			"Detected channels: Stereo", "Detected bit depth: 24-bit"},
		[]string{"Playing:", "44.1 kHz"})

	// A source that declares no depth shows none.
	eng.format = player.SourceFormat{Codec: "MP3", SampleRate: 44100}
	wantInView(t, stationDetailsView(t, m, "Radio Uno"), []string{"Detected codec: MP3"}, []string{"bit depth"})
}
