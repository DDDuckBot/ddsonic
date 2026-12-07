// ddsonic: directory stations as playable tracks (#297). Kept in its own
// file so upstream merges stay conflict-free.

package radio

import (
	"strings"

	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/playlist"
)

// DirectoryTrack is a station of the persistent directory as the track
// that plays it, shaped as the online directory's stations are: titled
// with its country, carrying the name, stream, country and homepage the
// directory gave (Station Details shows them; favorites and history read
// radio.name and radio.url), and its directory UUID as radio.uuid. A
// nameless station takes its display name (radiodir.Station.DisplayName).
func DirectoryTrack(st radiodir.Station) playlist.Track {
	cs := CatalogStation{
		Name: st.DisplayName(), URL: st.StreamURL, CountryCode: st.Country,
		Tags: strings.Join(st.Tags, ","), Homepage: st.Homepage,
	}
	if st.Country != "" {
		cs.Country = namedPlace(st.Country).Name
	}
	track := stationTrack(cs)
	track.Title = formatCatalogName(cs)
	track.ProviderMeta["radio.uuid"] = st.UUID
	return track
}
