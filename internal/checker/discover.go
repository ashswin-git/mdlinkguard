// Package checker discovers Markdown files and validates their links.
package checker

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// File is a Markdown file selected for scanning.
type File struct {
	Path string // absolute path
	Root string // directory used to resolve root-relative links
}

// IsMarkdown reports whether a path has a supported Markdown extension.
func IsMarkdown(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdown", ".mkd", ".mkdn":
		return true
	}
	return false
}

type matcher struct {
	re       *regexp.Regexp
	basename bool
	dirOnly  bool
}

func compileGlob(pattern string) (matcher, error) {
	pattern = strings.TrimSpace(filepath.ToSlash(pattern))
	if pattern == "" {
		return matcher{}, fmt.Errorf("empty exclude pattern")
	}
	m := matcher{}
	if strings.HasSuffix(pattern, "/") {
		m.dirOnly = true
		pattern = strings.TrimRight(pattern, "/")
	}
	pattern = strings.TrimPrefix(pattern, "./")
	if strings.HasPrefix(pattern, "/") {
		pattern = pattern[1:]
		m.basename = false
		if pattern == "" {
			return matcher{}, fmt.Errorf("invalid exclude pattern")
		}
	} else {
		m.basename = !strings.Contains(pattern, "/")
	}
	if pattern == "" {
		return matcher{}, fmt.Errorf("invalid exclude pattern")
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch {
		case c == '*' && i+1 < len(pattern) && pattern[i+1] == '*':
			i++
			if i+1 < len(pattern) && pattern[i+1] == '/' {
				b.WriteString("(?:.*/)?")
				i++
			} else {
				b.WriteString(".*")
			}
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '[':
			end := strings.IndexByte(pattern[i+1:], ']')
			if end < 0 {
				return matcher{}, fmt.Errorf("invalid exclude pattern %q: unmatched [", pattern)
			}
			class := pattern[i+1 : i+1+end]
			if class == "" {
				return matcher{}, fmt.Errorf("invalid exclude pattern %q: empty character class", pattern)
			}
			if class[0] == '!' {
				class = "^" + class[1:]
			}
			class = strings.ReplaceAll(class, "\\", "\\\\")
			if _, err := regexp.Compile("[" + class + "]"); err != nil {
				return matcher{}, fmt.Errorf("invalid exclude pattern %q: %w", pattern, err)
			}
			b.WriteString("[" + class + "]")
			i += end + 1
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return matcher{}, fmt.Errorf("invalid exclude pattern %q: %w", pattern, err)
	}
	m.re = re
	return m, nil
}

func within(rel string) bool {
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (m matcher) match(abs, root, cwd string, dir bool) bool {
	if m.dirOnly && !dir {
		return false
	}
	if m.basename {
		return m.re.MatchString(filepath.Base(abs))
	}
	candidates := []string{strings.TrimPrefix(filepath.ToSlash(abs), "/")}
	for _, base := range []string{root, cwd} {
		if rel, err := filepath.Rel(base, abs); err == nil && within(rel) {
			candidates = append(candidates, filepath.ToSlash(rel))
		}
	}
	for _, c := range candidates {
		if m.re.MatchString(c) {
			return true
		}
	}
	return false
}

// Discover returns a sorted, deduplicated list of Markdown files.
// Symbolic links within directory trees are not followed, and .git is skipped.
func Discover(paths, excludes []string) ([]File, error) {
	if len(paths) == 0 {
		paths = []string{"."}
	}
	var matchers []matcher
	for _, p := range excludes {
		m, err := compileGlob(p)
		if err != nil {
			return nil, err
		}
		matchers = append(matchers, m)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var files []File

	for _, input := range paths {
		abs, err := filepath.Abs(input)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, err
		}
		root := abs
		if !info.IsDir() {
			root = filepath.Dir(abs)
			if !IsMarkdown(abs) {
				return nil, fmt.Errorf("%s: not a Markdown file", input)
			}
		}
		excluded := func(p string, dir bool) bool {
			for _, m := range matchers {
				if m.match(p, root, cwd, dir) {
					return true
				}
			}
			return false
		}
		err = filepath.WalkDir(abs, func(p string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if entry.Name() == ".git" || excluded(p, true) {
					return filepath.SkipDir
				}
				return nil
			}
			if !IsMarkdown(p) || excluded(p, false) {
				return nil
			}
			if entry.Type()&fs.ModeSymlink != 0 && p != abs {
				return nil
			}
			if !seen[p] {
				seen[p] = true
				files = append(files, File{Path: p, Root: root})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}
