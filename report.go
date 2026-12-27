package linkpreview

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Card is what a link preview most likely shows. Each field takes the first of: the Open Graph
// tag, the Twitter tag, then the plain HTML value. URLs are absolute when the page's address is
// known.
type Card struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Image       *string `json:"image"`
	URL         *string `json:"url"`
	SiteName    *string `json:"site_name"`
	Card        *string `json:"card"`
}

// Report is what a page declares, what a share card would most likely show, and what is
// missing. In JSON, missing values are null and lists are always present.
type Report struct {
	Source      string  `json:"source"`
	FinalURL    *string `json:"final_url"`
	Status      *int    `json:"status"`
	Redirects   []Hop   `json:"redirects"`
	ContentType *string `json:"content_type"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
	// Canonical is the canonical URL, made absolute when the page's address is known.
	Canonical *string  `json:"canonical"`
	OpenGraph []Tag    `json:"open_graph"`
	Twitter   []Tag    `json:"twitter"`
	Preview   Card     `json:"preview"`
	Warnings  []string `json:"warnings"`
}

const (
	// TitleLimit is about where search results cut a title.
	TitleLimit = 60
	// DescriptionLimit is about where search results cut a meta description.
	DescriptionLimit = 160
)

// BuildReport builds the report for doc.
func BuildReport(doc Document) Report {
	page := Extract(doc.HTML)
	base := baseURL(doc.FinalURL, page.Base)
	preview := Card{
		Title:       either(first(page.OpenGraph, "og:title"), first(page.Twitter, "twitter:title"), page.Title),
		Description: either(first(page.OpenGraph, "og:description"), first(page.Twitter, "twitter:description"), page.Description),
		Image:       resolveOpt(base, either(imageOf(page.OpenGraph, "og:image"), imageOf(page.Twitter, "twitter:image"))),
		URL:         resolveOpt(base, either(first(page.OpenGraph, "og:url"), page.Canonical, doc.FinalURL)),
		SiteName:    first(page.OpenGraph, "og:site_name"),
		Card:        first(page.Twitter, "twitter:card"),
	}
	// The HTTP header wins over the page's own <meta charset>, as in browsers.
	var headerCharset *string
	if doc.ContentType != nil {
		headerCharset = charsetOf(*doc.ContentType)
	}
	warnings := warningsFor(page, either(headerCharset, page.Charset))
	if downgrades(doc.Redirects, doc.FinalURL) {
		warnings = append(warnings, "A redirect goes from https:// to http://. Some apps refuse to show a card for it.")
	}
	return Report{
		Source:      doc.Source,
		FinalURL:    doc.FinalURL,
		Status:      doc.Status,
		Redirects:   orEmpty(doc.Redirects),
		ContentType: doc.ContentType,
		Title:       page.Title,
		Description: page.Description,
		Canonical:   resolveOpt(base, page.Canonical),
		OpenGraph:   orEmpty(page.OpenGraph),
		Twitter:     orEmpty(page.Twitter),
		Preview:     preview,
		Warnings:    warnings,
	}
}

// warningsFor lists the problems a marketer would want to fix before sharing the link.
func warningsFor(page Page, charset *string) []string {
	w := []string{}
	if page.Title == nil {
		w = append(w, "No <title>. Search results and browser tabs fall back to the URL.")
	} else if n := utf8.RuneCountInString(*page.Title); n > TitleLimit {
		w = append(w, fmt.Sprintf("The title is %d characters. Search results usually cut titles after about %d.", n, TitleLimit))
	}
	if page.Description == nil {
		w = append(w, "No meta description. Search engines pick their own snippet from the page.")
	} else if n := utf8.RuneCountInString(*page.Description); n > DescriptionLimit {
		w = append(w, fmt.Sprintf("The meta description is %d characters. Search results usually cut it after about %d.", n, DescriptionLimit))
	}
	if page.Canonical == nil {
		w = append(w, "No canonical link. Search engines guess which URL is the main one.")
	}
	if first(page.OpenGraph, "og:title") == nil {
		w = append(w, "No og:title. Facebook, LinkedIn and Slack fall back to the <title>.")
	}
	if first(page.OpenGraph, "og:description") == nil {
		w = append(w, "No og:description. Facebook, LinkedIn and Slack fall back to the meta description.")
	}
	if img := imageOf(page.OpenGraph, "og:image"); img == nil {
		w = append(w, "No og:image. Most apps show the link without a picture.")
	} else if !isURL(*img) {
		w = append(w, fmt.Sprintf("og:image is a relative URL (%s). Crawlers expect an absolute URL.", *img))
	}
	if first(page.OpenGraph, "og:url") == nil {
		w = append(w, "No og:url. Shares of this page may be counted under different URLs.")
	}
	if first(page.Twitter, "twitter:card") == nil {
		w = append(w, "No twitter:card. X needs it to show a card for the link.")
	}
	if charset != nil && *charset != "utf-8" && *charset != "utf8" {
		w = append(w, fmt.Sprintf("The page is encoded as %s. v1 reads text as UTF-8, so accented or non-Latin characters may be wrong.", *charset))
	}
	return w
}

// downgrades reports whether a redirect in the chain leaves HTTPS for plain HTTP.
func downgrades(hops []Hop, finalURL *string) bool {
	urls := make([]string, 0, len(hops)+1)
	for _, h := range hops {
		urls = append(urls, asciiLower(h.URL))
	}
	if finalURL != nil {
		urls = append(urls, asciiLower(*finalURL))
	}
	for i := 1; i < len(urls); i++ {
		if strings.HasPrefix(urls[i-1], "https://") && strings.HasPrefix(urls[i], "http://") {
			return true
		}
	}
	return false
}

// imageOf returns the first value of property, or of its ":url" and ":src" spellings, which some
// pages use for images.
func imageOf(tags []Tag, property string) *string {
	return either(first(tags, property), first(tags, property+":url"), first(tags, property+":src"))
}

// first returns the first non-empty value of property.
func first(tags []Tag, property string) *string {
	for _, t := range tags {
		if t.Property == property && t.Content != "" {
			c := t.Content
			return &c
		}
	}
	return nil
}

// either returns the first value that is present.
func either(values ...*string) *string {
	for _, v := range values {
		if v != nil {
			return v
		}
	}
	return nil
}

// baseURL is the URL relative links on the page resolve against: the page's own address,
// adjusted by <base href> if it has one. It is nil for a local file without an absolute <base>.
func baseURL(pageURL, base *string) *string {
	if base == nil {
		return pageURL
	}
	if isURL(*base) {
		return base
	}
	return resolveOpt(pageURL, base)
}

// resolveOpt resolves href against base, or returns href as written when base is missing or
// either is invalid.
func resolveOpt(base, href *string) *string {
	if href == nil || base == nil {
		return href
	}
	u, err := resolveURL(*base, *href)
	if err != nil {
		return href
	}
	return &u
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// failure is what JSON output holds when the page cannot be read.
type failure struct {
	Source string `json:"source"`
	Error  string `json:"error"`
}

// RenderJSON returns the report as indented JSON, ending in a newline.
func RenderJSON(r Report) string {
	return encodeJSON(r)
}

// RenderJSONError returns the JSON printed when source cannot be read.
func RenderJSONError(source, message string) string {
	return encodeJSON(failure{Source: source, Error: message})
}

func encodeJSON(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	// Warnings mention <title>; keep it readable instead of \u003c.
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		// Every value here is strings, numbers and lists of them.
		panic(err)
	}
	return buf.String()
}

// RenderText returns the report as text for a terminal.
func RenderText(r Report) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Link preview for %s\n", r.Source)
	if r.FinalURL != nil {
		section(&out, "Fetched")
		row(&out, "Final URL", *r.FinalURL)
		status := 0
		if r.Status != nil {
			status = *r.Status
		}
		row(&out, "Status", fmt.Sprint(status))
		if len(r.Redirects) == 0 {
			row(&out, "Redirects", "none")
		} else {
			row(&out, "Redirects", fmt.Sprint(len(r.Redirects)))
			for i, hop := range r.Redirects {
				row(&out, "", fmt.Sprintf("%d. %d %s", i+1, hop.Status, hop.URL))
			}
		}
		row(&out, "Content type", or(r.ContentType, "(not sent)"))
	}
	section(&out, "Page")
	row(&out, "Title", or(r.Title, "(none)"))
	row(&out, "Description", or(r.Description, "(none)"))
	row(&out, "Canonical", or(r.Canonical, "(none)"))
	tags(&out, "Open Graph", r.OpenGraph)
	tags(&out, "Twitter card", r.Twitter)
	section(&out, "Share preview")
	row(&out, "Title", or(r.Preview.Title, "(none)"))
	row(&out, "Description", or(r.Preview.Description, "(none)"))
	row(&out, "Image", or(r.Preview.Image, "(none)"))
	row(&out, "URL", or(r.Preview.URL, "(none)"))
	row(&out, "Site name", or(r.Preview.SiteName, "(none)"))
	row(&out, "Card type", or(r.Preview.Card, "(none)"))
	if len(r.Warnings) == 0 {
		section(&out, "Warnings: none")
	} else {
		section(&out, fmt.Sprintf("Warnings (%d)", len(r.Warnings)))
		for _, w := range r.Warnings {
			fmt.Fprintf(&out, "  - %s\n", w)
		}
	}
	return out.String()
}

func or(s *string, fallback string) string {
	if s == nil {
		return fallback
	}
	return *s
}

func section(out *strings.Builder, name string) {
	fmt.Fprintf(out, "\n%s\n", name)
}

// row writes one "label  value" line, with labels padded to one column.
func row(out *strings.Builder, label, value string) {
	fmt.Fprintf(out, "  %-14s%s\n", label, value)
}

func tags(out *strings.Builder, name string, list []Tag) {
	if len(list) == 0 {
		section(out, name+": none")
		return
	}
	section(out, fmt.Sprintf("%s (%d)", name, len(list)))
	width := 0
	for _, t := range list {
		width = max(width, utf8.RuneCountInString(t.Property))
	}
	for _, t := range list {
		fmt.Fprintf(out, "  %-*s%s\n", width+2, t.Property, t.Content)
	}
}
