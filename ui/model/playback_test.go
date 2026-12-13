package model

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/bjarneo/cliamp/history"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

type playbackFakeEngine struct {
	playing            bool
	gaplessAdvanced    bool
	drained            bool
	paused             bool
	live               bool
	seekable           bool
	position           time.Duration
	duration           time.Duration
	lastPlayedFinished player.FinishedTrack
	playCalls          []string
	seekCalls          []time.Duration
	playAtOffsets      []time.Duration
	preloadCalls       []string
	preloadErr         error
	clearPreloadCalls  int
	stopCalls          int
	playGeneration     uint64
	preloadGeneration  uint64
	hasPreload         bool
	eqBands            [eqBandCount]float64
	titleEvidence      player.StreamTitleEvidence
	muted              bool
	streamErr          error // ddsonic (#330): the current track's decoder error
}

func (f *playbackFakeEngine) Play(path string, _ time.Duration) error {
	f.playing = true
	f.paused = false
	f.playCalls = append(f.playCalls, path)
	return nil
}
func (f *playbackFakeEngine) PlayAt(path string, dur, offset time.Duration) error {
	f.playAtOffsets = append(f.playAtOffsets, offset)
	return f.Play(path, dur)
}
func (f *playbackFakeEngine) SetPlaybackGeneration(generation uint64) {
	f.playGeneration = generation
}
func (f *playbackFakeEngine) PlayAtForGeneration(path string, dur, offset time.Duration, generation uint64) error {
	if f.playGeneration != generation {
		return nil
	}
	return f.PlayAt(path, dur, offset)
}
func (f *playbackFakeEngine) Preload(path string, _ time.Duration) error {
	f.preloadCalls = append(f.preloadCalls, path)
	return nil
}
func (f *playbackFakeEngine) BeginPreload() uint64 {
	f.preloadGeneration++
	return f.preloadGeneration
}
func (f *playbackFakeEngine) PreloadForGeneration(path string, dur time.Duration, generation uint64) error {
	if f.preloadGeneration != generation {
		return nil
	}
	if f.preloadErr != nil {
		f.preloadCalls = append(f.preloadCalls, path)
		return f.preloadErr
	}
	return f.Preload(path, dur)
}
func (f *playbackFakeEngine) ClearPreload() {
	f.clearPreloadCalls++
	f.preloadGeneration++
	f.hasPreload = false
}
func (f *playbackFakeEngine) Stop() {
	f.stopCalls++
	f.playing, f.paused = false, false
}
func (f *playbackFakeEngine) Close()       {}
func (f *playbackFakeEngine) TogglePause() { f.paused = !f.paused }
func (f *playbackFakeEngine) Seek(d time.Duration) error {
	f.seekCalls = append(f.seekCalls, d)
	return nil
}
func (f *playbackFakeEngine) IsPlaying() bool    { return f.playing }
func (f *playbackFakeEngine) IsPaused() bool     { return f.paused }
func (f *playbackFakeEngine) Drained() bool      { return f.drained }
func (f *playbackFakeEngine) HasPreload() bool   { return f.hasPreload }
func (f *playbackFakeEngine) Seekable() bool     { return f.seekable }
func (f *playbackFakeEngine) IsStreamSeek() bool { return false }
func (f *playbackFakeEngine) IsLiveStream() bool { return f.live }
func (f *playbackFakeEngine) GaplessAdvanced() bool {
	if !f.gaplessAdvanced {
		return false
	}
	f.gaplessAdvanced = false
	return true
}
func (f *playbackFakeEngine) LastPlayed() player.FinishedTrack { return f.lastPlayedFinished }
func (f *playbackFakeEngine) Position() time.Duration          { return f.position }
func (f *playbackFakeEngine) Duration() time.Duration          { return f.duration }
func (f *playbackFakeEngine) PositionAndDuration() (time.Duration, time.Duration) {
	return f.position, f.duration
}
func (f *playbackFakeEngine) SetMuted(on bool)                 { f.muted = on }
func (f *playbackFakeEngine) Muted() bool                      { return f.muted }
func (f *playbackFakeEngine) SetVolume(float64)                {}
func (f *playbackFakeEngine) Volume() float64                  { return 0 }
func (f *playbackFakeEngine) SetSpeed(float64)                 {}
func (f *playbackFakeEngine) Speed() float64                   { return 1 }
func (f *playbackFakeEngine) ToggleMono()                      {}
func (f *playbackFakeEngine) Mono() bool                       { return false }
func (f *playbackFakeEngine) SetEQBand(band int, gain float64) { f.eqBands[band] = gain }
func (f *playbackFakeEngine) EQBands() [10]float64             { return f.eqBands }
func (f *playbackFakeEngine) StreamErr() error                 { return f.streamErr }
func (f *playbackFakeEngine) StreamTitle() string              { return "" }
func (f *playbackFakeEngine) StreamTitleEvidence() player.StreamTitleEvidence {
	return f.titleEvidence
}
func (f *playbackFakeEngine) StreamBytes() (downloaded, total int64) { return 0, 0 }
func (f *playbackFakeEngine) SamplesInto([]float64) int              { return 0 }
func (f *playbackFakeEngine) WaveformSamplesInto([]float64) int      { return 0 }
func (f *playbackFakeEngine) StereoSamplesInto([][2]float64) int     { return 0 }
func (f *playbackFakeEngine) SampleRate() int                        { return 44100 }

