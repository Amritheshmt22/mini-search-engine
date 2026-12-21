package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Amritheshmt22/mini-search-engine/internal/index"
)

func newTestServer(t *testing.T, dataPath string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(New(index.New(), log.New(io.Discard, "", 0), dataPath).Handler())
	t.Cleanup(srv.Close)
	return srv
}

func do(t *testing.T, srv *httptest.Server, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, srv.URL+path, rdr)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s %s returned non-JSON %q", method, path, raw)
		}
	}
	return resp.StatusCode, out
}

func TestHealthAndStats(t *testing.T) {
	srv := newTestServer(t, "")
	code, body := do(t, srv, "GET", "/healthz", nil)
	if code != 200 || body["status"] != "ok" {
		t.Fatalf("healthz: %d %v", code, body)
	}
	code, body = do(t, srv, "GET", "/stats", nil)
	if code != 200 || body["documents"].(float64) != 0 {
		t.Fatalf("stats: %d %v", code, body)
	}
}

func TestAddAndSearch(t *testing.T) {
	srv := newTestServer(t, "")

	code, body := do(t, srv, "POST", "/documents", map[string]any{"text": "the quick brown fox"})
	if code != 201 || body["id"].(float64) != 1 {
		t.Fatalf("add: %d %v", code, body)
	}
	do(t, srv, "POST", "/documents", map[string]any{"text": "a slow green turtle"})

	code, body = do(t, srv, "GET", "/search?q=turtle", nil)
	if code != 200 {
		t.Fatalf("search: %d %v", code, body)
	}
	results := body["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	hit := results[0].(map[string]any)
	if hit["id"].(float64) != 2 {
		t.Fatalf("hit id = %v, want 2", hit["id"])
	}
	if hit["score"].(float64) <= 0 {
		t.Fatalf("score = %v", hit["score"])
	}
}

func TestAddWithExplicitID(t *testing.T) {
	srv := newTestServer(t, "")
	code, body := do(t, srv, "POST", "/documents", map[string]any{"id": 42, "text": "explicit id document"})
	if code != 201 || body["id"].(float64) != 42 {
		t.Fatalf("add with id: %d %v", code, body)
	}
	code, body = do(t, srv, "GET", "/documents/42", nil)
	if code != 200 || body["id"].(float64) != 42 {
		t.Fatalf("get: %d %v", code, body)
	}
}

func TestBatchAdd(t *testing.T) {
	srv := newTestServer(t, "")
	code, body := do(t, srv, "POST", "/documents/batch", map[string]any{
		"documents": []map[string]any{
			{"text": "first document about redis"},
			{"text": "second document about postgres"},
			{"text": ""}, // skipped
		},
	})
	if code != 200 || body["added"].(float64) != 2 {
		t.Fatalf("batch: %d %v", code, body)
	}
	if body["documents"].(float64) != 2 {
		t.Fatalf("documents = %v, want 2", body["documents"])
	}
}

func TestSearchErrors(t *testing.T) {
	srv := newTestServer(t, "")
	do(t, srv, "POST", "/documents", map[string]any{"text": "alpha beta"})

	cases := []struct {
		path string
		want int
	}{
		{"/search", 400},                   // no q
		{"/search?q=", 400},                // empty q
		{"/search?q=alpha&k=0", 400},       // k not positive
		{"/search?q=alpha&k=x", 400},       // k not a number
		{"/search?q=alpha&k=101", 400},     // k over the cap
		{"/search?q=%22unterminated", 400}, // bad query
	}
	for _, c := range cases {
		if code, body := do(t, srv, "GET", c.path, nil); code != c.want {
			t.Fatalf("%s returned %d (%v), want %d", c.path, code, body, c.want)
		}
	}
}

func TestAddErrors(t *testing.T) {
	srv := newTestServer(t, "")
	if code, _ := do(t, srv, "POST", "/documents", map[string]any{"text": "  "}); code != 400 {
		t.Fatalf("blank text returned %d, want 400", code)
	}
	if code, _ := do(t, srv, "POST", "/documents/batch", map[string]any{}); code != 400 {
		t.Fatalf("empty batch returned %d, want 400", code)
	}
	if code, _ := do(t, srv, "GET", "/documents/abc", nil); code != 400 {
		t.Fatalf("non-numeric id returned %d, want 400", code)
	}
	if code, _ := do(t, srv, "GET", "/documents/999", nil); code != 404 {
		t.Fatalf("missing document returned %d, want 404", code)
	}
}

func TestSearchReflectsRanking(t *testing.T) {
	srv := newTestServer(t, "")
	do(t, srv, "POST", "/documents", map[string]any{"text": "database database database tuning"})
	do(t, srv, "POST", "/documents", map[string]any{"text": "database tuning on small machines"})

	_, body := do(t, srv, "GET", "/search?q=database", nil)
	results := body["results"].([]any)
	if len(results) != 2 {
		t.Fatalf("got %d results", len(results))
	}
	if results[0].(map[string]any)["id"].(float64) != 1 {
		t.Fatalf("ranking wrong: %v", results)
	}
}

func TestSnapshotWritesAndReloads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "index.gob")
	srv := newTestServer(t, path)

	do(t, srv, "POST", "/documents", map[string]any{"text": "snapshot me about quorum"})
	code, body := do(t, srv, "POST", "/admin/snapshot", nil)
	if code != 200 {
		t.Fatalf("snapshot: %d %v", code, body)
	}
	if body["documents"].(float64) != 1 {
		t.Fatalf("documents = %v", body["documents"])
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("snapshot file: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("snapshot file is empty")
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left behind after a successful snapshot")
	}

	// A fresh index loaded from that file must answer the same query.
	ix := index.New()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := ix.Load(f); err != nil {
		t.Fatal(err)
	}
	results, err := ix.Search("quorum", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("reloaded index returned %d results", len(results))
	}
}

func TestSnapshotWithoutPathFails(t *testing.T) {
	srv := newTestServer(t, "")
	code, body := do(t, srv, "POST", "/admin/snapshot", nil)
	if code != 400 {
		t.Fatalf("snapshot with no path returned %d %v, want 400", code, body)
	}
}
