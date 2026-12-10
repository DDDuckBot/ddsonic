package musicbrainz

// The MusicBrainz JSON shapes this package reads (web service v2, fmt=json).

// linkedLimit is the most linked entities (such as a recording's releases)
// MusicBrainz includes in one reply; a list that reaches it may be truncated.
// See "Subqueries" in https://musicbrainz.org/doc/MusicBrainz_API.
const linkedLimit = 25

type mbArtistCredit struct {
	Name       string `json:"name"`
	JoinPhrase string `json:"joinphrase"`
	Artist     struct {
		ID       string    `json:"id"`
		Name     string    `json:"name"`
		SortName string    `json:"sort-name"`
		Aliases  []mbAlias `json:"aliases"`
	} `json:"artist"`
}

type mbAlias struct {
	Name     string `json:"name"`
	SortName string `json:"sort-name"`
}

type mbReleaseGroup struct {
	ID             string           `json:"id"`
	Title          string           `json:"title"`
	PrimaryType    string           `json:"primary-type"`
	SecondaryTypes []string         `json:"secondary-types"`
	ArtistCredit   []mbArtistCredit `json:"artist-credit"` // in release-group search replies
}

type mbRelease struct {
	ID           string           `json:"id"`
	Title        string           `json:"title"`
	Status       string           `json:"status"`
	ArtistCredit []mbArtistCredit `json:"artist-credit"`
	ReleaseGroup mbReleaseGroup   `json:"release-group"`
}

type mbRecording struct {
	ID             string           `json:"id"`
	Score          int              `json:"score"`
	Title          string           `json:"title"`
	Disambiguation string           `json:"disambiguation"`
	ArtistCredit   []mbArtistCredit `json:"artist-credit"`
	Releases       []mbRelease      `json:"releases"`
	ReleaseCount   *int             `json:"release-count"`
}

type mbRecordingSearch struct {
	Count      *int          `json:"count"` // nil: absent, so completeness is unknown
	Recordings []mbRecording `json:"recordings"`
}

type mbReleaseGroupSearch struct {
	Count         *int             `json:"count"` // nil: absent, so completeness is unknown
	ReleaseGroups []mbReleaseGroup `json:"release-groups"`
}

// mbReleaseBrowse is a page of releases browsed by recording.
type mbReleaseBrowse struct {
	Count    *int        `json:"release-count"` // nil: absent, so completeness is unknown
	Releases []mbRelease `json:"releases"`
}

func (r *mbRelease) entityID() string      { return r.ID }
func (g *mbReleaseGroup) entityID() string { return g.ID }
func (r *mbRecording) entityID() string    { return r.ID }

func (r *mbRecording) recording() *Recording {
	rec := &Recording{ID: r.ID, Title: r.Title, Disambiguation: r.Disambiguation, ArtistCredit: creditString(r.ArtistCredit)}
	rec.releasesIncomplete = len(r.Releases) >= linkedLimit
	if r.ReleaseCount != nil {
		rec.releasesIncomplete = *r.ReleaseCount > len(r.Releases)
	}
	for _, rel := range r.Releases {
		rec.Releases = append(rec.Releases, ReleaseRef{
			ID: rel.ID, Title: rel.Title, Status: rel.Status,
			PrimaryType: rel.ReleaseGroup.PrimaryType, SecondaryTypes: rel.ReleaseGroup.SecondaryTypes,
			groupID: rel.ReleaseGroup.ID, groupTitle: rel.ReleaseGroup.Title,
		})
	}
	return rec
}

// creditString is an artist credit as MusicBrainz displays it.
func creditString(credits []mbArtistCredit) string {
	s := ""
	for _, ac := range credits {
		s += ac.Name + ac.JoinPhrase
	}
	return s
}