func TestStreamPlayedNotifiesOnceWithoutResume(t *testing.T) {
	track := playlist.Track{Title: "Show", Path: "https://example.com/show.mp3", Stream: true}
	pl := playlist.New()
	pl.Add(track)
	notifier := &fakeNotifier{}
	m := Model{
		player:    &playbackFakeEngine{playing: true},
		playlist:  pl,
		notifier:  notifier,
		buffering: true,
	}
	m.requests.stream = 1

	updated, _ := m.Update(streamPlayedMsg{path: track.Path, gen: 1})
	m = updated.(Model)
	if len(notifier.updates) != 1 {
		t.Fatalf("notifier updates = %d, want exactly 1", len(notifier.updates))
	}
}

func TestPlayStreamCmdSkipsSupersededGeneration(t *testing.T) {
	player := &playbackFakeEngine{}
	player.SetPlaybackGeneration(1)
	started := make(chan struct{})
	continueStart := make(chan struct{})
	cmd := playStreamCmd(player, "https://example.com/stream", 0, func() time.Duration {
		close(started)
		<-continueStart
		return 0
	}, 1)
	finished := make(chan tea.Msg, 1)
	go func() { finished <- cmd() }()
	<-started

	player.SetPlaybackGeneration(2)
	close(continueStart)
	<-finished
	if len(player.playCalls) != 0 {
		t.Fatalf("Play calls = %v, want none", player.playCalls)
	}
}

func TestPreloadStreamCmdSkipsSupersededGeneration(t *testing.T) {
	player := &playbackFakeEngine{}
	preloadGen := player.BeginPreload()
	cmd := preloadStreamCmd(player, "https://example.com/stream", 0, 1, preloadGen)
	player.BeginPreload()

	_ = cmd()
	if len(player.preloadCalls) != 0 {
		t.Fatalf("Preload calls = %v, want none", player.preloadCalls)
	}
}

func TestStreamPlayedResumeKeepsNextTrackPreload(t *testing.T) {
	current := playlist.Track{
		Title: "Saved show", Path: "https://example.com/shows/saved-show.mp3", Stream: true, DurationSecs: 3600,
	}
	next := playlist.Track{Title: "Next", Path: "/tmp/next.mp3", DurationSecs: 180}
	pl := playlist.New()
	pl.Add(current, next)
	player := &playbackFakeEngine{playing: true, seekable: true, duration: time.Hour}
	notifier := &fakeNotifier{}
	m := Model{player: player, playlist: pl, notifier: notifier, buffering: true}
	m.SetResume(current.Path, 90)
	m.requests.stream = 1

	updated, cmd := m.Update(streamPlayedMsg{path: current.Path, gen: 1})
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("streamPlayedMsg command = nil, want the next track's preload")
	}
	if len(player.seekCalls) != 1 || player.seekCalls[0] != 90*time.Second {
		t.Fatalf("Seek calls = %v, want [1m30s]", player.seekCalls)
	}
	if m.resume.path != "" {
		t.Fatalf("resume state = %+v, want spent", m.resume)
	}
	if !m.preloading {
		t.Fatal("next track preload was not armed while resuming")
	}
	if len(notifier.updates) != 1 {
		t.Fatalf("notifier updates = %d, want exactly 1", len(notifier.updates))
	}
}

