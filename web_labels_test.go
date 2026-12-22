package main

import (
	"html"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

var (
	htmlCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlTagRe     = regexp.MustCompile(`(?s)<[^>]*>`)
	htmlAttrRe    = regexp.MustCompile("([^\\s\"'<>/=]+)(\\s*=\\s*(\"[^\"]*\"|'[^']*'|[^\\s\"'=<>`]+))?")
)

// tagEnd returns the index of the '>' that closes the tag starting before from,
// skipping any '>' inside quoted attribute values. -1 if there is none.
func tagEnd(s string, from int) int {
	var quote byte
	for i := from; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i
		}
	}
	return -1
}

// TestIconButtonsHaveLabels fails for every <button> in web/index.html that has
// no accessible name: no word of visible text, no x-text and no aria-label
// (static or bound with :aria-label). A bare symbol such as × or ↺ does not count.
func TestIconButtonsHaveLabels(t *testing.T) {
	src, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	// Blank out comments but keep newlines, so line numbers stay right.
	page := htmlCommentRe.ReplaceAllStringFunc(string(src), func(c string) string {
		return strings.Map(func(r rune) rune {
			if r == '\n' {
				return r
			}
			return ' '
		}, c)
	})
	lower := strings.ToLower(page)

	checked := 0
	for pos := 0; ; {
		i := strings.Index(lower[pos:], "<button")
		if i < 0 {
			break
		}
		start := pos + i
		pos = start + len("<button")
		if pos >= len(lower) || !strings.ContainsRune(" \t\r\n>", rune(lower[pos])) {
			continue // e.g. <buttonish>
		}
		end := tagEnd(page, start)
		if end < 0 {
			t.Fatalf("line %d: unterminated <button> tag", strings.Count(page[:start], "\n")+1)
		}
		closeAt := strings.Index(lower[end+1:], "</button>")
		if closeAt < 0 {
			t.Fatalf("line %d: <button> without </button>", strings.Count(page[:start], "\n")+1)
		}
		content := page[end+1 : end+1+closeAt]
		checked++

		hasLabel := strings.Contains(content, "x-text")
		for _, m := range htmlAttrRe.FindAllStringSubmatch(strings.ToLower(page[start+len("<button"):end]), -1) {
			if strings.HasSuffix(m[1], "aria-label") || m[1] == "x-text" {
				hasLabel = true
			}
		}
		// Decode entities first: &times; is a symbol, not a word.
		text := html.UnescapeString(htmlTagRe.ReplaceAllString(content, " "))
		if strings.IndexFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
			hasLabel = true
		}
		if !hasLabel {
			tag := strings.Join(strings.Fields(page[start:end+1]), " ")
			if len(tag) > 120 {
				tag = tag[:120] + "..."
			}
			t.Errorf("web/index.html:%d: button has no label: %s", strings.Count(page[:start], "\n")+1, tag)
		}
	}
	if checked == 0 {
		t.Fatal("found no <button> elements; the scanner is broken")
	}
	t.Logf("checked %d buttons", checked)
}
