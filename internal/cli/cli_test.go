package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ashswin-git/mdlinkguard/internal/checker"
)

func run(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := Run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestCLI(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	dir := t.TempDir()
	clean := filepath.Join(dir, "clean.md")
	broken := filepath.Join(dir, "broken.md")
	if err := os.WriteFile(clean, []byte(fmt.Sprintf("# Clean\n\n[self](#clean)\n\n[web](%s)\n", server.URL)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("[broken](missing.md)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("success", func(t *testing.T) {
		code, out, stderr := run(clean)
		if code != 0 || !strings.Contains(out, "0 broken link(s)") {
			t.Fatalf("code=%d out=%s err=%s", code, out, stderr)
		}
	})
	t.Run("broken", func(t *testing.T) {
		code, out, _ := run(dir)
		if code != 1 || !strings.Contains(out, "[missing-file] missing.md") {
			t.Fatalf("code=%d out=%s", code, out)
		}
	})
	t.Run("interspersed exclusion", func(t *testing.T) {
		code, out, stderr := run(broken, "--exclude", "broken.md", clean, "--format", "json")
		if code != 0 {
			t.Fatalf("code=%d out=%s err=%s", code, out, stderr)
		}
		var r checker.Report
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatal(err)
		}
		if r.FilesScanned != 1 || r.Issues == nil || len(r.Issues) != 0 {
			t.Errorf("unexpected JSON: %s", out)
		}
	})
	t.Run("json errors", func(t *testing.T) {
		code, out, _ := run("--format=json", dir)
		var r checker.Report
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatal(err)
		}
		if code != 1 || len(r.Issues) != 1 || r.Issues[0].Line != 1 {
			t.Errorf("code=%d out=%s", code, out)
		}
	})
	t.Run("external", func(t *testing.T) {
		code, out, stderr := run(clean, "--check-external", "--timeout", "2", "--concurrency=1")
		if code != 1 || !strings.Contains(out, "HTTP 404") {
			t.Errorf("code=%d out=%s err=%s", code, out, stderr)
		}
	})
	t.Run("help and version", func(t *testing.T) {
		if code, _, stderr := run("--help"); code != 0 || !strings.Contains(stderr, "Usage:") {
			t.Errorf("help: code=%d err=%s", code, stderr)
		}
		if code, out, _ := run("--version"); code != 0 || !strings.Contains(out, Version) {
			t.Errorf("version: code=%d out=%s", code, out)
		}
	})
	t.Run("invalid arguments", func(t *testing.T) {
		for _, args := range [][]string{
			{"--unknown"},
			{"--format", "xml"},
			{"--timeout", "0"},
			{"--timeout", "abc"},
			{"--timeout", "NaN"},
			{"--timeout"},
			{"--concurrency", "0"},
			{"--exclude", ""},
			{filepath.Join(dir, "absent")},
		} {
			if code, _, stderr := run(args...); code != 2 || stderr == "" {
				t.Errorf("args %q: code=%d err=%q", args, code, stderr)
			}
		}
	})
}