func TestQuitCapturesStreamResumePosition(t *testing.T) {
	track := playlist.Track{
		Title:        "Partly played show",
		Path:         "https://example.com/shows/partly-played.mp3",
		Stream:       true,
		DurationSecs: 3600,
	}
	context := []playlist.Track{
		{Title: "Earlier", Path: "https://example.com/shows/earlier.mp3", Stream: true},
		track,
		{Title: "Later", Path: "https://example.com/shows/later.mp3", Stream: true},
	}
	player := &playbackFakeEngine{playing: true, position: 12*time.Minute + 34*time.Second}
	m := Model{player: player, playingTrack: track, playingTrackActive: true, playbackContext: context}

	m.quit()
	if m.exitResume.path != track.Path || m.exitResume.secs != 754 {
		t.Fatalf("exit resume = (%q, %d), want (%q, 754)", m.exitResume.path, m.exitResume.secs, track.Path)
	}
	gotContext, gotIndex := m.ResumeContext()
	if len(gotContext) != 3 || gotIndex != 1 || gotContext[gotIndex].Path != track.Path {
		t.Fatalf("exit context = len:%d index:%d tracks:%+v", len(gotContext), gotIndex, gotContext)
	}
}

func TestNavTrackPlaybackKeepsCompleteAlbumContext(t *testing.T) {
	player := &playbackFakeEngine{}
	p := playlist.New()
	album := []playlist.Track{
		{Title: "One", Path: "https://example.com/one", Stream: true},
		{Title: "Two", Path: "https://example.com/two", Stream: true},
		{Title: "Three", Path: "https://example.com/three", Stream: true},
	}
	m := Model{
		player:   player,
		playlist: p,
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
		navBrowser: navBrowserState{
			tracks: album,
			cursor: 1,
		},
	}
	m.SetResumeSaver(func(playlist.Track, int, []playlist.Track, int) {})

	if cmd := m.handleNavTrackListKey(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd == nil {
		t.Fatal("handleNavTrackListKey(Enter) = nil, want playback command")
	}
	if len(m.playbackContext) != 3 || m.playbackContext[0].Title != "One" || m.playbackContext[2].Title != "Three" {
		t.Fatalf("playback context = %+v, want complete album", m.playbackContext)
	}
	if tracks := p.Tracks(); len(tracks) != 2 || tracks[0].Title != "Two" {
		t.Fatalf("live queue = %+v, want playback queue from selected track", tracks)
	}
}

func TestBeginPlaybackPersistsActualTrackAndCompleteContextImmediately(t *testing.T) {
	player := &playbackFakeEngine{}
	pl := playlist.New()
	album := make([]playlist.Track, 12)
	for i := range album {
		album[i] = playlist.Track{Title: fmt.Sprintf("Track %d", i+1), Path: fmt.Sprintf("https://example.com/%d", i+1), Stream: true}
	}
	m := Model{player: player, playlist: pl}
	var savedTrack playlist.Track
	var savedContext []playlist.Track
	var savedIndex, savedPosition int
	m.SetResumeSaver(func(track playlist.Track, positionSec int, context []playlist.Track, contextIndex int) {
		savedTrack = track
		savedPosition = positionSec
		savedContext = context
		savedIndex = contextIndex
	})
	album = playlist.WithPlaybackContext(album)
	pl.Add(album[11])

	m.beginPlaybackTrack(album[11])

	if savedTrack.Title != "Track 12" || savedIndex != 11 || savedPosition != 0 {
		t.Fatalf("saved playback = track:%q index:%d position:%d", savedTrack.Title, savedIndex, savedPosition)
	}
	if len(savedContext) != 12 {
		t.Fatalf("saved context length = %d, want 12", len(savedContext))
	}
}

func TestTickResumeSavePersistsPositionAndThrottlesWrites(t *testing.T) {
	track := playlist.Track{Title: "Track 12", Path: "https://example.com/12", Stream: true}
	player := &playbackFakeEngine{playing: true}
	pl := playlist.New()
	pl.Add(track)
	m := Model{player: player, playlist: pl, playingTrack: track, playingTrackActive: true, playbackContext: []playlist.Track{track}}
	var positions []int
	m.SetResumeSaver(func(_ playlist.Track, positionSec int, _ []playlist.Track, _ int) {
		positions = append(positions, positionSec)
	})
	base := time.Now()
	player.position = 42 * time.Second

	m.tickResumeSave(base)
	player.position = 43 * time.Second
	m.tickResumeSave(base.Add(time.Second))
	player.position = 47 * time.Second
	m.tickResumeSave(base.Add(resumeSaveInterval))

	if !slices.Equal(positions, []int{42, 47}) {
		t.Fatalf("saved positions = %v, want [42 47]", positions)
	}
}

func TestNavTrackListQueueStartsQueuedTrackWhenStopped(t *testing.T) {
	player := &playbackFakeEngine{}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Existing", Path: "https://example.com/existing", Stream: true},
		{Title: "Other", Path: "https://example.com/other", Stream: true},
	})
	p.SetIndex(0)

	m := Model{
		player:   player,
		playlist: p,
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
		navBrowser: navBrowserState{
			tracks: []playlist.Track{
				{Title: "Queued", Path: "https://example.com/queued", Stream: true},
			},
		},
	}

	cmd := m.handleNavTrackListKey(tea.KeyPressMsg{Text: "q"})
	if cmd == nil {
		t.Fatal("handleNavTrackListKey(q) = nil, want command")
	}
	if current, idx := m.playlist.Current(); current.Title != "Queued" || idx != 2 {
		t.Fatalf("current = (%q,%d), want (\"Queued\",2)", current.Title, idx)
	}
	if m.plCursor != 2 {
		t.Fatalf("plCursor = %d, want 2", m.plCursor)
	}
	if p.QueueLen() != 0 {
		t.Fatalf("QueueLen() = %d, want 0 after starting queued track", p.QueueLen())
	}
}

