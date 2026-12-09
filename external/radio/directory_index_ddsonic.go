// ddsonic: the library's Countries and Genres & Tags from the persistent
// directory's own indexes, once it is imported. Kept in its own file so
// upstream merges stay conflict-free.

package radio

import (
	"fmt"

	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/provider"
)

var _ provider.DirectoryIndexer = (*Provider)(nil)

// DirectoryIndexFor implements provider.DirectoryIndexer: Countries lists
// the directory's countries, Genres & Tags its raw tags.
func (*Provider) DirectoryIndexFor(entryID string) provider.DirectoryIndex {
	switch entryID {
	case browseCountriesID:
		return provider.DirectoryCountries
	case browseTagsID:
		return provider.DirectoryTags
	}
	return provider.NoDirectoryIndex
}

// DirectoryGenres implements provider.DirectoryIndexer. A country shows
// as Countries online shows it: its name and stations, under its region,
// marked when pinned, its ID the place's, the home country marked Home. A code without a name shows as
// itself. Stations without a country have no row: they are no country.
// The home country's regions are not listed: the local directory knows
// them only by ISO 3166-2 code, not by the names the online index gives.
// A tag shows as the online raw tag index shows it (rawTagLabel), its ID
// its name as stored.
func (p *Provider) DirectoryGenres(index provider.DirectoryIndex, facets []provider.DirectoryFacet) []provider.GenreInfo {
	switch index {
	case provider.DirectoryCountries:
		pinned := p.pinnedIDs()
		home := p.HomeCountry().Code
		out := make([]provider.GenreInfo, 0, len(facets))
		for _, f := range facets {
			if f.Value == radiodir.Unclassified || f.Stations <= 0 {
				continue
			}
			place := namedPlace(f.Value)
			id := place.ID()
			out = append(out, provider.GenreInfo{
				ID:       id,
				Name:     fmt.Sprintf("%s (%d)", place.Name, f.Stations),
				Group:    Region(f.Value),
				Favorite: pinned[id],
				Stations: provider.Counted(f.Stations),
				Home:     home != "" && normalizeCountryCode(f.Value) == home, // ddsonic: Omakase V §17
			})
		}
		return out
	case provider.DirectoryTags:
		out := make([]provider.GenreInfo, len(facets))
		for i, f := range facets {
			out[i] = provider.GenreInfo{
				ID:       f.Value,
				Name:     fmt.Sprintf("%s (%d)", rawTagLabel(f.Value), f.Stations),
				Stations: provider.Counted(f.Stations),
			}
		}
		return out
	}
	return nil
}
