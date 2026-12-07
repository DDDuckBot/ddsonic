// ddsonic: the listener's own stations, the ones radios.toml lists, for
// Radio → Favorites. Kept in its own file so upstream merges of provider.go
// stay conflict-free.

package radio

import "github.com/bjarneo/cliamp/playlist"

// CustomStationTracks returns radios.toml's stations as playable tracks, in
// file order: LocalStationTracks without its first, the built-in cliamp
// radio listing, whose channels Browse Stations lists.
func (p *Provider) CustomStationTracks() []playlist.Track {
	local := p.LocalStationTracks()
	if len(local) == 0 {
		return nil
	}
	return local[1:]
}
