package catalog

import (
	"testing"
)

// A /pattern/ is a regular expression term (#325): explicit, compiled once
// with the query, case-insensitive unless it says otherwise, alone or
// limited to a field. A pattern may hold spaces; \/ is a slash in it.
func TestParseQueryPatterns(t *testing.T) {
	for _, c := range []struct {
		in       string
		field    string
		pattern  string
		matches  []string
		misses   []string
		others   int // ordinary terms beside it
		phrasesN int
	}{
		{in: `/Mahler.*Symphony No\. [1-9]\b/`, pattern: `Mahler.*Symphony No\. [1-9]\b`,
			matches: []string{"Mahler: Symphony No. 5", "mahler symphony no. 9 in d"}, misses: []string{"Mahler: Symphony No. 10", "Bruckner: Symphony No. 5"}},
		{in: `/Symphony No\. (5|6|7)\b/`, pattern: `Symphony No\. (5|6|7)\b`,
			matches: []string{"Symphony No. 6"}, misses: []string{"Symphony No. 8"}},
		{in: `/^(Mahler|Bruckner)/`, pattern: `^(Mahler|Bruckner)`,
			matches: []string{"bruckner"}, misses: []string{"Gustav Mahler"}},
		{in: `artist:/Mozart|Haydn/`, field: FieldArtist, pattern: `Mozart|Haydn`,
			matches: []string{"Joseph Haydn"}},
		{in: `Title:/^the/ beatles`, field: FieldTitle, pattern: `^the`, matches: []string{"The End"}, others: 1},
		{in: `"abbey road" /^come/`, pattern: `^come`, phrasesN: 1},
		{in: `/(?-i)^ABBA$/`, pattern: `(?-i)^ABBA$`, matches: []string{"ABBA"}, misses: []string{"Abba"}},
		{in: `/AC\/DC/`, pattern: `AC\/DC`, matches: []string{"ac/dc"}},
	} {
		t.Run(c.in, func(t *testing.T) {
			q := ParseQuery(c.in)
			if q.PatternErr != nil {
				t.Fatalf("error %v", q.PatternErr)
			}
			var pat *Term
			others, phrases := 0, 0
			for i, term := range q.Terms {
				switch {
				case term.Pattern != nil:
					pat = &q.Terms[i]
				case term.Phrase:
					phrases++
				default:
					others++
				}
			}
			if pat == nil || pat.Text != c.pattern || pat.Field != c.field {
				t.Fatalf("terms %+v, want a %q pattern %q", q.Terms, c.field, c.pattern)
			}
			if others != c.others || phrases != c.phrasesN || !q.HasPattern() {
				t.Errorf("terms %+v: %d words, %d phrases beside the pattern", q.Terms, others, phrases)
			}
			for _, s := range c.matches {
				if !pat.Pattern.MatchString(s) {
					t.Errorf("%q does not match %q", c.in, s)
				}
			}
			for _, s := range c.misses {
				if pat.Pattern.MatchString(s) {
					t.Errorf("%q matches %q", c.in, s)
				}
			}
		})
	}
}

// Ordinary queries keep ordinary meaning: a slash inside a word, or a
// pattern still being typed (no closing slash), is no pattern, and an
// unfinished one does not search its text either.
func TestParseQueryNoPattern(t *testing.T) {
	for in, want := range map[string]Query{
		"ac/dc":      {Terms: []Term{{Text: "ac/dc"}}},
		"/mah":       {},
		"bach /mah":  {Terms: []Term{{Text: "bach"}}},
		"//":         {},
		"bach //":    {Terms: []Term{{Text: "bach"}}},
		`"/mahler/"`: {Terms: []Term{{Text: "/mahler/", Phrase: true}}},
		"artist:/mo": {},
		"1/2 hour":   {Terms: []Term{{Text: "1/2"}, {Text: "hour"}}},
	} {
		if got := ParseQuery(in); !equalQuery(got, want) || got.HasPattern() {
			t.Errorf("ParseQuery(%q) = %+v, want %+v", in, got, want)
		}
	}
}

// A malformed pattern is said briefly, and the query has no pattern to
// search with.
func TestParseQueryBadPattern(t *testing.T) {
	for in, want := range map[string]string{
		`/(5|6/`:         "/(5|6/: missing closing )",
		`/[a-/`:          "/[a-/: missing closing ]",
		`artist:/*bach/`: "/*bach/: missing argument to repetition operator",
		`ok /x{2000}/`:   "/x{2000}/: invalid repeat count",
	} {
		q := ParseQuery(in)
		if q.PatternErr == nil || q.PatternErr.Error() != want {
			t.Errorf("ParseQuery(%q) error %v, want %q", in, q.PatternErr, want)
		}
		if q.HasPattern() {
			t.Errorf("ParseQuery(%q) has a pattern", in)
		}
	}
}

func equalQuery(a, b Query) bool {
	if len(a.Terms) != len(b.Terms) {
		return false
	}
	for i := range a.Terms {
		if a.Terms[i] != b.Terms[i] {
			return false
		}
	}
	return true
}
