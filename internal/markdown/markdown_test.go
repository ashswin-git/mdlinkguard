package markdown

import (
	"fmt"
	"reflect"
	"testing"
)

func TestSlug(t *testing.T) {
	tests := []struct{ input, want string }{
		{"Hello World", "hello-world"},
		{"Getting Started!", "getting-started"},
		{"What's new? Read & learn", "whats-new-read--learn"},
		{"snake_case and kebab-case", "snake_case-and-kebab-case"},
		{"Привет non-latin 你好", "привет-non-latin-你好"},
		{"😄 emoji", "-emoji"},
		{"C++ / C#", "c--c"},
		{"Version 2.0", "version-20"},
		{"Café déjà vu", "café-déjà-vu"},
		{"", ""},
		{"हिन्दी भाषा", "हिन्दी-भाषा"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := Slug(tt.input); got != tt.want {
				t.Errorf("Slug(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestDuplicateSlugs(t *testing.T) {
	s := NewSlugger()
	inputs := []string{"Intro", "Intro", "Intro-1", "Intro", "Other", "Other"}
	want := []string{"intro", "intro-1", "intro-1-1", "intro-2", "other", "other-1"}
	for i, in := range inputs {
		if got := s.Slug(in); got != want[i] {
			t.Errorf("%d: Slug(%q) = %q, want %q", i, in, got, want[i])
		}
	}
	if got := NewSlugger().Slug("Intro"); got != "intro" {
		t.Errorf("separate documents share state: %q", got)
	}
}

func targets(d *Document) []string {
	out := []string{}
	for _, l := range d.Links {
		out = append(out, l.Target)
	}
	return out
}

func TestExtractLinks(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{"inline", "[a](a.md) [b](b.md \"Title\") [c](c.md 'Title')", []string{"a.md", "b.md", "c.md"}},
		{"image", "![alt](img.png)", []string{"img.png"}},
		{"nested image", "[![alt](img.png)](page.md)", []string{"page.md", "img.png"}},
		{"parentheses", "[a](dir/file_(1).md)", []string{"dir/file_(1).md"}},
		{"angle destination", "[a](<my file.md>)", []string{"my file.md"}},
		{"empty", "[a]()", []string{""}},
		{"fragment", "[a](#section)", []string{"#section"}},
		{"multiline", "[multi\nline](\n a.md\n \"Title\")", []string{"a.md"}},
		{"references", "[one][Ref] [ref][] [REF]\n\n[ref]: target.md \"Title\"", []string{"target.md", "target.md", "target.md"}},
		{"reference image", "![pic][p]\n\n[p]: <pictures/a.png>", []string{"pictures/a.png"}},
		{"next line definition", "[a][x]\n\n[x]:\n  next.md", []string{"next.md"}},
		{"first definition wins", "[a]\n\n[a]: first.md\n[a]: second.md", []string{"first.md"}},
		{"undefined reference", "[a] [b][missing]", []string{}},
		{"unused reference", "[unused]: missing.md", []string{}},
		{"escaped", "\\[a](missing.md)", []string{}},
		{"autolink", "<https://example.com/a>", []string{"https://example.com/a"}},
		{"bare url", "See https://example.com/a_(b). And (https://example.org/x).", []string{"https://example.com/a_(b)", "https://example.org/x"}},
		{"external inline once", "[site](https://example.com)", []string{"https://example.com"}},
		{"html", "<a href=\"a.md\">A</a> <img src='b.png'> <img src=c.png>", []string{"a.md", "b.png", "c.png"}},
		{"entities", "[a](https://example.com/?a=1&amp;b=2)", []string{"https://example.com/?a=1&b=2"}},
		{"code in label", "[`code`](target.md)", []string{"target.md"}},
		{"footnote", "Text[^1]\n\n[^1]: A footnote.", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Parse(tt.src)
			if got := targets(d); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestImageAndPositions(t *testing.T) {
	d := Parse("# Title\n\n你好 ![image](a.png) [link](b.md)\n")
	want := []Link{
		{Line: 3, Column: 4, Target: "a.png", Image: true},
		{Line: 3, Column: 20, Target: "b.md", Image: false},
	}
	if !reflect.DeepEqual(d.Links, want) {
		t.Errorf("got %+v, want %+v", d.Links, want)
	}
}

func TestSkipCode(t *testing.T) {
	ignored := []string{
		"```\n[a](missing.md)\n# Hidden\n```",
		"~~~go\n[a](missing.md)\n# Hidden\n~~~",
		"````md\n```\n[a](missing.md)\n# Hidden\n````",
		"```\n~~~\n[a](missing.md)\n# Hidden\n```",
		"```\n[a](missing.md)\n# Hidden",
		"> ```\n> [a](missing.md)\n> # Hidden\n> ```",
		"- item\n\n  ```\n  [a](missing.md)\n  # Hidden\n  ```",
		"Text `[a](missing.md)` and ``[b](other.md)``.",
		"Multiline `code\n[a](missing.md)` end.",
		"Paragraph.\n\n    [a](missing.md)\n\nNext paragraph.",
		"<!-- [a](missing.md)\n# Hidden\n-->",
		"[unused]: safe.md",
	}
	for i, src := range ignored {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			d := Parse(src + "\n\n[visible](visible.md)")
			if got, want := targets(d), []string{"visible.md"}; !reflect.DeepEqual(got, want) {
				// An unclosed fence intentionally consumes the rest of the document.
				if i == 4 {
					if len(got) != 0 {
						t.Errorf("got %q, want no links", got)
					}
				} else {
					t.Errorf("got %q, want %q", got, want)
				}
			}
			if d.Anchors["hidden"] {
				t.Error("code heading created an anchor")
			}
		})
	}
}

func TestUnmatchedBackticksAndFrontMatter(t *testing.T) {
	d := Parse("---\ntitle: `[x](hidden.md)`\nlink: '[y](hidden.md)'\n---\n# Visible\n\nUnmatched ` [a](a.md)\n")
	if got, want := targets(d), []string{"a.md"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if !d.HasAnchor("visible") {
		t.Error("visible heading missing")
	}
}

func TestHeadingAnchors(t *testing.T) {
	src := "# Getting **Started** ##\n\n" +
		"## Use `my_func()» with _care_\n\n" +
		"## [Linked](a.md) heading\n\n" +
		"Setext Title\n============\n\n" +
		"Secondary\n---------\n\n" +
		"## Secondary\n\n" +
		"<a id=\"custom\"></a>\n<a name='legacy'></a>\n\n" +
		"## C#\n\n> ## Quoted heading\n"
	d := Parse(src)
	var got []string
	for _, h := range d.Headings {
		got = append(got, h.Anchor)
	}
	want := []string{"getting-started", "use-my_func-with-care", "linked-heading", "setext-title", "secondary", "secondary-1", "c", "quoted-heading"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("headings = %q, want %q", got, want)
	}
	for _, a := range []string{"custom", "legacy", "top", "", "user-content-secondary"} {
		if !d.HasAnchor(a) {
			t.Errorf("missing anchor %q", a)
		}
	}
	if d.HasAnchor("Secondary") {
		t.Error("anchor matching should be case-sensitive")
	}
}

func TestWindowsLineEndings(t *testing.T) {
	d := Parse("\ufeff# Hello\r\n\r\n[go](#hello)\r\n")
	if !d.HasAnchor("hello") || len(d.Links) != 1 || d.Links[0].Line != 3 {
		t.Errorf("unexpected document: %+v", d)
	}
}
