// Package markdown extracts links and heading anchors from Markdown documents.
package markdown

import (
	"html"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Link is a link or image reference found in a document.
type Link struct {
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Target string `json:"target"`
	Image  bool   `json:"image"`
}

// Heading describes a document heading and its generated anchor.
type Heading struct {
	Line   int
	Level  int
	Text   string
	Anchor string
}

// Document contains the information needed to validate a Markdown file.
type Document struct {
	Links    []Link
	Headings []Heading
	Anchors  map[string]bool
}

// HasAnchor reports whether a fragment exists in the document.
func (d *Document) HasAnchor(fragment string) bool {
	if fragment == "" || d.Anchors[fragment] {
		return true
	}
	if strings.EqualFold(fragment, "top") {
		return true
	}
	if strings.HasPrefix(fragment, "user-content-") {
		return d.Anchors[strings.TrimPrefix(fragment, "user-content-")]
	}
	return false
}

// Parse parses Markdown source.
func Parse(src string) *Document {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	src = strings.TrimPrefix(src, "\ufeff")
	blocks := maskBlocks(src)
	pos := newPositions(src)
	d := &Document{Anchors: make(map[string]bool)}
	d.parseHeadings(blocks, pos)
	d.parseHTMLAnchors(blocks)
	d.Links = extractLinks(blocks, pos)
	return d
}

var (
	atxRe       = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*)|[ \t]*$)`)
	closingRe   = regexp.MustCompile(`(?:^|[ \t]+)#+$`)
	setextRe    = regexp.MustCompile(`^ {0,3}(=+|-+)[ \t]*$`)
	thematicRe  = regexp.MustCompile(`^ {0,3}((\*[ \t]*){3,}|(-[ \t]*){3,}|(_[ \t]*){3,})$`)
	htmlTagRe   = regexp.MustCompile(`</?[A-Za-z][A-Za-z0-9-]*(?:\s[^<>]*|/?)>`)
	htmlAnyTag  = regexp.MustCompile(`(?is)<([a-z][a-z0-9-]*)\b([^<>]*?)>`)
	htmlAttrRe  = regexp.MustCompile("(?is)([a-z_:][-a-z0-9_:.]*)\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)'|([^\\s\"'=<>]+))")
	headingLink = regexp.MustCompile(`!?\[([^\]]*)\]\((?:<[^>]*>|[^()]|\([^()]*\))*\)`)
	headingRef  = regexp.MustCompile(`!?\[([^\]]+)\]\[[^\]]*\]`)
	autoHeading = regexp.MustCompile(`<((?:https?://|mailto:)[^<>\s]+)>`)
)

type attribute struct {
	name  string
	value string
}

func attributes(s string) []attribute {
	var out []attribute
	for _, m := range htmlAttrRe.FindAllStringSubmatchIndex(s, -1) {
		if m[0] > 0 && s[m[0]-1] != ' ' && s[m[0]-1] != '\t' && s[m[0]-1] != '\n' && s[m[0]-1] != '"' && s[m[0]-1] != '\'' {
			continue
		}
		value := ""
		for g := 2; g <= 4; g++ {
			if m[2*g] >= 0 {
				value = s[m[2*g]:m[2*g+1]]
				break
			}
		}
		out = append(out, attribute{strings.ToLower(s[m[2]:m[3]]), html.UnescapeString(value)})
	}
	return out
}

func (d *Document) parseHeadings(blocks string, pos positions) {
	slugger := NewSlugger()
	lines := splitLines(blocks)
	add := func(l line, level int, raw string) {
		text := plainHeading(strings.TrimSpace(raw))
		a := slugger.Slug(text)
		n, _ := pos.at(l.start)
		d.Headings = append(d.Headings, Heading{Line: n, Level: level, Text: text, Anchor: a})
		d.Anchors[a] = true
	}
	paragraphStart := -1
	for i, l := range lines {
		content := containerContent(l.text, true)
		trimmed := strings.TrimSpace(content)
		if trimmed == "" {
			paragraphStart = -1
			continue
		}
		if m := atxRe.FindStringSubmatch(content); m != nil {
			raw := strings.TrimSpace(m[2])
			if loc := closingRe.FindStringIndex(raw); loc != nil {
				raw = strings.TrimSpace(raw[:loc[0]])
			}
			if strings.Trim(raw, "#") == "" && raw != "" && strings.TrimSpace(m[2]) == raw {
				// A heading consisting only of # characters has empty content.
				raw = ""
			}
			add(l, len(m[1]), raw)
			paragraphStart = -1
			continue
		}
		if m := setextRe.FindStringSubmatch(containerContent(l.text, false)); m != nil && paragraphStart >= 0 {
			var parts []string
			for j := paragraphStart; j < i; j++ {
				parts = append(parts, strings.TrimSpace(containerContent(lines[j].text, j == paragraphStart)))
			}
			level := 2
			if m[1][0] == '=' {
				level = 1
			}
			add(lines[paragraphStart], level, strings.Join(parts, " "))
			paragraphStart = -1
			continue
		}
		if listRe.MatchString(l.text) || thematicRe.MatchString(content) || strings.HasPrefix(trimmed, "|") || refDefRe.MatchString(content) || strings.HasPrefix(trimmed, "<") {
			paragraphStart = -1
			continue
		}
		if paragraphStart < 0 {
			paragraphStart = i
		}
	}
}

