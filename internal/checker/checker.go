package checker

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ashswin-git/mdlinkguard/internal/markdown"
)

// Options controls a scan.
type Options struct {
	Paths         []string
	Excludes      []string
	CheckExternal bool
	Timeout       time.Duration
	Concurrency   int
}

// Issue is a broken link.
type Issue struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Target  string `json:"target"`
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

// Report summarizes a completed scan.
type Report struct {
	FilesScanned    int     `json:"files_scanned"`
	LinksChecked    int     `json:"links_checked"`
	LinksSkipped    int     `json:"links_skipped"`
	ExternalChecked int     `json:"external_checked"`
	Issues          []Issue `json:"issues"`
}

type cachedDoc struct {
	doc *markdown.Document
	err error
}

type externalJob struct {
	url   string
	issue Issue
}

type scanner struct {
	opts   Options
	docs   map[string]cachedDoc
	report Report
	jobs   []externalJob
}

var schemeRe = regexp.MustCompile("^[A-Za-z][A-Za-z0-9+.-]*:")

// Run scans files and returns all detected broken links.
func Run(ctx context.Context, opts Options) (*Report, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Second
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 8
	}
	files, err := Discover(opts.Paths, opts.Excludes)
	if err != nil {
		return nil, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	s := &scanner{opts: opts, docs: make(map[string]cachedDoc)}
	s.report.Issues = []Issue{}
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		d, err := s.load(f.Path)
		if err != nil {
			return nil, err
		}
		s.report.FilesScanned++
		display := f.Path
		if rel, err := filepath.Rel(cwd, f.Path); err == nil && within(rel) {
			display = rel
		}
		for _, link := range d.Links {
			issue := Issue{File: filepath.ToSlash(display), Line: link.Line, Column: link.Column, Target: link.Target}
			if err := s.check(f, link, issue); err != nil {
				return nil, err
			}
		}
	}
	if err := s.checkExternal(ctx); err != nil {
		return nil, err
	}
	sort.SliceStable(s.report.Issues, func(i, j int) bool {
		a, b := s.report.Issues[i], s.report.Issues[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Column < b.Column
	})
	return &s.report, nil
}

func (s *scanner) load(path string) (*markdown.Document, error) {
	if c, ok := s.docs[path]; ok {
		return c.doc, c.err
	}
	data, err := os.ReadFile(path)
	var d *markdown.Document
	if err == nil {
		d = markdown.Parse(string(data))
	}
	s.docs[path] = cachedDoc{d, err}
	return d, err
}

func (s *scanner) add(issue Issue, kind, message string) {
	issue.Kind = kind
	issue.Message = message
	s.report.Issues = append(s.report.Issues, issue)
}

func decode(s string) string {
	if d, err := url.PathUnescape(s); err == nil {
		return d
	}
	return s
}

var lineAnchorRe = regexp.MustCompile("^L[0-9]+(?:-L[0-9]+)?$")

func (s *scanner) check(f File, link markdown.Link, issue Issue) error {
	target := strings.TrimSpace(link.Target)
	external := ""
	if strings.HasPrefix(target, "//") {
		external = "https:" + target
	} else {
		lower := strings.ToLower(target)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			external = target
		} else if schemeRe.MatchString(target) {
			// mailto:, tel:, data:, ftp: and other non-file schemes.
			s.report.LinksSkipped++
			return nil
		}
	}

	if external != "" {
		if !s.opts.CheckExternal {
			s.report.LinksSkipped++
			return nil
		}
		if i := strings.IndexByte(external, '#'); i >= 0 {
			external = external[:i]
		}
		s.report.LinksChecked++
		s.jobs = append(s.jobs, externalJob{url: external, issue: issue})
		return nil
	}

	s.report.LinksChecked++
	pathPart, fragment := target, ""
	hasFragment := false
	if i := strings.IndexByte(target, '#'); i >= 0 {
		pathPart = target[:i]
		fragment = target[i+1:]
		hasFragment = true
	}
	if i := strings.IndexByte(pathPart, '?'); i >= 0 {
		pathPart = pathPart[:i]
	}
	pathPart = decode(pathPart)
	fragment = decode(fragment)

	resolved := f.Path
	if pathPart != "" {
		if strings.HasPrefix(pathPart, "/") {
			resolved = filepath.Join(f.Root, strings.TrimLeft(pathPart, "/"))
		} else {
			resolved = filepath.Join(filepath.Dir(f.Path), filepath.FromSlash(pathPart))
		}
	}
	info, err := os.Stat(resolved)
	kind := "missing-file"
	if link.Image {
		kind = "missing-image"
	}
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if link.Image {
				s.add(issue, kind, "image file does not exist")
			} else {
				s.add(issue, kind, "target file does not exist")
			}
		} else {
			// For example, a path component is a file rather than a directory.
			var pe *fs.PathError
			if errors.As(err, &pe) {
				err = pe.Err
			}
			s.add(issue, kind, "cannot access target: "+err.Error())
		}
		return nil
	}
	if link.Image && info.IsDir() {
		s.add(issue, "missing-image", "image target is a directory")
		return nil
	}
	if !hasFragment || fragment == "" || link.Image {
		return nil
	}

	if info.IsDir() {
		index := ""
		for _, name := range []string{"README.md", "readme.md", "Readme.md", "index.md"} {
			p := filepath.Join(resolved, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				index = p
				break
			}
		}
		if index == "" {
			s.add(issue, "missing-anchor", "directory has no Markdown index for anchor #"+fragment)
			return nil
		}
		resolved = index
	}
	if !IsMarkdown(resolved) || (resolved != f.Path || pathPart != "") && lineAnchorRe.MatchString(fragment) {
		return nil
	}
	d, err := s.load(resolved)
	if err != nil {
		return err
	}
	if !d.HasAnchor(fragment) {
		s.add(issue, "missing-anchor", "anchor #"+fragment+" does not exist in "+filepath.Base(resolved))
	}
	return nil
}