func TestTogglePlayPauseRestartsQueuedCurrentTrack(t *testing.T) {
	player := &playbackFakeEngine{}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Base", Path: "base.mp3", DurationSecs: 180},
		{Title: "Queued", Path: "queued.mp3", DurationSecs: 180},
	})
	p.SetIndex(0)
	p.Queue(1)
	if track, ok := p.Next(); !ok || track.Title != "Queued" {
		t.Fatalf("Next() = (%q,%t), want (\"Queued\",true)", track.Title, ok)
	}
	if !p.CurrentIsQueued() {
		t.Fatal("CurrentIsQueued() = false, want true")
	}

	m := Model{
		player:   player,
		playlist: p,
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
	}

	if cmd := m.togglePlayPause(); cmd != nil {
		_ = cmd()
	}

	if len(player.playCalls) != 1 || player.playCalls[0] != "queued.mp3" {
		t.Fatalf("playCalls = %v, want [queued.mp3]", player.playCalls)
	}
	if current, idx := m.playlist.Current(); current.Title != "Queued" || idx != 1 {
		t.Fatalf("current = (%q,%d), want (\"Queued\",1)", current.Title, idx)
	}
}

func TestPlayCurrentTrackUnplayableUsesSelectionOrder(t *testing.T) {
	player := &playbackFakeEngine{}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Queued", Path: "https://example.com/queued", Stream: true},
		{Title: "Missing", Unplayable: true},
		{Title: "Replacement", Path: "https://example.com/replacement", Stream: true},
	})
	p.SetIndex(1)
	p.Queue(0)

	m := Model{
		player:   player,
		playlist: p,
		provider: commandsTestProvider{name: "Test"},
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
	}
	m.requests.tracks = 1

	cmd := m.playCurrentTrack()
	if cmd == nil {
		t.Fatal("playCurrentTrack() = nil, want command")
	}
	if idx := m.playlist.Index(); idx != 2 {
		t.Fatalf("playlist.Index() = %d, want 2", idx)
	}
	if m.plCursor != 2 {
		t.Fatalf("plCursor = %d, want 2", m.plCursor)
	}
	if m.status.text != "Track unavailable, skipping…" {
		t.Fatalf("status.text = %q, want %q", m.status.text, "Track unavailable, skipping…")
	}
	if m.status.kind != feedbackWarning {
		t.Fatalf("status.kind = %v, want %v", m.status.kind, feedbackWarning)
	}
	if p.QueueLen() != 1 {
		t.Fatalf("QueueLen() = %d, want 1", p.QueueLen())
	}
}

func TestPlayCurrentTrackUnplayableStopsWhenNoReplacementExists(t *testing.T) {
	player := &playbackFakeEngine{playing: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Playing", Path: "playing.mp3", DurationSecs: 2},
		{Title: "Missing", Unplayable: true},
	})
	p.SetIndex(1)

	m := Model{
		player:   player,
		playlist: p,
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
	}

	if cmd := m.playCurrentTrack(); cmd != nil {
		t.Fatalf("playCurrentTrack() = %v, want nil", cmd)
	}
	if len(player.playCalls) != 0 {
		t.Fatalf("playCalls = %v, want none", player.playCalls)
	}
	if player.IsPlaying() {
		t.Fatal("player.IsPlaying() = true, want false")
	}
	if _, idx := m.playlist.Current(); idx != 1 {
		t.Fatalf("current index = %d, want 1", idx)
	}
	if m.status.text != "No available tracks" {
		t.Fatalf("status.text = %q, want %q", m.status.text, "No available tracks")
	}
	if m.status.kind != feedbackWarning {
		t.Fatalf("status.kind = %v, want %v", m.status.kind, feedbackWarning)
	}
}