func (d *Document) parseHTMLAnchors(blocks string) {
	s := maskInline(blocks)
	for _, m := range htmlAnyTag.FindAllStringSubmatch(s, -1) {
		tag := strings.ToLower(m[1])
		for _, a := range attributes(m[2]) {
			if a.value != "" && (a.name == "id" || (tag == "a" && a.name == "name")) {
				d.Anchors[a.value] = true
			}
		}
	}
}

func unescapeMarkdown(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
			b.WriteByte(s[i+1])
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

// plainHeading renders the visible text of a heading.
func plainHeading(s string) string {
	b := []byte(s)
	var out strings.Builder
	plain := func(seg string) {
		// Protect escaped punctuation from formatting removal.
		var protected []byte
		var p strings.Builder
		for i := 0; i < len(seg); i++ {
			if seg[i] == '\\' && i+1 < len(seg) && isASCIIPunct(seg[i+1]) {
				p.WriteString("\x00")
				p.WriteByte(byte('A' + len(protected)))
				protected = append(protected, seg[i+1])
				i++
				continue
			}
			p.WriteByte(seg[i])
		}
		seg = p.String()
		seg = headingLink.ReplaceAllString(seg, "$1")
		seg = headingRef.ReplaceAllString(seg, "$1")
		seg = autoHeading.ReplaceAllString(seg, "$1")
		seg = htmlTagRe.ReplaceAllString(seg, "")

		// Remove intraword-aware underscore emphasis.
		runes := []rune(seg)
		var cleaned strings.Builder
		for i := 0; i < len(runes); {
			if runes[i] != '_' {
				cleaned.WriteRune(runes[i])
				i++
				continue
			}
			j := i
			for j < len(runes) && runes[j] == '_' {
				j++
			}
			leftWord := i > 0 && wordRune(runes[i-1])
			rightWord := j < len(runes) && wordRune(runes[j])
			canOpen := !leftWord && j < len(runes) && !unicode.IsSpace(runes[j])
			canClose := !rightWord && i > 0 && !unicode.IsSpace(runes[i-1])
			if !canOpen && !canClose {
				cleaned.WriteString(string(runes[i:j]))
			} else if canOpen && !canClose {
				found := false
				for k := j; k < len(runes); k++ {
					if runes[k] == '_' && !unicode.IsSpace(runes[k-1]) {
						e := k
						for e < len(runes) && runes[e] == '_' {
							e++
						}
						if e-k >= j-i && (e == len(runes) || !wordRune(runes[e])) {
							found = true
							break
						}
						k = e - 1
					}
				}
				if !found {
					cleaned.WriteString(string(runes[i:j]))
				}
			} else if canClose && !canOpen {
				// Closing delimiter: keep it unless an opening delimiter preceded it.
				found := false
				for k := i - 1; k >= 0; k-- {
					if runes[k] == '_' {
						st := k
						for st > 0 && runes[st-1] == '_' {
							st--
						}
						if (st == 0 || !wordRune(runes[st-1])) && k+1 < i && !unicode.IsSpace(runes[k+1]) {
							found = true
							break
						}
						k = st
					}
				}
				if !found {
					cleaned.WriteString(string(runes[i:j]))
				}
			}
			i = j
		}
		seg = html.UnescapeString(cleaned.String())
		for i := 0; i < len(seg); i++ {
			if seg[i] == 0 && i+1 < len(seg) {
				idx := int(seg[i+1]) - 'A'
				if idx >= 0 && idx < len(protected) {
					out.WriteByte(protected[idx])
					i++
					continue
				}
			}
			out.WriteByte(seg[i])
		}
	}

	start := 0
	for i := 0; i < len(b); {
		if b[i] == '\\' && i+1 < len(b) {
			i += 2
			continue
		}
		if b[i] == '`' {
			if end := codeEnd(b, i, len(b)); end > i {
				plain(s[start:i])
				n := runLen(b, i, len(b), '`')
				code := s[i+n : end-n]
				if len(code) >= 2 && code[0] == ' ' && code[len(code)-1] == ' ' && strings.TrimSpace(code) != "" {
					code = code[1 : len(code)-1]
				}
				out.WriteString(code)
				i = end
				start = end
				continue
			}
			i += runLen(b, i, len(b), '`')
			continue
		}
		_, size := utf8.DecodeRune(b[i:])
		i += size
	}
	plain(s[start:])
	return out.String()
}

type locatedLink struct {
	offset int
	link   Link
}

var refDefRe = regexp.MustCompile(`^ {0,3}\[([^\]^][^\]]*|[0-9])\]:(.*)$`)

func skipLinkSpace(s string, i int) int {
	newlines := 0
	for i < len(s) && isSpace(s[i]) {
		if s[i] == '\n' {
			newlines++
			if newlines > 1 {
				break
			}
		}
		i++
	}
	return i
}

// parseDestination reads a link destination and returns its decoded value.
func parseDestination(s string, i int) (string, int, bool) {
	if i >= len(s) {
		return "", i, false
	}
	start := i
	if s[i] == '<' {
		for j := i + 1; j < len(s); j++ {
			switch s[j] {
			case '\\':
				j++
			case '\n', '<':
				return "", i, false
			case '>':
				return cleanDestination(s[i+1 : j]), j + 1, true
			}
		}
		return "", i, false
	}
	depth := 0
	for i < len(s) {
		c := s[i]
		if c == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
			i += 2
			continue
		}
		if isSpace(c) {
			break
		}
		if c == '(' {
			depth++
		} else if c == ')' {
			if depth == 0 {
				break
			}
			depth--
		}
		i++
	}
	if depth != 0 {
		return "", start, false
	}
	return cleanDestination(s[start:i]), i, true
}

