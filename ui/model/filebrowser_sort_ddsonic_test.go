package model

// ddsonic: Local → Folders lists A–Z, and S turns it Z–A and back
// (Omakase V §11). A music player's folders, not a file manager's: no
// modification-time order.

import (
	"slices"
	"strings"
	"testing"
)

// Folders opens A–Z in the library's name order (case and accents folded,
// leading punctuation dropped, Latin names first), .. first and folders
// before files as ever. S turns it Z–A and back, from the top, naming the
// order in the header; the selection stays, and the order lasts while the
// browser is open, into other folders, and opens A–Z again.
func TestFoldersSortAToZAndZToA(t *testing.T) {
	root := fbTree(t, "beta/", "Alpha/", "Ωmega/", "zeta/sub.mp3",
		"a.mp3", "Beta.mp3", "Émile.flac", "_intro.mp3", "Радио.mp3")
	m := fbAt(root)
	az := []string{"..", "Alpha/", "beta/", "zeta/", "Ωmega/", "a.mp3", "Beta.mp3", "Émile.flac", "_intro.mp3", "Радио.mp3"}
	if got := fbNames(m); !slices.Equal(got, az) {
		t.Fatalf("opened = %q, want A–Z %q", got, az)
	}
	if h := m.fbHeaderLine(); !strings.Contains(h, "· A–Z") {
		t.Errorf("header %q does not name A–Z", h)
	}

	fbMoveTo(t, m, "Beta.mp3")
	fbPress(m, "space") // select it
	fbMoveTo(t, m, "Émile.flac")
	fbPress(m, "S")
	za := []string{"..", "zeta/", "beta/", "Alpha/", "Ωmega/", "_intro.mp3", "Émile.flac", "Beta.mp3", "a.mp3", "Радио.mp3"}
	if got := fbNames(m); !slices.Equal(got, za) {
		t.Fatalf("after S = %q, want Z–A %q", got, za)
	}
	if m.fileBrowser.cursor != 0 || m.fileBrowser.scroll != 0 {
		t.Errorf("after S cursor %d scroll %d, want the top", m.fileBrowser.cursor, m.fileBrowser.scroll)
	}
	if h := m.fbHeaderLine(); !strings.Contains(h, "· Z–A") {
		t.Errorf("header %q does not name Z–A", h)
	}
	if !m.fileBrowser.selected[m.fbEntry(slices.Index(fbNames(m), "Beta.mp3")).path] {
		t.Error("S dropped the selection")
	}

	fbMoveTo(t, m, "zeta/")
	fbPress(m, "enter")
	if h := m.fbHeaderLine(); !strings.Contains(h, "· Z–A") {
		t.Errorf("inside a folder, header %q, want Z–A kept", h)
	}
	fbPress(m, "S")
	if h := m.fbHeaderLine(); !strings.Contains(h, "· A–Z") {
		t.Errorf("S again, header %q, want A–Z", h)
	}
	fbPress(m, "S")
	m.openFileBrowser()
	if h := m.fbHeaderLine(); !strings.Contains(h, "· A–Z") {
		t.Errorf("reopened, header %q, want A–Z", h)
	}
}

// S is in Folders' help as Sort; s is not taken from Stop.
func TestFoldersHelpOffersSort(t *testing.T) {
	m := fbAt(fbTree(t, "a.mp3", "b.mp3"))
	if help := m.fbHelpLine(); !strings.Contains(help, "Sort") {
		t.Errorf("help %q does not offer S Sort", help)
	}
	before := fbNames(m)
	fbPress(m, "s")
	if got := fbNames(m); !slices.Equal(got, before) || !strings.Contains(m.fbHeaderLine(), "· A–Z") {
		t.Errorf("s sorted the folder: %q", got)
	}
}
