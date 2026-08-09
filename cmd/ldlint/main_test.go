package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kevhq/ldlint/internal/vocabulary"
)

// testVocab is a hand-built vocabulary so these tests need no network.
func testVocab() *vocabulary.Vocab {
	return &vocabulary.Vocab{
		ValidProperties: map[string]map[string]bool{
			"Thing":  {"name": true},
			"Person": {"name": true},
		},
		TypeAncestors:   map[string][]string{"Person": {"Thing"}},
		PropertyDomains: map[string][]string{"name": {"Thing"}},
	}
}

func TestIsURL(t *testing.T) {
	// Schemes are case-insensitive (RFC 3986); "HTTPS://x" is not a filename.
	yes := []string{"http://example.com", "https://example.com/a/b?c=d", "HTTPS://example.com", "Http://example.com"}
	no := []string{"-", "index.html", "dist/", "./https://x", "ftp://example.com", "C:\\site\\index.html"}
	for _, s := range yes {
		if !isURL(s) {
			t.Errorf("isURL(%q) = false, want true", s)
		}
	}
	for _, s := range no {
		if isURL(s) {
			t.Errorf("isURL(%q) = true, want false", s)
		}
	}
}

func TestCollectInputsReportsUnreadablePaths(t *testing.T) {
	// Regression: a mistyped path was logged then ignored, so CI went green.
	dir := t.TempDir()
	good := filepath.Join(dir, "page.html")
	if err := os.WriteFile(good, []byte(`<script type="application/ld+json">{"@type":"Person"}</script>`), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, ok := collectInputs([]string{good}); !ok {
		t.Error("ok = false for a readable file, want true")
	}
	if _, ok := collectInputs([]string{filepath.Join(dir, "missing.html")}); ok {
		t.Error("ok = true for a missing file, want false")
	}
	if _, ok := collectInputs([]string{filepath.Join(dir, "missing-dir") + string(os.PathSeparator)}); ok {
		t.Error("ok = true for a missing directory, want false")
	}
	// A good path alongside a bad one must still fail.
	in, ok := collectInputs([]string{good, filepath.Join(dir, "missing.html")})
	if ok {
		t.Error("ok = true when one of two paths was missing, want false")
	}
	if len(in.files) != 1 {
		t.Errorf("files = %v, want the one readable file", in.files)
	}
}

func TestCollectInputsClassifiesArguments(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "a.html")
	if err := os.WriteFile(page, []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "styles.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	in, ok := collectInputs([]string{"-", "https://example.com", dir})
	if !ok {
		t.Fatal("ok = false, want true")
	}
	if !in.stdin {
		t.Error("stdin not detected")
	}
	if len(in.urls) != 1 || in.urls[0] != "https://example.com" {
		t.Errorf("urls = %v, want one URL", in.urls)
	}
	if len(in.files) != 1 || in.files[0] != page {
		t.Errorf("files = %v, want only %s", in.files, page)
	}
}

func TestProcessURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			if got := r.Header.Get("User-Agent"); got == "" {
				t.Error("request sent no User-Agent")
			}
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<script type="application/ld+json">
				{"@graph":[{"@type":"Person","name":"A"},{"@type":"Person","bogus":1}]}
			</script>`))
		case "/missing":
			http.Error(w, "gone", http.StatusNotFound)
		default:
			http.Error(w, "no", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	vocab := testVocab()

	got := processURL(srv.URL+"/ok", vocab)
	if got.ExtractError != "" {
		t.Fatalf("unexpected extract error: %s", got.ExtractError)
	}
	if got.File != srv.URL+"/ok" {
		t.Errorf("File = %q, want the URL", got.File)
	}
	if len(got.Schemas) != 2 {
		t.Fatalf("got %d schemas, want 2 (@graph should be unwrapped)", len(got.Schemas))
	}
	if got.TotalErrors() != 1 {
		t.Errorf("TotalErrors = %d, want 1", got.TotalErrors())
	}

	bad := processURL(srv.URL+"/missing", vocab)
	if bad.ExtractError == "" {
		t.Error("expected an extract error for HTTP 404")
	}
	if bad.TotalErrors() != 1 {
		t.Errorf("TotalErrors = %d, want 1 for a failed fetch", bad.TotalErrors())
	}
}

func TestProcessURLRejectsOversizedPage(t *testing.T) {
	// Truncating at the cap would drop JSON-LD past the cut and report the page
	// as clean -- the exact failure mode ldlint exists to prevent.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html><head><!-- "))
		pad := bytes.Repeat([]byte("x"), 1<<20)
		for range (maxFetchBytes >> 20) + 1 {
			w.Write(pad)
		}
		w.Write([]byte(` --><script type="application/ld+json">{"@type":"Person","bogus":1}</script></head></html>`))
	}))
	defer srv.Close()

	got := processURL(srv.URL, testVocab())
	if got.ExtractError == "" {
		t.Fatalf("oversized page reported %d schemas and no error; want an error",
			len(got.Schemas))
	}
	if !strings.Contains(got.ExtractError, "fetch limit") {
		t.Errorf("ExtractError = %q, want it to mention the fetch limit", got.ExtractError)
	}
	if got.TotalErrors() != 1 {
		t.Errorf("TotalErrors = %d, want 1", got.TotalErrors())
	}
}

func TestProcessFileReportsBadBlockInPlace(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "mixed.html")
	body := `<script type="application/ld+json">{"@type":"Person","name":"A"}</script>
<script type="application/ld+json">{"@type": broken,,}</script>
<script type="application/ld+json">{"@type":"Person","name":"B"}</script>`
	if err := os.WriteFile(page, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	got := processFile(page, testVocab())
	if got.ExtractError != "" {
		t.Fatalf("one bad block failed the whole file: %s", got.ExtractError)
	}
	if len(got.Schemas) != 3 {
		t.Fatalf("got %d schemas, want 3 (the two valid blocks must survive)", len(got.Schemas))
	}
	if got.TotalErrors() != 1 {
		t.Errorf("TotalErrors = %d, want 1", got.TotalErrors())
	}
}

func TestCollectInputsDeduplicates(t *testing.T) {
	// "ldlint dist/ dist/index.html" used to validate the file twice and double
	// its errors in the summary.
	dir := t.TempDir()
	page := filepath.Join(dir, "a.html")
	if err := os.WriteFile(page, []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		args []string
	}{
		{"same file twice", []string{page, page}},
		{"directory and a file inside it", []string{dir, page}},
		{"file then directory", []string{page, dir}},
	}
	for _, c := range cases {
		in, ok := collectInputs(c.args)
		if !ok {
			t.Fatalf("%s: ok = false", c.name)
		}
		if len(in.files) != 1 {
			t.Errorf("%s: files = %v, want 1 entry", c.name, in.files)
		}
	}

	in, _ := collectInputs([]string{"https://example.com", "https://example.com"})
	if len(in.urls) != 1 {
		t.Errorf("urls = %v, want 1 entry", in.urls)
	}
}
