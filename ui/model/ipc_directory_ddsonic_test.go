package model

// ddsonic (#297): IPC requests to a directory provider pass the request's
// context, so cancelling the IPC job stops the directory lookup.

import (
	"context"
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
)

type requestKey struct{}

// contextDirectory records the request each lookup was given; its plain
// methods must not be used.
type contextDirectory struct{ seen []string }

func (d *contextDirectory) saw(ctx context.Context, what string) {
	name, _ := ctx.Value(requestKey{}).(string)
	d.seen = append(d.seen, what+"@"+name)
}

func (*contextDirectory) Name() string { return "Radio" }
func (*contextDirectory) Playlists() ([]playlist.PlaylistInfo, error) {
	return []playlist.PlaylistInfo{{ID: "c:0", Name: "Station"}}, nil
}
func (d *contextDirectory) Tracks(string) ([]playlist.Track, error) {
	d.seen = append(d.seen, "plain Tracks")
	return nil, nil
}
func (d *contextDirectory) TracksContext(ctx context.Context, id string) ([]playlist.Track, error) {
	d.saw(ctx, "tracks:"+id)
	return []playlist.Track{{Path: "https://example.com/" + id, Title: id, Stream: true}}, nil
}
func (d *contextDirectory) LoadCatalogPage(int, int) (int, error) {
	d.seen = append(d.seen, "plain LoadCatalogPage")
	return 0, nil
}
func (d *contextDirectory) LoadCatalogPageContext(ctx context.Context, _, _ int) (int, error) {
	d.saw(ctx, "catalog")
	return 1, nil
}
func (d *contextDirectory) SearchCatalog(string) (int, error) {
	d.seen = append(d.seen, "plain SearchCatalog")
	return 0, nil
}
func (*contextDirectory) ClearSearch()      {}
func (*contextDirectory) IsSearching() bool { return false }
func (d *contextDirectory) SearchDirectoryContext(ctx context.Context, q string) ([]playlist.Track, error) {
	d.saw(ctx, "search:"+q)
	return []playlist.Track{{Path: "https://example.com/a", Title: "A", Stream: true}}, nil
}

func TestIPCDirectoryRequestsPassTheirContext(t *testing.T) {
	dir := &contextDirectory{}
	m := Model{providers: []ProviderEntry{{Key: "radio", Name: "Radio", Provider: dir}}}
	for _, op := range []string{"provider.tracks", "provider.load", "provider.catalog", "provider.search"} {
		reply := make(chan ipc.Response, 1)
		ctx := context.WithValue(context.Background(), requestKey{}, op)
		cmd := m.handleIPCLibrary(ipc.LibraryRequestMsg{Op: op, Provider: "radio", Playlist: "p:0", Query: "jazz", Context: ctx, Reply: reply})
		if cmd == nil {
			t.Fatalf("%s returned no command", op)
		}
		msg := cmd()
		if op == "provider.load" {
			result, ok := msg.(ipcProviderLoadResult)
			if !ok || result.err != nil || len(result.tracks) != 1 {
				t.Fatalf("provider.load result = %#v", msg)
			}
			continue
		}
		if resp := <-reply; !resp.OK || resp.Total != 1 {
			t.Fatalf("%s = %+v", op, resp)
		}
	}
	want := []string{"tracks:p:0@provider.tracks", "tracks:p:0@provider.load", "catalog@provider.catalog", "search:jazz@provider.search"}
	if !slices.Equal(dir.seen, want) {
		t.Fatalf("lookups = %q, want %q", dir.seen, want)
	}
}