func modelAfterProviderPlaylistLoadWhilePlaying(t *testing.T) (Model, *playbackFakeEngine) {
	t.Helper()

	player := &playbackFakeEngine{playing: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Old", Path: "old.mp3", DurationSecs: 180},
	})
	p.SetIndex(0)

	m := Model{
		player:   player,
		playlist: p,
		provider: commandsTestProvider{name: "Test"},
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
	}
	m.requests.tracks = 1

	updated, _ := m.Update(tracksLoadedMsg{
		tracks: []playlist.Track{
			{Title: "New 1", Path: "new1.mp3", DurationSecs: 180},
			{Title: "New 2", Path: "new2.mp3", DurationSecs: 180},
		},
		providerName: "Test",
		gen:          1,
	})
	m = updated.(Model)

	return m, player
}

func TestProviderPlaylistLoadWhilePlayingKeepsNowPlayingTrack(t *testing.T) {
	m, player := modelAfterProviderPlaylistLoadWhilePlaying(t)

	track, idx := m.currentPlaybackTrack()
	if idx < 0 || track.Title != "Old" {
		t.Fatalf("currentPlaybackTrack() = (%q,%d), want old playing track", track.Title, idx)
	}
	if !m.playbackDetached {
		t.Fatal("playbackDetached = false, want true")
	}
	if player.clearPreloadCalls != 1 {
		t.Fatalf("ClearPreload calls = %d, want 1", player.clearPreloadCalls)
	}
	tracks := m.playlist.Tracks()
	if len(tracks) != 2 || tracks[0].Title != "New 1" || tracks[1].Title != "New 2" {
		t.Fatalf("playlist tracks = %#v, want new provider playlist only", tracks)
	}
	if info := m.renderTrackInfo(); !strings.Contains(info, "Old") {
		t.Fatalf("renderTrackInfo() = %q, want old playing track", info)
	}
}

func TestNextAfterProviderPlaylistLoadStartsFirstNewTrack(t *testing.T) {
	m, player := modelAfterProviderPlaylistLoadWhilePlaying(t)

	cmd := m.nextTrack()
	if cmd != nil {
		_ = cmd()
	}

	if len(player.playCalls) == 0 || player.playCalls[0] != "new1.mp3" {
		t.Fatalf("playCalls = %v, want first new track", player.playCalls)
	}
	if m.playbackDetached {
		t.Fatal("playbackDetached = true, want false")
	}
	track, _ := m.currentPlaybackTrack()
	if track.Title != "New 1" {
		t.Fatalf("currentPlaybackTrack() = %q, want New 1", track.Title)
	}
}

func TestPreloadAfterProviderPlaylistLoadUsesFirstNewTrack(t *testing.T) {
	m, player := modelAfterProviderPlaylistLoadWhilePlaying(t)

	cmd := m.preloadNext()
	if cmd == nil {
		t.Fatal("preloadNext() = nil, want preload command")
	}
	_ = cmd()

	if len(player.preloadCalls) != 1 || player.preloadCalls[0] != "new1.mp3" {
		t.Fatalf("preloadCalls = %v, want first new track", player.preloadCalls)
	}
}

func TestPreloadNextSkipsLiveStream(t *testing.T) {
	player := &playbackFakeEngine{playing: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Station 1", Path: "https://example.com/one", Stream: true, Realtime: true},
		{Title: "Station 2", Path: "https://example.com/two", Stream: true, Realtime: true},
	})
	p.SetIndex(0)

	m := Model{player: player, playlist: p}
	if cmd := m.preloadNext(); cmd != nil {
		t.Fatal("preloadNext() returned a command for a live stream, want nil")
	}
	if m.preloading {
		t.Fatal("preloading = true for a live stream, want false")
	}
}

func TestPreloadNextSkipsRuntimeDetectedLiveStream(t *testing.T) {
	player := &playbackFakeEngine{playing: true, live: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Station 1", Path: "https://example.com/one", Stream: true},
		{Title: "Station 2", Path: "https://example.com/two", Stream: true},
	})
	p.SetIndex(0)

	m := Model{player: player, playlist: p}
	if cmd := m.preloadNext(); cmd != nil {
		t.Fatal("preloadNext() returned a command for a runtime-detected live stream")
	}
}

