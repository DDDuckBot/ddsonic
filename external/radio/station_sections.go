// ddsonic: where each of radios.toml's stations is in the file's bytes,
// so editing or removing one (custom_stations.go) changes its own bytes
// and no others. It reads the file as tomlutil.ParseSections does, which
// loadStations uses: a [[station]] line opens a section, the next [[…]]
// line or the end of the file closes it, its key = value lines are its
// fields (the last of a key wins), and blank and # lines are skipped.
//
// The reader also takes the key = value lines under a single-bracket
// [table] header, before the next [[…]] line, as the station's. Here a
// [table] line ends the station's own lines: an edit or removal never
// touches the table or its lines. A station whose name or url the reader
// takes from under such a table is ambiguous, and is not changed.

package radio

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/internal/tomlutil"
)

// stationSection is one [[station]] section of radios.toml that is a
// station, one with a name and a url, by its byte offsets.
type stationSection struct {
	// name and url are as the reader has them.
	name, url string
	// ambiguous is a name or url line under a [table] in the section: the
	// reader's name or url is not its own lines'.
	ambiguous bool
	// start is its [[station]] line's first byte; end is past the newline
	// of its last own field line, before any [table] (or the file's end).
	start, end int
	// nameValue and urlValue are the bytes of the value of its last name
	// and url lines.
	nameValue, urlValue [2]int
}

// stationSections is data's stations, in file order, by their bytes.
func stationSections(data []byte) []stationSection {
	var (
		out  []stationSection
		cur  *stationSection
		open bool
		// inTable is a [table] line since the section's [[station]] line.
		inTable bool
	)
	closeSection := func() {
		if open && cur.name != "" && cur.url != "" {
			out = append(out, *cur)
		}
		open = false
	}
	for start := 0; start < len(data); {
		end := len(data)
		if i := bytes.IndexByte(data[start:], '\n'); i >= 0 {
			end = start + i + 1
		}
		line := string(data[start:end])
		text := strings.TrimSpace(line)
		switch {
		case text == "" || strings.HasPrefix(text, "#"):
		case text == "[[station]]":
			closeSection()
			cur, open, inTable = &stationSection{start: start, end: end}, true, false
		case strings.HasPrefix(text, "[[") && strings.HasSuffix(text, "]]"):
			closeSection()
		case strings.HasPrefix(text, "["):
			inTable = true
		case open:
			key, _, ok := strings.Cut(text, "=")
			if !ok {
				break
			}
			eq := start + strings.IndexByte(line, '=')
			from := eq + 1
			for from < end && (data[from] == ' ' || data[from] == '\t') {
				from++
			}
			to := start + len(strings.TrimRightFunc(line, func(r rune) bool { return r == ' ' || r == '\t' || r == '\r' || r == '\n' }))
			to = max(to, from)
			value := tomlutil.Unquote(strings.TrimSpace(string(data[from:to])))
			switch strings.TrimSpace(key) {
			case "name":
				cur.name, cur.nameValue = value, [2]int{from, to}
				cur.ambiguous = cur.ambiguous || inTable
			case "url":
				cur.url, cur.urlValue = value, [2]int{from, to}
				cur.ambiguous = cur.ambiguous || inTable
			}
			if !inTable {
				cur.end = end
			}
		}
		start = end
	}
	closeSection()
	return out
}

// removal is the bytes removing s takes out of data: its lines, and the
// blank lines just before it, or else just after it, so the sections
// around it stay apart as they were.
func (s stationSection) removal(data []byte) [2]int {
	start := s.start
	for start > 0 {
		prev := bytes.LastIndexByte(data[:start-1], '\n') + 1
		if len(bytes.TrimSpace(data[prev:start])) != 0 {
			break
		}
		start = prev
	}
	end := s.end
	if start == s.start {
		for end < len(data) {
			next := len(data)
			if i := bytes.IndexByte(data[end:], '\n'); i >= 0 {
				next = end + i + 1
			}
			if len(bytes.TrimSpace(data[end:next])) != 0 {
				break
			}
			end = next
		}
	}
	return [2]int{start, end}
}

// cutSpans is data without the bytes of spans, which may overlap.
func cutSpans(data []byte, spans [][2]int) []byte {
	slices.SortFunc(spans, func(a, b [2]int) int { return a[0] - b[0] })
	var b bytes.Buffer
	at := 0
	for _, s := range spans {
		if s[0] > at {
			b.Write(data[at:s[0]])
		}
		at = max(at, s[1])
	}
	b.Write(data[at:])
	return b.Bytes()
}

// valueEdit is a field's value bytes and the text to put there, written
// as AddStation writes it.
type valueEdit struct {
	span  [2]int
	value string
}

// replaceValues is data with each edit's value written over its span.
func replaceValues(data []byte, edits []valueEdit) []byte {
	slices.SortFunc(edits, func(a, b valueEdit) int { return a.span[0] - b.span[0] })
	var b bytes.Buffer
	at := 0
	for _, e := range edits {
		b.Write(data[at:e.span[0]])
		fmt.Fprintf(&b, "%q", e.value)
		at = e.span[1]
	}
	b.Write(data[at:])
	return b.Bytes()
}
