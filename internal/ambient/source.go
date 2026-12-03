// Package ambient plays Sounds' ambient recordings (#47): a fixed
// collection, each recording downloaded on its first play, kept in the
// cache, and looped.
package ambient

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/vorbis"

	"github.com/bjarneo/cliamp/internal/appdir"
)

// Scheme prefixes a recording's track path: ddsonic-ambient:rain. The
// player plays such paths through Factory.
const Scheme = appdir.Name + "-ambient:"

// URI is the track path that plays r.
func URI(r Recording) string { return Scheme + r.ID }

// Parse returns the recording a track path plays, and whether it is an
// ambient path of a recording in recordings.
func Parse(path string, recordings []Recording) (Recording, bool) {
	id, ok := strings.CutPrefix(path, Scheme)
	if !ok {
		return Recording{}, false
	}
	for _, r := range recordings {
		if r.ID == id {
			return r, true
		}
	}
	return Recording{}, false
}

// IsPath reports whether path plays an ambient recording, offered or not.
func IsPath(path string) bool { return strings.HasPrefix(path, Scheme) }

// Factory returns the player's LoadingStreamerFactory for ambient paths:
// the recording from s, downloaded first if need be, looped without end.
func Factory(s *Store, recordings []Recording) func(ctx context.Context, uri string) (beep.StreamSeekCloser, beep.Format, time.Duration, error) {
	return func(ctx context.Context, uri string) (beep.StreamSeekCloser, beep.Format, time.Duration, error) {
		r, ok := Parse(uri, recordings)
		if !ok {
			return nil, beep.Format{}, 0, fmt.Errorf("ambient: unknown sound %q", uri)
		}
		f, err := s.Open(ctx, r)
		if err != nil {
			return nil, beep.Format{}, 0, err
		}
		dec, format, err := vorbis.Decode(f) // closes f when it is closed
		if err != nil {
			f.Close()
			return nil, beep.Format{}, 0, fmt.Errorf("%s: %w", r.Title, err)
		}
		return &loop{dec: dec}, format, 0, nil
	}
}

// loop plays a recording again and again, its first frame right after its
// last, in the same call: nothing is added or left out at the join. It has
// no length, like noise; Position is how many frames it has played.
type loop struct {
	dec beep.StreamSeekCloser
	pos int
	err error
}

func (l *loop) Stream(samples [][2]float64) (n int, ok bool) {
	rewound := false // since the last frame
	for len(samples) > 0 && l.err == nil {
		sn, sok := l.dec.Stream(samples)
		n += sn
		samples = samples[sn:]
		if sn > 0 {
			rewound = false
		}
		if sok && sn > 0 {
			continue
		}
		switch {
		case l.dec.Err() != nil:
			l.err = l.dec.Err()
		case rewound:
			l.err = errors.New("ambient: the recording has no audio")
		default:
			l.err = l.dec.Seek(0)
			rewound = true
		}
	}
	l.pos += n
	return n, n > 0
}

func (l *loop) Err() error    { return l.err }
func (l *loop) Len() int      { return 0 }
func (l *loop) Position() int { return l.pos }

// Seek does nothing: a loop has no timeline to move along.
func (l *loop) Seek(int) error { return nil }

func (l *loop) Close() error { return l.dec.Close() }
