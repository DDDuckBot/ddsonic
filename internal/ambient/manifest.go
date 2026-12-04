package ambient

// Version names the collection below. Any change to a recording's bytes is a
// new version, published at a new place.
const Version = "sounds-ambient-v1"

// Endpoint is the HTTPS location the recordings are downloaded from, each
// at Endpoint + "/" + its File: the GitHub release published at the tag
// named by Version.
const Endpoint = "https://github.com/DaphnisDuck/ddsonic/releases/download/sounds-ambient-v1"

// Recording is one ambient recording: a finished Ogg Vorbis file from
// Blanket 0.8.0 (commit a961c1faeab69a61605b8733692b709ab5d2f09f),
// republished byte for byte, or one of Tim Verberne's two spaceship
// recordings, encoded from the originals without other change.
type Recording struct {
	// ID is stable: it ends the track's path (ddsonic-ambient:rain).
	ID    string
	Title string
	// File is the file's name, at Endpoint and in the cache.
	File string
	// Size and SHA256 identify the exact file. A download or a cached copy
	// that differs in either is not played.
	Size   int64
	SHA256 string
	// Credit is the recording's credit in brief: its creators, its license,
	// and for Blanket's, who prepared it. Track info shows it; the full credits,
	// with titles and links, are in docs/ddsonic/sounds.md.
	Credit string
	// Description says what the recording sounds like, where its title
	// does not; empty otherwise. Search matches it and track info shows it.
	Description string
}

// Recordings are the recordings offered, in the order they are listed.
var Recordings = []Recording{
	{ID: "birds", Title: "Birds", File: "birds.ogg", Size: 3063230, SHA256: "e59b19c2a377d5835d07e7ec8f8c876b9f40ae7f703738b55d616ef96a1638b2", Credit: "kvgarlic, CC0 1.0; edited by Porrumentzio for Blanket"},
	{ID: "boat", Title: "Boat", File: "boat.ogg", Size: 635043, SHA256: "e6f3565750e2d3dd0dcb5bd3f826c10e302df4d1d044dd177af0707abe027dea", Credit: "Falcet, CC0 1.0; edited by Porrumentzio for Blanket"},
	{ID: "city", Title: "City", File: "city.ogg", Size: 359659, SHA256: "3e9a574a0d93f75872e0f37304c622e6cb76b28714deb1a50af666293105ae75", Credit: "gezortenplotz, CC BY 3.0; edited by Porrumentzio for Blanket"},
	{ID: "coffee-shop", Title: "Coffee Shop", File: "coffee-shop.ogg", Size: 265612, SHA256: "397b5d95f06df69ba2989147cf9c37a417b2dc5950c1a16fbe6be6fa372d25ef", Credit: "stephan, public domain; via Blanket"},
	{ID: "fireplace", Title: "Fireplace", File: "fireplace.ogg", Size: 325065, SHA256: "a6395379a32c2dc30dd870c4571ded4a5311435aacfe354b3a82a9b3ab98620b", Credit: "ezwa, public domain; via Blanket"},
	{ID: "rain", Title: "Rain", File: "rain.ogg", Size: 3133874, SHA256: "b84c1daf259a24283be40b7663656d17676df4eb60c1e0332820570db891848a", Credit: "alex36917, CC BY 4.0; edited by Porrumentzio for Blanket"},
	{ID: "spaceship-1", Title: "Spaceship 1", File: "spaceship-1.ogg", Size: 1605104, SHA256: "955527bb15dde7c2d46bc81db24adbb99259d3dff0c807d63d78be5c013ba5a4", Credit: "Tim Verberne, CC0 1.0", Description: "Steady spacecraft cockpit hum"},
	{ID: "spaceship-2", Title: "Spaceship 2", File: "spaceship-2.ogg", Size: 1496836, SHA256: "0339608ffebf549bae10454dbf7c83f540670d1a8b0f849f230b7b3fd2f332fb", Credit: "Tim Verberne, CC0 1.0", Description: "Low spacecraft cockpit machinery and air rumble"},
	{ID: "storm", Title: "Storm", File: "storm.ogg", Size: 486147, SHA256: "7e2a9bee62273b1deb169b6f7a308b70ead6ae450d3f6c75b854a44e4bef7b5a", Credit: "digifishmusic (remix, CC BY 4.0) of a recording by Charel Sytze (CC BY 3.0); edited by Porrumentzio for Blanket"},
	{ID: "stream", Title: "Stream", File: "stream.ogg", Size: 5025476, SHA256: "ce372c5db561168636647dd7d4aac39ef1785ae5d415ad0e589186ce1b7c5796", Credit: "gluckose, CC0 1.0; via Blanket"},
	{ID: "summer-night", Title: "Summer Night", File: "summer-night.ogg", Size: 612962, SHA256: "2eb2efb8f5c6733e74dc8546f2ecfac40407e8242a9eed96a72e0fc68790ac6f", Credit: "Lisa Redfern, public domain; clip fitted by Porrumentzio for Blanket"},
	{ID: "train", Title: "Train", File: "train.ogg", Size: 126212, SHA256: "b749ecf8f04842075c061e2f5572c85b2827d9ecc0670476f3339a9288bb4d71", Credit: "SDLx, CC BY 3.0; replacement clip added by Rafael Mardojai CM for Blanket"},
	{ID: "waves", Title: "Waves", File: "waves.ogg", Size: 2765739, SHA256: "20e1aec7c7542f71645275871650881ea33bc92bd9816b243ea920bb1daa51a0", Credit: "Luftrum, CC BY 4.0; edited by Porrumentzio for Blanket"},
	{ID: "wind", Title: "Wind", File: "wind.ogg", Size: 289537, SHA256: "cfdc81be69cd5f434ebfeb708bdf094725f3052d76691f550ff0e10eee3e32d2", Credit: "felix.blume, CC0 1.0; edited by Porrumentzio for Blanket"},
}