func cleanDestination(s string) string {
	return html.UnescapeString(unescapeMarkdown(s))
}

// parseInline parses (destination "optional title"), starting at '('.
func parseInline(s string, i int) (string, int, bool) {
	i = skipLinkSpace(s, i+1)
	if i < len(s) && s[i] == ')' {
		return "", i + 1, true
	}
	dest, end, ok := parseDestination(s, i)
	if !ok || end == i {
		return "", i, false
	}
	after := skipLinkSpace(s, end)
	if after < len(s) && s[after] == ')' {
		return dest, after + 1, true
	}
	if after == end || after >= len(s) {
		return "", i, false
	}
	var close byte
	switch s[after] {
	case '"':
		close = '"'
	case '\'':
		close = '\''
	case '(':
		close = ')'
	default:
		return "", i, false
	}
	for j := after + 1; j < len(s); j++ {
		if s[j] == '\\' {
			j++
			continue
		}
		if s[j] == '\n' && j+1 < len(s) && s[j+1] == '\n' {
			return "", i, false
		}
		if s[j] == close {
			k := skipLinkSpace(s, j+1)
			if k < len(s) && s[k] == ')' {
				return dest, k + 1, true
			}
			return "", i, false
		}
	}
	return "", i, false
}

var (
	autoRe = regexp.MustCompile(`<((?i:https?)://[^<>\s]+)>`)
	bareRe = regexp.MustCompile("(?i)\\bhttps?://[^\\s<>\"']+")
)

func validReferenceTail(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	if len(s) < 2 {
		return false
	}
	switch s[0] {
	case '"':
		return s[len(s)-1] == '"'
	case '\'':
		return s[len(s)-1] == '\''
	case '(':
		return s[len(s)-1] == ')'
	}
	return false
}