func TestPreloadNextSkipsUnknownDurationStream(t *testing.T) {
	player := &playbackFakeEngine{playing: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Current", Path: "current.mp3"},
		{Title: "Unknown", Path: "https://example.com/unknown", Stream: true},
	})
	p.SetIndex(0)

	m := Model{player: player, playlist: p}
	if cmd := m.preloadNext(); cmd != nil {
		t.Fatal("preloadNext() returned a command without a known stream boundary")
	}
}

func TestDrainedLiveStreamReconnectsCurrentStation(t *testing.T) {
	player := &playbackFakeEngine{playing: true, drained: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Station 1", Path: "https://example.com/one", Stream: true, Realtime: true},
		{Title: "Station 2", Path: "https://example.com/two", Stream: true, Realtime: true},
	})
	p.SetIndex(0)

	m := Model{
		player:   player,
		playlist: p,
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
	}
	m.SetVisualizer("none")

	now := time.Now()
	updated, _ := m.Update(tickMsg(now))
	m = updated.(Model)

	if got := m.playlist.Index(); got != 0 {
		t.Fatalf("playlist index = %d, want 0 after live stream drained", got)
	}
	if m.reconnect.at.IsZero() || !m.reconnect.at.After(now) {
		t.Fatalf("reconnect time = %v, want a future retry", m.reconnect.at)
	}
}

func TestGaplessAdvanceDoesNotAlsoDrainNextTrack(t *testing.T) {
	player := &playbackFakeEngine{playing: true, gaplessAdvanced: true, drained: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "One", Path: "one.mp3", DurationSecs: 180},
		{Title: "Two", Path: "two.mp3", DurationSecs: 180},
		{Title: "Three", Path: "three.mp3", DurationSecs: 180},
	})
	p.SetIndex(0)

	m := Model{
		player:   player,
		playlist: p,
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
	}
	m.SetVisualizer("none")

	updated, _ := m.Update(tickMsg(time.Now()))
	m = updated.(Model)
	if got := m.playlist.Index(); got != 1 {
		t.Fatalf("playlist index = %d, want one gapless advance to index 1", got)
	}
}

func TestBeginPlaybackTrackFetchesEmbeddedLyricsWithoutNetworkMetadata(t *testing.T) {
	m := Model{lyrics: lyricsState{visible: true}}
	track := playlist.Track{Title: "Local", EmbeddedLyrics: "Line one\nLine two"}

	_, cmd := m.beginPlaybackTrack(track)
	if cmd == nil {
		t.Fatal("beginPlaybackTrack() command = nil, want embedded lyrics command")
	}
	if !m.lyrics.loading {
		t.Fatal("lyrics.loading = false, want true")
	}

	msg, ok := cmd().(lyricsLoadedMsg)
	if !ok {
		t.Fatalf("lyrics command returned %T, want lyricsLoadedMsg", msg)
	}
	if msg.err != nil {
		t.Fatalf("lyrics command error = %v", msg.err)
	}
	if len(msg.lines) != 2 || msg.lines[0].Text != "Line one" || msg.lines[1].Text != "Line two" {
		t.Fatalf("lyrics lines = %+v, want embedded plain text", msg.lines)
	}
}

func TestGaplessAdvanceRefreshesLyricsAndArtwork(t *testing.T) {
	player := &playbackFakeEngine{playing: true, gaplessAdvanced: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Old", Artist: "Artist", Path: "old.mp3", DurationSecs: 180, EmbeddedLyrics: "old lyric", AlbumArtURL: "file:///old.jpg"},
		{Title: "New", Artist: "Artist", Path: "new.mp3", DurationSecs: 180, EmbeddedLyrics: "[00:01.00]new lyric", AlbumArtURL: "file:///new.jpg"},
	})
	p.SetIndex(0)

	m := Model{
		player:   player,
		playlist: p,
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
		lyrics: lyricsState{
			visible: true,
			query:   "Artist\nOld",
		},
	}
	m.setPlaybackTrack(p.Tracks()[0])
	m.lyrics.lines = nil

	next, cmd := m.Update(tickMsg(time.Now()))
	m2 := next.(Model)
	if cmd == nil {
		t.Fatal("Update() command = nil, want lyric/preload/tick batch")
	}

	track, _ := m2.currentPlaybackTrack()
	if track.Title != "New" {
		t.Fatalf("current track = %q, want New", track.Title)
	}
	if track.AlbumArtURL != "file:///new.jpg" {
		t.Fatalf("AlbumArtURL = %q, want new artwork", track.AlbumArtURL)
	}
	if m2.lyrics.query != "Artist\nNew" {
		t.Fatalf("lyrics.query = %q, want new track query", m2.lyrics.query)
	}
	if !m2.lyrics.loading {
		t.Fatal("lyrics.loading = false, want true for new track fetch")
	}
}

