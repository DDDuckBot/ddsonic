package catalog

import "testing"

func TestSortKey(t *testing.T) {
	tests := []struct{ in, want string }{
		// Articles are part of the name: "The Cure" files under T.
		{"The Cure", "the cure"},
		{"A Copland Celebration", "a copland celebration"},
		{"An Ending", "an ending"},
		{"Dvořák: Symphony No. 9", "dvorak: symphony no. 9"},
		{`"Academy of Ancient Music" - Baroque`, `academy of ancient music" - baroque`},
		{"  Beethoven  ", "beethoven"},
		{"Theodora", "theodora"},
		{"", ""},
		{"Øresund", "oresund"},
		{"Łódź Philharmonic", "lodz philharmonic"},
		{"Straße", "strasse"},
		{"!!!", "!!!"}, // all punctuation falls back rather than emptying
	}
	for _, tt := range tests {
		if got := SortKey(tt.in); got != tt.want {
			t.Errorf("SortKey(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// TestFoldAndSortKeyPinned pins Fold and SortKey byte for byte on spaces,
// punctuation, combining marks, unfolded letters, other scripts and invalid
// UTF-8: catalogs persist SortKey's output, so a change here needs a new
// SortKeyVersion.
func TestFoldAndSortKeyPinned(t *testing.T) {
	tests := []struct{ in, fold, key string }{
		{"", "", ""},
		{" ", " ", ""},
		{"\t\n\v\f\r ", "\t\n\v\f\r ", ""},
		{"\u00a0", "\u00a0", ""},
		{"\u0085", "\u0085", ""},
		{"\u200b", "\u200b", "\u200b"},
		{"\ufeff", "\ufeff", "\ufeff"},
		{"  Beethoven  ", "  beethoven  ", "beethoven"},
		{"\u00a0Øresund\u3000", "\u00a0oresund\u3000", "oresund"},
		{"\tŁódź\n", "\tlodz\n", "lodz"},
		{"ẞ", "ß", "ß"},
		{"Æon Flux", "aeon flux", "aeon flux"},
		{"Þór", "thor", "thor"},
		{"Đorđe", "dorde", "dorde"},
		{"e\u0301", "e", "e"},
		{"\u0301a", "a", "a"},
		{"\u0301", "", ""},
		{"\u0301 ", " ", ""},
		{"İstanbul", "istanbul", "istanbul"},
		{"ıi", "ıi", "ıi"},
		{"ΟΔΟΣ", "οδοσ", "οδοσ"},
		{"Ὀδυσσεύς", "οδυσσευς", "οδυσσευς"},
		{"Ёлка", "елка", "елка"},
		{"ﬁne", "ﬁne", "ﬁne"},
		{" !!! ", " !!! ", "!!!"},
		{"¿Qué?", "¿que?", "que?"},
		{"'Til Tuesday", "'til tuesday", "til tuesday"},
		{"\"Quoted\" - x", "\"quoted\" - x", "quoted\" - x"},
		{"(What's the Story)", "(what's the story)", "what's the story)"},
		{"#1 Record", "#1 record", "1 record"},
		{"…And Justice", "…and justice", "and justice"},
		{"— dash", "— dash", "dash"},
		{"★Star", "★star", "star"},
		{"\U0001f3b5 Music", "\U0001f3b5 music", "music"},
		{"1999", "1999", "1999"},
		{"٣ Arabic digits", "٣ arabic digits", "٣ arabic digits"},
		{"\u202eRTL override", "\u202ertl override", "rtl override"},
		{"\x00", "\x00", "\x00"},
		{"\xff", "\ufffd", "\ufffd"},
		{"\xc3", "\ufffd", "\ufffd"},
		{"\x80abc", "\ufffdabc", "abc"},
		{"\xc3\u00a0", "\ufffd\u00a0", "\ufffd"},
		{"\xed\xa0\x80", "\ufffd\ufffd\ufffd", "\ufffd\ufffd\ufffd"},
		{"Ø\xffø", "o\ufffdo", "o\ufffdo"},
		{"Ǆ", "ǆ", "ǆ"},
		{"Ⅻ", "ⅻ", "ⅻ"},
		{"ǰ", "j", "j"},
		{"ẞß", "ßss", "ßss"},
	}
	for _, tt := range tests {
		if got := Fold(tt.in); got != tt.fold {
			t.Errorf("Fold(%q) = %q, want %q", tt.in, got, tt.fold)
		}
		if got := SortKey(tt.in); got != tt.key {
			t.Errorf("SortKey(%q) = %q, want %q", tt.in, got, tt.key)
		}
	}
}
