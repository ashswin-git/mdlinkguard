package checker

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func scan(t *testing.T, opts Options) *Report {
	t.Helper()
	r, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func summary(r *Report) []string {
	var out []string
	for _, i := range r.Issues {
		out = append(out, i.Kind+" "+i.Target)
	}
	sort.Strings(out)
	return out
}

func TestLocalLinksAndAnchors(t *testing.T) {
	dir := fixture(t, map[string]string{
		"README.md": "# Home\n\n## Setup\n\n## Setup\n\n## Café\n\n" + strings.Join([]string{
			"[home](#home)",
			"[duplicate](#setup-1)",
			"[third missing](#setup-2)",
			"[cross](docs/guide.md#getting-started)",
			"[cross bad](docs/guide.md#unknown)",
			"[directory](docs/#getting-started)",
			"[directory ok](docs/)",
			"[encoded](my%20file.md)",
			"[query](my%20file.md?plain=1#file)",
			"[unicode](#caf%C3%A9)",
			"[root](/docs/guide.md)",
			"[missing](absent.md)",
			"![ok](image.png)",
			"![missing](missing.png)",
			"![directory](docs)",
			"[mail](mailto:test@example.com)",
			"[asset](image.png#fragment)",
			"[line](docs/guide.md#L3)",
			"[custom](docs/guide.md#custom)",
		}, "\n\n"),
		"docs/guide.md":  "# Getting started\n\n<a id=\"custom\"></a>\n\n[Back](../README.md#home)\n",
		"docs/README.md": "# Getting started\n",
		"my file.md":     "# File\n",
		"image.png":      "image",
	})
	r := scan(t, Options{Paths: []string{dir}})
	want := []string{
		"missing-anchor #setup-2",
		"missing-anchor docs/guide.md#unknown",
		"missing-file absent.md",
		"missing-image docs",
		"missing-image missing.png",
	}
	if got := summary(r); !reflect.DeepEqual(got, want) {
		t.Errorf("issues = %q\nwant %q", got, want)
	}
	if r.FilesScanned != 4 || r.LinksSkipped != 1 || r.LinksChecked != 19 {
		t.Errorf("unexpected counts: %+v", r)
	}
}

func TestTargetOutsideScanAndWithoutIndex(t *testing.T) {
	dir := fixture(t, map[string]string{
		"a/start.md":     "[ok](../b/target.md#target)\n\n[bad](../b/target.md#nope)\n\n[dir](../empty#anything)",
		"b/target.md":    "# Target\n",
		"empty/file.txt": "not markdown",
	})
	r := scan(t, Options{Paths: []string{filepath.Join(dir, "a", "start.md")}})
	if got := summary(r); !reflect.DeepEqual(got, []string{"missing-anchor ../b/target.md#nope", "missing-anchor ../empty#anything"}) {
		t.Errorf("unexpected issues: %q", got)
	}
}

func TestDiscoverExcludes(t *testing.T) {
	dir := fixture(t, map[string]string{
		"README.md":           "",
		"a.generated.md":      "",
		"vendor/v.md":         "",
		"docs/one.md":         "",
		"docs/two.markdown":   "",
		"docs/deep/three.md":  "",
		"docs/deep/skip/x.md": "",
		".git/internal.md":    "",
		"notes.txt":           "",
		"other/draft.md":      "",
	})
	tests := []struct {
		name     string
		excludes []string
		want     []string
	}{
		{"default", nil, []string{"README.md", "a.generated.md", "docs/deep/skip/x.md", "docs/deep/three.md", "docs/one.md", "docs/two.markdown", "other/draft.md", "vendor/v.md"}},
		{"directory", []string{"vendor/", "docs/deep"}, []string{"README.md", "a.generated.md", "docs/one.md", "docs/two.markdown", "other/draft.md"}},
		{"extension", []string{"*.generated.md", "vendor", "docs", "other"}, []string{"README.md"}},
		{"double star", []string{"**/skip/**", "docs/*.md", "vendor", "other/*"}, []string{"README.md", "a.generated.md", "docs/deep/three.md", "docs/two.markdown"}},
		{"character class", []string{"[Rv]*", "docs", "other"}, []string{"a.generated.md"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files, err := Discover([]string{dir, filepath.Join(dir, "README.md")}, tt.excludes)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, f := range files {
				rel, _ := filepath.Rel(dir, f.Path)
				got = append(got, filepath.ToSlash(rel))
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDiscoverErrors(t *testing.T) {
	dir := fixture(t, map[string]string{"notes.txt": ""})
	for _, opts := range []Options{
		{Paths: []string{filepath.Join(dir, "absent")}},
		{Paths: []string{filepath.Join(dir, "notes.txt")}},
		{Paths: []string{dir}, Excludes: []string{"[bad"}},
		{Paths: []string{dir}, Excludes: []string{""}},
	} {
		if _, err := Discover(opts.Paths, opts.Excludes); err == nil {
			t.Errorf("expected error for %+v", opts)
		}
	}
}

func TestExternalLinks(t *testing.T) {
	var requests, gets atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/ok":
			w.WriteHeader(http.StatusOK)
		case "/missing":
			http.NotFound(w, r)
		case "/error":
			w.WriteHeader(http.StatusInternalServerError)
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/nohead":
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			gets.Add(1)
			w.WriteHeader(http.StatusOK)
		case "/forbidden":
			w.WriteHeader(http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	paths := []string{"/ok#one", "/ok#two", "/missing", "/error", "/redirect", "/nohead", "/forbidden", "/loop"}
	var content strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&content, "[link](%s%s)\n\n", server.URL, p)
	}
	dir := fixture(t, map[string]string{"README.md": content.String()})

	offline := scan(t, Options{Paths: []string{dir}})
	if requests.Load() != 0 || offline.LinksSkipped != len(paths) || len(offline.Issues) != 0 {
		t.Fatalf("offline scan contacted external server or skipped incorrectly: %+v", offline)
	}

	r := scan(t, Options{Paths: []string{dir}, CheckExternal: true, Timeout: 2 * time.Second, Concurrency: 3})
	if r.ExternalChecked != len(paths)-1 || r.LinksChecked != len(paths) {
		t.Errorf("unexpected counts: %+v", r)
	}
	messages := map[string]string{}
	for _, issue := range r.Issues {
		if issue.Kind != "external-error" {
			t.Errorf("unexpected issue kind: %+v", issue)
		}
		messages[strings.TrimPrefix(issue.Target, server.URL)] = issue.Message
	}
	if len(messages) != 4 {
		t.Errorf("expected 4 external errors, got %+v", r.Issues)
	}
	for path, want := range map[string]string{
		"/missing":   "HTTP 404",
		"/error":     "HTTP 500",
		"/forbidden": "HTTP 403",
		"/loop":      "redirects",
	} {
		if !strings.Contains(messages[path], want) {
			t.Errorf("%s: got %q, want containing %q", path, messages[path], want)
		}
	}
	if gets.Load() != 1 {
		t.Errorf("GET fallback count = %d, want 1", gets.Load())
	}
}

func TestExternalTimeoutAndConnectionError(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)

	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()

	dir := fixture(t, map[string]string{
		"README.md": fmt.Sprintf("[slow](%s)\n\n[closed](%s)\n", server.URL, closedURL),
	})
	r := scan(t, Options{Paths: []string{dir}, CheckExternal: true, Timeout: 150 * time.Millisecond, Concurrency: 2})
	if len(r.Issues) != 2 {
		t.Fatalf("expected two errors, got %+v", r.Issues)
	}
	if !strings.Contains(r.Issues[0].Message, "timed out") {
		t.Errorf("expected timeout, got %+v", r.Issues[0])
	}
	if !strings.Contains(r.Issues[1].Message, "request failed") {
		t.Errorf("expected connection error, got %+v", r.Issues[1])
	}
}

func TestExternalConcurrencyLimit(t *testing.T) {
	var active, maximum atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := active.Add(1)
		defer active.Add(-1)
		for {
			old := maximum.Load()
			if n <= old || maximum.CompareAndSwap(old, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	var b strings.Builder
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&b, "[p](%s/%d)\n", server.URL, i)
	}
	dir := fixture(t, map[string]string{"README.md": b.String()})
	r := scan(t, Options{Paths: []string{dir}, CheckExternal: true, Concurrency: 2})
	if len(r.Issues) != 0 || r.ExternalChecked != 8 {
		t.Fatalf("unexpected report: %+v", r)
	}
	if m := maximum.Load(); m < 1 || m > 2 {
		t.Errorf("maximum concurrent requests = %d, want 1..2", m)
	}
}

func TestCanceledScan(t *testing.T) {
	dir := fixture(t, map[string]string{"README.md": "# A"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, Options{Paths: []string{dir}}); err == nil {
		t.Error("expected cancellation error")
	}
}