func TestDrainedTrackDoesNotReRecordHistory(t *testing.T) {
	player := &playbackFakeEngine{playing: true, drained: true, duration: 120 * time.Second}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "First", Path: "/tmp/first.mp3"},
		{Title: "Second", Path: "/tmp/second.mp3"},
	})
	p.SetIndex(0)

	store := history.NewAt(filepath.Join(t.TempDir(), "history.toml"))
	m := Model{
		player:       player,
		playlist:     p,
		historyStore: store,
		vis:          ui.NewVisualizer(float64(player.SampleRate())),
	}
	m.SetVisualizer("none")
	m.Update(tickMsg(time.Now()))

	entries, err := store.Recent(10)
	if err != nil {
		t.Fatal(err)
	}
	// The finished track is not re-recorded on drain; the next track that
	// auto-starts is recorded at its start.
	if len(entries) != 1 || entries[0].Track.Path != "/tmp/second.mp3" {
		t.Fatalf("history = %+v, want only the auto-started next track", entries)
	}
}

func TestGaplessAdvanceRecordsNewTrackAtStart(t *testing.T) {
	player := &playbackFakeEngine{
		playing:            true,
		gaplessAdvanced:    true,
		lastPlayedFinished: player.FinishedTrack{Duration: 90 * time.Second},
	}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Old", Path: "/tmp/old.mp3"},
		{Title: "New", Path: "/tmp/new.mp3"},
	})
	p.SetIndex(0)

	store := history.NewAt(filepath.Join(t.TempDir(), "history.toml"))
	m := Model{
		player:       player,
		playlist:     p,
		historyStore: store,
		vis:          ui.NewVisualizer(float64(player.SampleRate())),
	}
	m.SetVisualizer("none")

	m.Update(tickMsg(time.Now()))

	entries, err := store.Recent(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Track.Path != "/tmp/new.mp3" {
		t.Fatalf("history = %+v, want the starting track recorded on gapless advance", entries)
	}
	if m.playlist.Index() != 1 {
		t.Fatalf("playlist index = %d, want 1 after gapless advance", m.playlist.Index())
	}
}

func TestGaplessAdvanceRecordsNewTrackEvenWithoutDuration(t *testing.T) {
	player := &playbackFakeEngine{playing: true, gaplessAdvanced: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Old", Path: "/tmp/old.mp3"},
		{Title: "New", Path: "/tmp/new.mp3"},
	})
	p.SetIndex(0)

	store := history.NewAt(filepath.Join(t.TempDir(), "history.toml"))
	m := Model{
		player:       player,
		playlist:     p,
		historyStore: store,
		vis:          ui.NewVisualizer(float64(player.SampleRate())),
	}
	m.SetVisualizer("none")

	m.Update(tickMsg(time.Now()))

	entries, err := store.Recent(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Track.Path != "/tmp/new.mp3" {
		t.Fatalf("history = %+v, want the starting track recorded even with unknown duration", entries)
	}
	if m.playlist.Index() != 1 {
		t.Fatalf("playlist index = %d, want 1 after gapless advance", m.playlist.Index())
	}
}

func TestQueueToggleRearmsGaplessPreload(t *testing.T) {
	player := &playbackFakeEngine{playing: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Playing", Path: "a.mp3", DurationSecs: 180},
		{Title: "Order next", Path: "b.mp3", DurationSecs: 180},
		{Title: "Queued", Path: "c.mp3", DurationSecs: 180},
	})
	m := Model{
		player:   player,
		playlist: p,
		plCursor: 2,
	}

	cmd := m.handleKey(tea.KeyPressMsg{Text: "a"})
	if cmd == nil {
		t.Fatal("handleKey(a) = nil, want preload command")
	}
	if got := p.QueueLen(); got != 1 {
		t.Fatalf("QueueLen() = %d, want 1", got)
	}
	if player.clearPreloadCalls != 1 {
		t.Fatalf("ClearPreload calls = %d, want 1", player.clearPreloadCalls)
	}
	cmd()
	if len(player.preloadCalls) != 1 || player.preloadCalls[0] != "c.mp3" {
		t.Fatalf("preloadCalls = %v, want [c.mp3] (queued track, not order-next b.mp3)", player.preloadCalls)
	}
}

