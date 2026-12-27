package linkpreview

import (
	"html"
	"strings"
	"unicode/utf8"
)

// Tag is one Open Graph or Twitter card tag, in document order.
type Tag struct {
	Property string `json:"property"`
	Content  string `json:"content"`
}

// Page is the metadata a page declares in its markup, with entities decoded and whitespace
// collapsed. URLs are kept as written; BuildReport makes them absolute. A nil field is missing.
type Page struct {
	Title       *string
	Description *string
	Canonical   *string
	// Base is the first <base href>, which relative URLs on the page resolve against.
	Base *string
	// Charset is the charset from <meta charset> or <meta http-equiv="content-type">, lowercased.
	Charset   *string
	OpenGraph []Tag
	Twitter   []Tag
}

// attr is one attribute of a start tag. Names are lowercased; values are as written.
type attr struct {
	name  string
	value string
}

// startTag is a start tag and the offset just past its '>'.
type startTag struct {
	name        string
	attrs       []attr
	end         int
	selfClosing bool
}

// isRawText reports whether name is an element whose contents are text, not markup, so a <meta>
// inside it is not a tag. <template> is markup, but it is never rendered, so it is skipped the
// same way.
func isRawText(name string) bool {
	switch name {
	case "script", "style", "textarea", "title", "iframe", "noembed", "noframes", "xmp", "template":
		return true
	}
	return false
}

// Extract reads the preview metadata from an HTML document without running any script.
//
// The scanner walks the markup once, front to back. It reads <title>, <meta>, <link> and <base>
// tags, skips comments and the contents of raw-text elements such as <script> and <style>, and
// ignores <title> elements inside inline SVG or MathML. It is not a full HTML5 tree builder: it
// reads tags wherever they appear, which is also what link-preview crawlers do.
func Extract(doc string) Page {
	lower := asciiLower(doc)
	n := len(doc)
	var page Page
	// Depth inside <svg> or <math>, where <title> is a tooltip, not the page title.
	foreign := 0
	for i := 0; i < n; {
		if doc[i] != '<' || i+1 >= n {
			i++
			continue
		}
		next := doc[i+1]
		switch {
		case strings.HasPrefix(lower[i:], "<!--"):
			i = after(lower, "-->", i+4)
		case next == '!' || next == '?':
			i = after(lower, ">", i+2)
		case next == '/':
			nameEnd := nameEndAt(lower, i+2)
			name := lower[i+2 : nameEnd]
			if (name == "svg" || name == "math") && foreign > 0 {
				foreign--
			}
			i = after(lower, ">", nameEnd)
		case isASCIIAlpha(next):
			tag := readStartTag(doc, lower, i)
			i = tag.end
			if tag.name == "svg" || tag.name == "math" {
				if !tag.selfClosing {
					foreign++
				}
			} else if isRawText(tag.name) && !tag.selfClosing {
				closeAt := n
				if at := strings.Index(lower[i:], "</"+tag.name); at >= 0 {
					closeAt = i + at
				}
				if tag.name == "title" && foreign == 0 && page.Title == nil {
					page.Title = nonEmpty(CleanText(html.UnescapeString(doc[i:closeAt])))
				}
				i = after(lower, ">", closeAt)
			} else if foreign == 0 {
				readHeadTag(tag, &page)
			}
		default:
			i++
		}
	}
	return page
}

// readHeadTag records what a <meta>, <link> or <base> tag says about the page.
func readHeadTag(tag startTag, page *Page) {
	switch tag.name {
	case "meta":
		if cs, ok := tag.attr("charset"); ok && page.Charset == nil {
			page.Charset = nonEmpty(asciiLower(strings.TrimSpace(cs)))
		}
		equiv, _ := tag.attr("http-equiv")
		equiv = asciiLower(strings.TrimSpace(equiv))
		raw, ok := tag.attr("content")
		if !ok {
			return
		}
		content := CleanText(raw)
		if equiv == "content-type" && page.Charset == nil {
			page.Charset = charsetOf(content)
			return
		}
		key, ok := tag.attr("property")
		if !ok {
			key, _ = tag.attr("name")
		}
		key = asciiLower(strings.TrimSpace(key))
		switch {
		case strings.HasPrefix(key, "og:"):
			page.OpenGraph = append(page.OpenGraph, Tag{Property: key, Content: content})
		case strings.HasPrefix(key, "twitter:"):
			page.Twitter = append(page.Twitter, Tag{Property: key, Content: content})
		case key == "description" && page.Description == nil:
			page.Description = nonEmpty(content)
		}
	case "link":
		rel, _ := tag.attr("rel")
		href, ok := tag.attr("href")
		if page.Canonical == nil && hasToken(asciiLower(rel), "canonical") && ok {
			page.Canonical = nonEmpty(strings.TrimSpace(href))
		}
	case "base":
		if href, ok := tag.attr("href"); ok && page.Base == nil {
			page.Base = nonEmpty(strings.TrimSpace(href))
		}
	}
}

