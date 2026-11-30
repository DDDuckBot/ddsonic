package library

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bjarneo/cliamp/playlist"
)

// fillLocalAlbumDurations fills gaps for this album only. ffprobe is optional,
// and a slow or unreadable file must not prevent the album from opening.
func fillLocalAlbumDurations(ctx context.Context, entries []Entry) {
	var missing []*playlist.Track
	for _, entry := range entries {
		track := entry.Track
		if track.DurationSecs <= 0 && track.Path != "" {
			missing = append(missing, track)
		}
	}
	if len(missing) == 0 {
		return
	}
	probe, err := exec.LookPath("ffprobe")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	const workers = 4
	var wg sync.WaitGroup
	for start := range min(workers, len(missing)) {
		wg.Go(func() {
			for i := start; i < len(missing) && ctx.Err() == nil; i += workers {
				track := missing[i]
				track.DurationSecs = int(probeLocalTrackDuration(ctx, probe, track.Path) / time.Second)
			}
		})
	}
	wg.Wait()
}

func probeLocalTrackDuration(ctx context.Context, probe, path string) time.Duration {
	path, err := filepath.Abs(path)
	if err != nil {
		return 0
	}
	out, err := exec.CommandContext(ctx, probe,
		"-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		"-protocol_whitelist", "file", "-i", path).Output()
	if err != nil {
		return 0
	}
	duration, _ := time.ParseDuration(strings.TrimSpace(string(out)) + "s")
	return max(duration, 0)
}