// A preload that fails is not retried on every tick. A new track starting gives
// it another try, and a different next track is still armed.
func TestFailedPreloadIsNotRetriedEveryTick(t *testing.T) {
	failed := func(t *testing.T) (Model, *playbackFakeEngine) {
		t.Helper()
		player := &playbackFakeEngine{playing: true, preloadErr: errors.New("decode failed")}
		p := playlist.New()
		p.Replace([]playlist.Track{
			{Title: "A", Path: "a.mp3", DurationSecs: 180},
			{Title: "B", Path: "b.mp3", DurationSecs: 180},
			{Title: "C", Path: "c.mp3", DurationSecs: 180},
		})
		p.SetIndex(0)
		m := Model{player: player, playlist: p, vis: ui.NewVisualizer(float64(player.SampleRate()))}
		m.SetVisualizer("none")
		m.setPlaybackTrack(p.Tracks()[0])

		cmd := m.preloadNext()
		if cmd == nil {
			t.Fatal("preloadNext() = nil, want b.mp3 preload")
		}
		updated, _ := m.Update(cmd())
		m = updated.(Model)
		for range 3 {
			updated, _ = m.Update(tickMsg(time.Now()))
			m = updated.(Model)
			if m.preloading {
				t.Fatal("tick started the failed b.mp3 preload again")
			}
		}
		if len(player.preloadCalls) != 1 || player.preloadCalls[0] != "b.mp3" {
			t.Fatalf("preloadCalls = %v, want one failed attempt for b.mp3", player.preloadCalls)
		}
		return m, player
	}

	t.Run("new track retries", func(t *testing.T) {
		m, _ := failed(t)
		updated, _ := m.Update(ipc.QueueRequestMsg{Op: "queue.play", Index: 0, Reply: make(chan ipc.Response, 1)})
		if !updated.(Model).preloading {
			t.Fatal("b.mp3 was not preloaded again after a new track started")
		}
	})

	t.Run("different next track is armed", func(t *testing.T) {
		m, player := failed(t)
		player.preloadErr = nil
		updated, _ := m.Update(ipc.QueueRequestMsg{Op: "queue.remove", Index: 1, Reply: make(chan ipc.Response, 1)})
		updated, _ = updated.(Model).Update(tickMsg(time.Now()))
		if !updated.(Model).preloading {
			t.Fatal("tick did not arm c.mp3 after the failed b.mp3 was removed")
		}
	})
}

// A reconnect already scheduled when the user stops must not start playback
// again once its timer fires.
func TestStopCancelsScheduledReconnect(t *testing.T) {
	player := &playbackFakeEngine{playing: true, drained: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Station 1", Path: "https://example.com/one", Stream: true, Realtime: true},
		{Title: "Station 2", Path: "https://example.com/two", Stream: true, Realtime: true},
	})
	p.SetIndex(0)

	m := Model{
		player:   player,
		playlist: p,
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
	}
	m.SetVisualizer("none")

	updated, _ := m.Update(tickMsg(time.Now()))
	m = updated.(Model)
	retryAt := m.reconnect.at
	if retryAt.IsZero() {
		t.Fatal("no reconnect scheduled after the live stream drained")
	}
	m.handleKey(tea.KeyPressMsg{Text: "s"})
	player.drained = false
	updated, _ = m.Update(tickMsg(retryAt.Add(time.Millisecond)))
	m = updated.(Model)

	if len(player.playCalls) != 0 || m.buffering {
		t.Fatalf("play calls = %v, buffering = %v after stop; want nothing started", player.playCalls, m.buffering)
	}
	if m.err != nil {
		t.Fatalf("err = %v after stop, want the pending reconnect message cleared", m.err)
	}
}

// Stop clears only the reconnect's own message, not an error shown after it.
func TestStopKeepsErrorShownDuringReconnect(t *testing.T) {
	player := &playbackFakeEngine{playing: true, drained: true}
	p := playlist.New()
	p.Replace([]playlist.Track{
		{Title: "Station 1", Path: "https://example.com/one", Stream: true, Realtime: true},
	})
	p.SetIndex(0)

	m := Model{
		player:   player,
		playlist: p,
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
	}
	m.SetVisualizer("none")

	updated, _ := m.Update(tickMsg(time.Now()))
	m = updated.(Model)
	if m.reconnect.at.IsZero() {
		t.Fatal("no reconnect scheduled after the live stream drained")
	}
	player.drained = false
	failure := errors.New("provider failed")
	updated, _ = m.Update(failure)
	m = updated.(Model)
	m.handleKey(tea.KeyPressMsg{Text: "s"})

	if m.err != failure {
		t.Fatalf("err = %v after stop, want %v kept", m.err, failure)
	}
}