// charsetOf returns the charset named in a Content-Type value such as
// "text/html; charset=UTF-8", lowercased, or nil.
func charsetOf(contentType string) *string {
	lower := asciiLower(contentType)
	at := strings.Index(lower, "charset=")
	if at < 0 {
		return nil
	}
	rest := strings.TrimSpace(lower[at+len("charset="):])
	end := 0
	for end < len(rest) && rest[end] != ';' && !isSpace(rest[end]) {
		end++
	}
	value := strings.NewReplacer(`"`, "", "'", "").Replace(rest[:end])
	return nonEmpty(value)
}

// attr returns the value of attribute name, entity-decoded, and whether the tag has it.
func (t startTag) attr(name string) (string, bool) {
	for _, a := range t.attrs {
		if a.name == name {
			return decodeAttribute(a.value), true
		}
	}
	return "", false
}

// readStartTag reads the start tag whose '<' is at i. Quoted values may contain '>'.
func readStartTag(doc, lower string, i int) startTag {
	n := len(doc)
	nameEnd := nameEndAt(lower, i+1)
	tag := startTag{name: lower[i+1 : nameEnd]}
	j := nameEnd
	for {
		for j < n && (isSpace(doc[j]) || doc[j] == '/') {
			tag.selfClosing = doc[j] == '/'
			j++
		}
		if j >= n {
			tag.end = n
			return tag
		}
		if doc[j] == '>' {
			tag.end = j + 1
			return tag
		}
		tag.selfClosing = false
		start := j
		// A name may begin with '=', so step over the first byte before looking for the end.
		j++
		for j < n && !isSpace(doc[j]) && doc[j] != '=' && doc[j] != '>' && doc[j] != '/' {
			j++
		}
		name := lower[start:j]
		for j < n && isSpace(doc[j]) {
			j++
		}
		value := ""
		if j < n && doc[j] == '=' {
			j++
			for j < n && isSpace(doc[j]) {
				j++
			}
			if j < n && (doc[j] == '"' || doc[j] == '\'') {
				closeAt := n
				if at := strings.IndexByte(doc[j+1:], doc[j]); at >= 0 {
					closeAt = j + 1 + at
				}
				value = doc[j+1 : closeAt]
				j = min(closeAt+1, n)
			} else {
				vstart := j
				for j < n && !isSpace(doc[j]) && doc[j] != '>' {
					j++
				}
				value = doc[vstart:j]
			}
		}
		// The first of two attributes with the same name wins, as in browsers.
		if _, dup := tag.findAttr(name); !dup {
			tag.attrs = append(tag.attrs, attr{name: name, value: value})
		}
	}
}

func (t startTag) findAttr(name string) (attr, bool) {
	for _, a := range t.attrs {
		if a.name == name {
			return a, true
		}
	}
	return attr{}, false
}

// decodeAttribute decodes character references in an attribute value. It follows the HTML5 rule
// for attributes: a named reference without its ';' is decoded only when the whole name is a
// known entity and is not followed by '='. So "?a=1&region=us" keeps "&region", where text
// decoding would turn "&reg" into "®".
func decodeAttribute(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '&' {
			b.WriteByte(s[i])
			continue
		}
		j := i + 1
		for j < len(s) && isASCIIAlnum(s[j]) {
			j++
		}
		if j > i+1 && (j == len(s) || s[j] != ';') && !isWholeEntity(s[i:j], j < len(s) && s[j] == '=') {
			b.WriteString("&amp;")
			continue
		}
		b.WriteByte('&')
	}
	return html.UnescapeString(b.String())
}

// isWholeEntity reports whether ref, such as "&amp", is a complete named reference that HTML
// decodes without a ';'. html.UnescapeString decodes a full match to one character, and a
// prefix match leaves the rest of the name behind.
func isWholeEntity(ref string, beforeEquals bool) bool {
	if beforeEquals {
		return false
	}
	out := html.UnescapeString(ref)
	return out != "&" && utf8.RuneCountInString(out) == 1
}

// nameEndAt returns the offset where a tag name that starts at i ends.
func nameEndAt(s string, i int) int {
	j := i
	for j < len(s) && !isSpace(s[j]) && s[j] != '/' && s[j] != '>' {
		j++
	}
	return j
}

// after returns the offset just past the next lit at or after from, or the end of s.
func after(s, lit string, from int) int {
	if from >= len(s) {
		return len(s)
	}
	at := strings.Index(s[from:], lit)
	if at < 0 {
		return len(s)
	}
	return from + at + len(lit)
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == 0x0c
}

func isASCIIAlpha(b byte) bool {
	return 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}

func isASCIIAlnum(b byte) bool {
	return isASCIIAlpha(b) || '0' <= b && b <= '9'
}

// asciiLower lowercases ASCII letters only, so byte offsets in the result match the input.
func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if 'A' <= s[i] && s[i] <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if 'A' <= b[j] && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// hasToken reports whether the whitespace-separated list contains token.
func hasToken(list, token string) bool {
	for _, t := range strings.Fields(list) {
		if t == token {
			return true
		}
	}
	return false
}

// CleanText turns every run of whitespace or control characters in s into one space and trims
// the ends. Control characters go too, so a page can't send escape sequences to a terminal.
func CleanText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	gap := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= 0x20 || c == 0x7f {
			gap = b.Len() > 0
			continue
		}
		if gap {
			b.WriteByte(' ')
			gap = false
		}
		b.WriteByte(c)
	}
	return strings.ToValidUTF8(b.String(), "�")
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
