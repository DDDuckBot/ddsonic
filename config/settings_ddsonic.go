package config

// ddsonic: the settings the Library's Settings menu writes.

import (
	"strconv"

	"github.com/bjarneo/cliamp/internal/appdir"
)

// SaveArtwork writes [ddsonic] artwork, Artwork in Track Info, and nothing
// else: the rest of the file is kept as it is, comments included. Like the
// other section writes, it refuses an inline [ddsonic] table, and a result
// that would not load, leaving the file unchanged.
func SaveArtwork(on bool) error {
	return saveSectionValue(appdir.Name, "artwork", strconv.FormatBool(on))
}

// SaveMetadataEnrichment writes [ddsonic] metadata_enrichment, Metadata
// Enrichment, and nothing else, as SaveArtwork writes artwork.
func SaveMetadataEnrichment(on bool) error {
	return saveSectionValue(appdir.Name, "metadata_enrichment", strconv.FormatBool(on))
}