func extractLinks(blocks string, pos positions) []Link {
	b := []byte(maskInline(blocks))
	refs := make(map[string]string)
	lines := splitLines(string(b))
	inParagraph := false

	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		text := string(b[ln.start:ln.end])
		if strings.TrimSpace(text) == "" {
			inParagraph = false
			continue
		}
		content := containerContent(text, true)
		m := refDefRe.FindStringSubmatch(content)
		if m == nil || inParagraph || strings.HasPrefix(m[1], "^") {
			if atxRe.MatchString(content) {
				inParagraph = false
			} else {
				inParagraph = true
			}
			continue
		}
		rest := strings.TrimSpace(m[2])
		last := i
		if rest == "" && i+1 < len(lines) {
			last = i + 1
			rest = strings.TrimSpace(string(b[lines[last].start:lines[last].end]))
		}
		dest, end, ok := parseDestination(rest, 0)
		if !ok || end == 0 {
			inParagraph = true
			continue
		}
		tail := strings.TrimSpace(rest[end:])
		if !validReferenceTail(tail) {
			inParagraph = true
			continue
		}
		key := normalizeLabel(m[1])
		if _, exists := refs[key]; !exists {
			refs[key] = dest
		}
		blank(b, ln.start, lines[last].end)
		i = last
		inParagraph = false
	}

	s := string(b)
	var found []locatedLink
	add := func(offset int, target string, image bool) {
		l, c := pos.at(offset)
		found = append(found, locatedLink{offset, Link{Line: l, Column: c, Target: target, Image: image}})
	}
	consume := func(a, z int) {
		blank(b, a, z)
	}

	type bracket struct {
		start int
		open  int
		image bool
	}
	var stack []bracket

	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			if i+1 < len(s) {
				i++
			}
		case '\n':
			j := i + 1
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
			if j < len(s) && s[j] == '\n' {
				stack = nil
			}
		case '[':
			br := bracket{start: i, open: i}
			if i > 0 && s[i-1] == '!' {
				escaped := false
				for k := i - 2; k >= 0 && s[k] == '\\'; k-- {
					escaped = !escaped
				}
				if !escaped {
					br.start = i - 1
					br.image = true
				}
			}
			stack = append(stack, br)
		case ']':
			if len(stack) == 0 {
				continue
			}
			br := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			label := blocks[br.open+1 : i]
			next := i + 1
			if next < len(s) && s[next] == '(' {
				if dest, end, ok := parseInline(s, next); ok {
					add(br.start, dest, br.image)
					consume(next, end)
					i = end - 1
					continue
				}
			}
			if next < len(s) && s[next] == '[' {
				end := next + 1
				for end < len(s) && s[end] != ']' && s[end] != '[' && s[end] != '\n' {
					if s[end] == '\\' && end+1 < len(s) {
						end++
					}
					end++
				}
				if end < len(s) && s[end] == ']' {
					ref := normalizeLabel(blocks[next+1 : end])
					if ref == "" {
						ref = normalizeLabel(label)
					}
					if dest, ok := refs[ref]; ok {
						add(br.start, dest, br.image)
						consume(next, end+1)
						i = end
						continue
					}
				}
			}
			if dest, ok := refs[normalizeLabel(label)]; ok && strings.TrimSpace(label) != "" {
				add(br.start, dest, br.image)
			}
		}
	}

	// Raw HTML links and images embedded in Markdown.
	s = string(b)
	for _, m := range htmlAnyTag.FindAllStringSubmatchIndex(s, -1) {
		tag := strings.ToLower(s[m[2]:m[3]])
		for _, a := range attributes(s[m[4]:m[5]]) {
			switch {
			case (tag == "a") && a.name == "href":
				add(m[0], a.value, false)
			case (tag == "img" || tag == "video" || tag == "audio" || tag == "source") && a.name == "src":
				add(m[0], a.value, tag == "img")
			}
		}
		if tag == "a" || tag == "img" || tag == "video" || tag == "audio" || tag == "source" {
			consume(m[0], m[1])
		}
	}

	s = string(b)
	for _, m := range autoRe.FindAllStringSubmatchIndex(s, -1) {
		add(m[0], html.UnescapeString(s[m[2]:m[3]]), false)
		consume(m[0], m[1])
	}

	s = string(b)
	for _, m := range bareRe.FindAllStringIndex(s, -1) {
		if m[0] > 0 {
			prev, _ := utf8.DecodeLastRuneInString(s[:m[0]])
			if wordRune(prev) || prev == '/' || prev == '\\' || prev == '=' {
				continue
			}
		}
		u := s[m[0]:m[1]]
		for len(u) > 0 {
			last := u[len(u)-1]
			if strings.ContainsRune(".,;:!?*_~", rune(last)) {
				u = u[:len(u)-1]
				continue
			}
			if last == ')' && strings.Count(u, ")") > strings.Count(u, "(") {
				u = u[:len(u)-1]
				continue
			}
			if last == ']' && strings.Count(u, "]") > strings.Count(u, "[") {
				u = u[:len(u)-1]
				continue
			}
			break
		}
		if i := strings.Index(u, "://"); i >= 0 && i+3 < len(u) {
			add(m[0], html.UnescapeString(u), false)
		}
	}

	sort.SliceStable(found, func(i, j int) bool { return found[i].offset < found[j].offset })
	links := make([]Link, len(found))
	for i, f := range found {
		links[i] = f.link
	}
	return links
}
