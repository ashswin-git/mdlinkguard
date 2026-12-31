package markdown

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

func blank(b []byte, start, end int) {
	for i := start; i < end && i < len(b); i++ {
		if b[i] != '\n' {
			b[i] = ' '
		}
	}
}

type line struct {
	start, end int // end excludes newline
	text       string
}

func splitLines(s string) []line {
	var out []line
	for start := 0; start <= len(s); {
		idx := strings.IndexByte(s[start:], '\n')
		if idx < 0 {
			out = append(out, line{start, len(s), s[start:]})
			break
		}
		end := start + idx
		out = append(out, line{start, end, s[start:end]})
		start = end + 1
	}
	return out
}

var containerRe = regexp.MustCompile("^(?:[ ]{0,3}>[ ]?)*")
var listRe = regexp.MustCompile(`^([ ]{0,3})([-*+]|[0-9]{1,9}[.)])([ \t]+)`)

func containerContent(s string, allowList bool) string {
	if loc := containerRe.FindStringIndex(s); loc != nil {
		s = s[loc[1]:]
	}
	if allowList {
		if loc := listRe.FindStringIndex(s); loc != nil {
			s = s[loc[1]:]
		}
	}
	return s
}

func indentation(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ':
			n++
		case '\t':
			n += 4 - n%4
		default:
			return n
		}
	}
	return n
}

type fence struct {
	char byte
	size int
}

func parseFence(s string, opening bool) (fence, string, bool) {
	t := strings.TrimLeft(s, " \t")
	if len(t) < 3 || (t[0] != '`' && t[0] != '~') {
		return fence{}, "", false
	}
	c := t[0]
	n := 0
	for n < len(t) && t[n] == c {
		n++
	}
	if n < 3 {
		return fence{}, "", false
	}
	rest := t[n:]
	if opening && c == '`' && strings.IndexByte(rest, '`') >= 0 {
		return fence{}, "", false
	}
	return fence{c, n}, rest, true
}

// maskBlocks blanks front matter, fenced code, indented code and HTML comments.
// Byte offsets and line breaks are preserved.
func maskBlocks(s string) string {
	b := []byte(s)
	lines := splitLines(s)
	i := 0

	if len(lines) > 0 && strings.TrimSpace(strings.TrimPrefix(lines[0].text, "\ufeff")) == "---" {
		for j := 1; j < len(lines); j++ {
			t := strings.TrimSpace(lines[j].text)
			if t == "---" || t == "..." {
				blank(b, 0, lines[j].end)
				i = j + 1
				break
			}
		}
	}

	var open *fence
	inList := false
	indented := false
	prevBlank := true
	inComment := false

	for ; i < len(lines); i++ {
		ln := lines[i]
		text := ln.text

		if open != nil {
			blank(b, ln.start, ln.end)
			content := containerContent(text, false)
			if f, rest, ok := parseFence(content, false); ok && f.char == open.char && f.size >= open.size && strings.TrimSpace(rest) == "" {
				open = nil
				prevBlank = true
			}
			continue
		}

		if strings.TrimSpace(text) == "" {
			prevBlank = true
			if indented {
				blank(b, ln.start, ln.end)
			}
			continue
		}

		ind := indentation(text)
		if !inComment {
			if listRe.MatchString(text) {
				inList = true
			} else if ind < 2 {
				inList = false
			}

			if !inList && ind >= 4 && (prevBlank || indented) {
				indented = true
				blank(b, ln.start, ln.end)
				prevBlank = false
				continue
			}
			indented = false

			content := containerContent(text, true)
			if f, _, ok := parseFence(content, true); ok {
				if indentation(content) < 4 || inList {
					open = &f
					blank(b, ln.start, ln.end)
					prevBlank = false
					continue
				}
			}
		}
		prevBlank = false

		for j := ln.start; j < ln.end; {
			if inComment {
				idx := strings.Index(string(b[j:ln.end]), "-->")
				if idx < 0 {
					blank(b, j, ln.end)
					break
				}
				end := j + idx + 3
				blank(b, j, end)
				j = end
				inComment = false
			} else if b[j] == '\\' {
				j += 2
			} else if b[j] == '`' {
				if end := codeEnd(b, j, ln.end); end > j {
					j = end
				} else {
					j += runLen(b, j, ln.end, '`')
				}
			} else if j+4 <= ln.end && string(b[j:j+4]) == "<!--" {
				inComment = true
				blank(b, j, j+4)
				j += 4
			} else {
				j++
			}
		}
	}
	return string(b)
}

func runLen(b []byte, start, end int, c byte) int {
	n := 0
	for start+n < end && b[start+n] == c {
		n++
	}
	return n
}

// codeEnd returns the end of a code span starting at start, or start if none.
func codeEnd(b []byte, start, limit int) int {
	n := runLen(b, start, limit, '`')
	for j := start + n; j < limit; {
		if b[j] == '`' {
			m := runLen(b, j, limit, '`')
			if m == n {
				return j + m
			}
			j += m
		} else {
			j++
		}
	}
	return start
}

var blankLineRe = regexp.MustCompile(`\n[ \t\r]*\n`)

// maskInline blanks inline code spans, which may cross lines within a paragraph.
func maskInline(s string) string {
	b := []byte(s)
	maskRange := func(a, z int) {
		for j := a; j < z; {
			switch b[j] {
			case '\\':
				j += 2
			case '`':
				if end := codeEnd(b, j, z); end > j {
					blank(b, j, end)
					j = end
				} else {
					j += runLen(b, j, z, '`')
				}
			default:
				j++
			}
		}
	}
	start := 0
	for _, loc := range blankLineRe.FindAllStringIndex(s, -1) {
		maskRange(start, loc[0])
		start = loc[1]
	}
	maskRange(start, len(b))
	return string(b)
}

type positions struct {
	text   string
	starts []int
}

func newPositions(s string) positions {
	p := positions{text: s, starts: []int{0}}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			p.starts = append(p.starts, i+1)
		}
	}
	return p
}

func (p positions) at(offset int) (int, int) {
	lo, hi := 0, len(p.starts)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if p.starts[mid] <= offset {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo + 1, utf8.RuneCountInString(p.text[p.starts[lo]:offset]) + 1
}

func normalizeLabel(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func isASCIIPunct(c byte) bool {
	return c < 128 && (unicode.IsPunct(rune(c)) || unicode.IsSymbol(rune(c)))
}
