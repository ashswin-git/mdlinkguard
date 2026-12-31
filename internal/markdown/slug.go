package markdown

import (
	"strconv"
	"strings"
	"unicode"
)

// Slug converts plain heading text into a GitHub-style anchor.
// Letters, combining marks, numbers, hyphens and underscores are retained;
// other punctuation is removed and each space becomes a hyphen.
func Slug(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Slugger generates unique anchors within a single document.
type Slugger struct {
	seen map[string]int
}

// NewSlugger returns an empty Slugger.
func NewSlugger() *Slugger {
	return &Slugger{seen: make(map[string]int)}
}

// Slug returns a unique slug, adding -1, -2, ... suffixes for duplicates.
func (s *Slugger) Slug(text string) string {
	original := Slug(text)
	result := original
	for {
		if _, taken := s.seen[result]; !taken {
			break
		}
		s.seen[original]++
		result = original + "-" + strconv.Itoa(s.seen[original])
	}
	s.seen[result] = 0
	return result
}
