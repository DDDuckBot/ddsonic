package library

// ddsonic (Omakase V §17, #318): Home Country First, the order radio's
// Countries opens in while the listener keeps a home country. It is a
// browsing preference, not a filter: every country is listed. Kept in its
// own file so upstream merges stay conflict-free.

import (
	"slices"

	"github.com/bjarneo/cliamp/provider"
)

// homeCountryFirst names Home Country First in the header.
const homeCountryFirst = "Home Country First"

// sortsHomeFirst opens Home Country First, then cycles as sortsByName
// does: S's explicit orders take precedence for the list on screen, and
// the last brings it back.
var sortsHomeFirst = []Sort{SortNatural, SortAZ, SortZA, SortMost, SortLeast}

// homeCountryBrowser is implemented by a GenreBrowser that can keep a
// home country among its categories: radio's Countries. It reports
// whether one is set now, which Settings can change at any time.
type homeCountryBrowser interface {
	HasHomeCountry() bool
}

// homeOf is gb's home-country check, nil for a browser without one.
func homeOf(gb provider.GenreBrowser) func() bool {
	if hb, ok := gb.(homeCountryBrowser); ok {
		return hb.HasHomeCountry
	}
	return nil
}

// homeFirst reports whether l opens Home Country First now.
func (l categoriesLevel) homeFirst() bool { return l.home != nil && l.home() }

// homeFirstOrder is entries' indexes Home Country First: the rows A–Z
// under their headings (SortedOrder), except that the home country's
// heading comes first and the home country (the row marked Home) first in
// it. Without a Home row it is A–Z.
func homeFirstOrder(entries []Entry) []int {
	order := SortedOrder(entries, SortAZ)
	at := slices.IndexFunc(order, func(i int) bool { return entries[i].Home })
	if at < 0 {
		return order
	}
	home := order[at]
	out := make([]int, 0, len(order))
	out = append(out, home)
	for _, i := range order {
		if i != home && entries[i].Section == entries[home].Section {
			out = append(out, i)
		}
	}
	for _, i := range order {
		if entries[i].Section != entries[home].Section {
			out = append(out, i)
		}
	}
	return out
}
