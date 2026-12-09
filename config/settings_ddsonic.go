package config

// ddsonic: the settings the Library's Settings menu writes.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SaveArtwork writes the root artwork key, Artwork in Track Info, and
// nothing else: the rest of the file is kept as it is, comments included,
// a legacy [ddsonic] table too (#318). Like every root write (Save), it
// refuses an artwork the file holds as a table, and a result that would not
// load, leaving the file unchanged.
func SaveArtwork(on bool) error {
	return Save("artwork", strconv.FormatBool(on))
}

// SaveMetadataEnrichment writes the root metadata_enrichment key, Metadata
// Enrichment, and nothing else, as SaveArtwork writes artwork.
func SaveMetadataEnrichment(on bool) error {
	return Save("metadata_enrichment", strconv.FormatBool(on))
}

// SaveBorder writes the root border key, Border, and nothing else, as
// SaveArtwork writes artwork.
func SaveBorder(on bool) error {
	return Save("border", strconv.FormatBool(on))
}

// SaveAutoPlay writes the root auto_play key, Auto Play, and nothing else,
// as SaveArtwork writes artwork. It is the default the next launch reads;
// --auto-play and --no-auto-play still decide over it (Overrides.Apply).
func SaveAutoPlay(on bool) error {
	return Save("auto_play", strconv.FormatBool(on))
}

// SaveVolumeNormalization writes the root volume_normalization key,
// Settings → Playback → Volume Normalization, and nothing else, as
// SaveArtwork writes artwork. A mode other than off, track and album is
// refused unwritten (#261).
func SaveVolumeNormalization(mode string) error {
	m, ok := normalizationMode(mode)
	if !ok {
		return fmt.Errorf("volume_normalization: %q is not off, track or album", mode)
	}
	return Save("volume_normalization", strconv.Quote(m))
}

// SaveAlbumSort writes the root album_sort key, Settings → Sorting →
// Albums, and nothing else, as SaveArtwork writes artwork. An order other
// than AlbumSorts' is refused unwritten (Homeward §16).
func SaveAlbumSort(order string) error {
	o, ok := albumSortOrder(order)
	if !ok {
		return fmt.Errorf("album_sort: %q is not one of %s", order, strings.Join(AlbumSorts, ", "))
	}
	return Save("album_sort", strconv.Quote(o))
}

// SaveLibraryPins writes the root library_pins key, the Library's pinned
// destinations in order (#319), and nothing else, as SaveArtwork writes
// artwork. No pins writes an empty array.
func SaveLibraryPins(keys []string) error {
	quoted := make([]string, len(keys))
	for i, k := range keys {
		quoted[i] = QuoteString(k)
	}
	return Save("library_pins", "["+strings.Join(quoted, ", ")+"]")
}

// SaveRadioDirectoryRefresh writes [radio] directory_refresh, Settings →
// Music Sources → Radio → Automatic Refresh, and nothing else: "off" for
// 0, else the period in whole hours ("168h"). A period under
// MinRadioDirectoryRefresh, or not whole hours, is refused unwritten, as
// Load would ignore it. Like SaveRadioCountry, it keeps the rest of the
// file, refuses a [radio] the file holds inline and a result that would not
// load, and writes atomically. The runtime reads it at the next launch.
func SaveRadioDirectoryRefresh(period time.Duration) error {
	value := "off"
	if period != 0 {
		if period < MinRadioDirectoryRefresh || period%time.Hour != 0 {
			return fmt.Errorf("directory_refresh: %v is not off or whole hours of at least %v", period, MinRadioDirectoryRefresh)
		}
		value = strconv.FormatInt(int64(period/time.Hour), 10) + "h"
	}
	return saveSectionValue("radio", "directory_refresh", strconv.Quote(value))
}

// SaveSpotifyRefresh writes [spotify] refresh, Settings → Music Sources →
// Spotify → Automatic Refresh, and nothing else: "off" for 0, else the
// period in whole hours ("6h"). A period under MinSpotifyRefresh, or not
// whole hours, is refused unwritten, as Load would ignore it. It only
// writes into a [spotify] the file already holds: the section's presence
// turns Spotify on, so without one it is refused (NoSectionError) and no
// file is created. Like SaveRadioDirectoryRefresh, it keeps the rest of
// the file, refuses a [spotify] held inline and a result that would not
// load, and writes atomically.
func SaveSpotifyRefresh(period time.Duration) error {
	value := "off"
	if period != 0 {
		if period < MinSpotifyRefresh || period%time.Hour != 0 {
			return fmt.Errorf("refresh: %v is not off or whole hours of at least %v", period, MinSpotifyRefresh)
		}
		value = strconv.FormatInt(int64(period/time.Hour), 10) + "h"
	}
	return saveSectionEntry("spotify", "refresh", strconv.Quote(value), false)
}
