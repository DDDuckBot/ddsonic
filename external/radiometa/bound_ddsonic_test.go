package radiometa

// ddsonic: now-playing responses are read up to a fixed cap.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func paddedJSON(doc string, size int) string {
	return doc + strings.Repeat(" ", size-len(doc))
}

func metaServer(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestGetJSONAtMetaCap(t *testing.T) {
	const doc = `{"results":[{"channel_name":"1","now":{"broadcast_title":"Show"}}]}`
	u := metaServer(t, paddedJSON(doc, maxMetaBody))
	var live ntsLive
	if err := getJSON(context.Background(), u, &live); err != nil {
		t.Fatalf("getJSON at cap: %v", err)
	}
	if got := parseNTS(&live, "1"); got != "Show" {
		t.Fatalf("parseNTS = %q, want Show", got)
	}
}

func TestGetJSONOverMetaCap(t *testing.T) {
	u := metaServer(t, paddedJSON(`{}`, maxMetaBody+1))
	var live ntsLive
	err := getJSON(context.Background(), u, &live)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("getJSON over cap: err = %v, want exceeds", err)
	}
}

func TestDecodeBoundedBoundary(t *testing.T) {
	const limit = 32
	var v map[string]any
	if err := decodeBounded(strings.NewReader(paddedJSON(`{"a":1}`, limit)), limit, &v); err != nil {
		t.Fatalf("exactly limit: %v", err)
	}
	if err := decodeBounded(strings.NewReader(paddedJSON(`{"a":1}`, limit+1)), limit, &v); err == nil {
		t.Fatal("limit+1 bytes: want error")
	}
}
