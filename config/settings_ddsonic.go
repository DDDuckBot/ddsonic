package config

// ddsonic: the settings the Library's Settings menu writes.

import "strconv"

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
