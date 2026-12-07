// ddsonic: Radio → Recently Played, the stations and cliamp radio channels
// played lately, kept in the config directory and nowhere else: nothing is
// sent anywhere. Each station is listed once, by the identity it plays
// under, most recently played first.

package radio

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/internal/fileutil"
	"github.com/bjarneo/cliamp/internal/tomlutil"
	"github.com/bjarneo/cliamp/playlist"
)

const recentFile = "radio_recent.toml"

// RecentCap is the most stations Recently Played keeps; the oldest go
// first. It is the track history's cap (history.DefaultCap).
const RecentCap = 200

// ChannelMetaID and ChannelMetaName, on a song the library queued from a
// cliamp radio channel, name the channel it came from.
const (
	ChannelMetaID   = "radio.channel"
	ChannelMetaName = "radio.channel_name"
)

// PlayedKind is what a Recently Played row is.
type PlayedKind string

const (
	// PlayedDirectory is a station of the station directory, known by its
	// directory URL.
	PlayedDirectory PlayedKind = "directory"
	// PlayedStream is another live station (radios.toml's, a live-only
	// channel's stream), known by its stream URL.
	PlayedStream PlayedKind = "stream"
	// PlayedChannel is a cliamp radio channel with songs, known by its ID.
	PlayedChannel PlayedKind = "channel"
)

// PlayedStation is one Recently Played row. Kind and ID are its identity;
// Name is the name it was played under; Station, for a directory station,
// is the station as the directory described it.
type PlayedStation struct {
	Kind     PlayedKind
	ID       string
	Name     string
	Station  CatalogStation
	PlayedAt time.Time
}

func (p PlayedStation) key() string { return string(p.Kind) + "\x00" + p.ID }

// PlayedFromTrack is the station a starting track plays: a directory
// station by its directory URL (StationFromTrack), a channel's song by the
// channel, any other live HTTP(S) stream by its URL. ok is false for
// anything else (a file, a song, Spotify). PlayedAt is left to the caller.
func PlayedFromTrack(track playlist.Track) (p PlayedStation, ok bool) {
	if id := track.Meta(ChannelMetaID); id != "" {
		return PlayedStation{Kind: PlayedChannel, ID: id, Name: cmp.Or(track.Meta(ChannelMetaName), id)}, true
	}
	if st, ok := StationFromTrack(track); ok {
		return PlayedStation{Kind: PlayedDirectory, ID: st.URL, Name: st.Name, Station: st}, true
	}
	if track.Stream && track.Realtime && isHTTPURL(track.Path) {
		return PlayedStation{Kind: PlayedStream, ID: track.Path, Name: cmp.Or(track.Title, track.Path)}, true
	}
	return p, false
}

// Track is the station as a playable track: a directory station as the
// directory queues it, another station as its stream. A channel has no
// track of its own (its songs are the channel's now): the zero Track.
func (p PlayedStation) Track() playlist.Track {
	switch p.Kind {
	case PlayedDirectory:
		return stationTrack(p.Station)
	case PlayedStream:
		return playlist.Track{Path: p.ID, Title: p.Name, Stream: true, Realtime: true}
	}
	return playlist.Track{}
}

// RecentStations is the Recently Played history on disk. Each change
// rereads the file and writes it whole and atomically, as the track
// history does, so another ddsonic's plays are kept unless the two write
// at the same moment.
type RecentStations struct {
	mu   sync.Mutex
	path string
}

// LoadRecentStations is the history in the config directory. Without a
// config directory it lists nothing and records nothing.
func LoadRecentStations() *RecentStations {
	s := &RecentStations{}
	if dir, err := appdir.Dir(); err == nil {
		s.path = filepath.Join(dir, recentFile)
	}
	return s
}

// Record puts p at its place by PlayedAt, replacing the station's earlier
// play, and keeps the RecentCap most recent. A history that cannot be read
// is left as it is.
func (s *RecentStations) Record(p PlayedStation) error {
	if s == nil || s.path == "" || p.ID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := loadRecent(s.path)
	if err != nil {
		return fmt.Errorf("load recently played: %w", err)
	}
	list = slices.DeleteFunc(list, func(x PlayedStation) bool { return x.key() == p.key() })
	list = append(list, p)
	sortRecent(list)
	if len(list) > RecentCap {
		list = list[:RecentCap]
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(s.path, []byte(formatRecent(list)), 0o644)
}

// List is the history, most recently played first.
func (s *RecentStations) List() ([]PlayedStation, error) {
	if s == nil || s.path == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return loadRecent(s.path)
}

// Clear empties the history.
func (s *RecentStations) Clear() error {
	if s == nil || s.path == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("clear recently played: %w", err)
	}
	return nil
}

// sortRecent orders the newest play first; equal times keep their order.
func sortRecent(list []PlayedStation) {
	slices.SortStableFunc(list, func(a, b PlayedStation) int { return b.PlayedAt.Compare(a.PlayedAt) })
}

func formatRecent(list []PlayedStation) string {
	var b strings.Builder
	for i, p := range list {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "[[played]]\nkind = %q\nid = %q\nname = %q\nplayed_at = %q\n",
			p.Kind, p.ID, p.Name, p.PlayedAt.UTC().Format(time.RFC3339Nano))
		if p.Kind != PlayedDirectory {
			continue
		}
		st := p.Station
		for _, kv := range [][2]string{{"tags", st.Tags}, {"country", st.Country}, {"codec", st.Codec},
			{"state", st.State}, {"homepage", st.Homepage}} {
			if kv[1] != "" {
				fmt.Fprintf(&b, "%s = %q\n", kv[0], kv[1])
			}
		}
		if st.Bitrate > 0 {
			fmt.Fprintf(&b, "bitrate = %d\n", st.Bitrate)
		}
	}
	return b.String()
}

// loadRecent parses the history. An entry of an unknown kind or without an
// ID is skipped, and a station listed twice keeps its latest play.
func loadRecent(path string) ([]PlayedStation, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []PlayedStation
	tomlutil.ParseSections(data, "played", func(kv map[string]string) {
		p := PlayedStation{Kind: PlayedKind(kv["kind"]), ID: kv["id"], Name: cmp.Or(kv["name"], kv["id"])}
		p.PlayedAt, _ = time.Parse(time.RFC3339Nano, kv["played_at"])
		switch {
		case p.ID == "":
			return
		case p.Kind == PlayedDirectory:
			bitrate, _ := strconv.Atoi(kv["bitrate"])
			p.Station = CatalogStation{Name: p.Name, URL: p.ID, Tags: kv["tags"], Country: kv["country"],
				Codec: kv["codec"], Bitrate: bitrate, State: kv["state"], Homepage: kv["homepage"]}
		case p.Kind != PlayedStream && p.Kind != PlayedChannel:
			return
		}
		list = append(list, p)
	})
	sortRecent(list)
	seen := map[string]bool{}
	return slices.DeleteFunc(list, func(p PlayedStation) bool {
		dup := seen[p.key()]
		seen[p.key()] = true
		return dup
	}), nil
}
