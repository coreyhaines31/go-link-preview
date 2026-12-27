package linkpreview

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// errorOf is the message of a read error, or a marker that fails any comparison.
func errorOf(_ Document, err error) string {
	if err == nil {
		return "<no error>"
	}
	if _, ok := err.(*ReadError); !ok {
		return fmt.Sprintf("<%T is not a *ReadError: %v>", err, err)
	}
	return err.Error()
}

func TestFetchPageOverLocalHTTP(t *testing.T) {
	site := newSite(t)
	doc, err := Fetch(site.URL + "/page")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Status == nil || *doc.Status != 200 {
		t.Errorf("Status = %v, want 200", doc.Status)
	}
	assertStr(t, "FinalURL", doc.FinalURL, ptr(site.URL+"/page"))
	assertStr(t, "ContentType", doc.ContentType, ptr("text/html; charset=utf-8"))
	if len(doc.Redirects) != 0 {
		t.Errorf("Redirects = %v, want none", doc.Redirects)
	}
	assertStr(t, "Title", Extract(doc.HTML).Title, ptr("Acme Rockets – Launch faster"))
}

func TestFetchFollowsRedirectsAndReportsEveryHop(t *testing.T) {
	site := newSite(t)
	doc, err := Fetch(site.URL + "/old")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Source != site.URL+"/old" {
		t.Errorf("Source = %q", doc.Source)
	}
	assertStr(t, "FinalURL", doc.FinalURL, ptr(site.URL+"/page"))
	want := []Hop{{site.URL + "/old", 301}, {site.URL + "/moved", 302}}
	if !reflect.DeepEqual(doc.Redirects, want) {
		t.Errorf("Redirects = %v, want %v", doc.Redirects, want)
	}
	if doc.Status == nil || *doc.Status != 200 {
		t.Errorf("Status = %v, want 200", doc.Status)
	}
}

func TestFetchRedirectLoopMissingLocationAndTooManyHops(t *testing.T) {
	site := newSite(t)
	if e := errorOf(Fetch(site.URL + "/loop")); e != "redirect loop at "+site.URL+"/loop" {
		t.Errorf("loop: %q", e)
	}
	if e := errorOf(Fetch(site.URL + "/no-location")); e != "HTTP 302 redirect from "+site.URL+"/no-location has no Location header" {
		t.Errorf("no location: %q", e)
	}
	if e := errorOf(Fetch(site.URL + "/hop/0")); e != "more than 10 redirects, starting at "+site.URL+"/hop/0" {
		t.Errorf("too many: %q", e)
	}
}

func TestFetchFollowsExactlyMaxRedirects(t *testing.T) {
	site := newSite(t)
	// /countdown/9 takes ten redirects to reach /page: nine 308s and a 303.
	doc, err := Fetch(site.URL + "/countdown/9")
	if err != nil {
		t.Fatalf("ten redirects failed: %v", err)
	}
	if len(doc.Redirects) != 10 || doc.Redirects[9] != (Hop{site.URL + "/countdown/0", 303}) {
		t.Errorf("Redirects = %v", doc.Redirects)
	}
	if e := errorOf(Fetch(site.URL + "/countdown/10")); !strings.HasPrefix(e, "more than 10 redirects") {
		t.Errorf("eleven redirects: %q", e)
	}
}

func TestFetchErrorStatusAndNonHTMLResponse(t *testing.T) {
	site := newSite(t)
	if e := errorOf(Fetch(site.URL + "/missing")); e != "HTTP 404 from "+site.URL+"/missing" {
		t.Errorf("404: %q", e)
	}
	if e := errorOf(Fetch(site.URL + "/data.json")); e != site.URL+"/data.json is not an HTML page (Content-Type: application/json)" {
		t.Errorf("json: %q", e)
	}
}

func TestFetchRefusesPagesOverTheLimit(t *testing.T) {
	site := newSite(t)
	e := errorOf(Fetch(site.URL + "/big"))
	if e != "cannot fetch "+site.URL+"/big: the page is larger than 5242880 bytes" {
		t.Errorf("big: %q", e)
	}
}

func TestFetchSendsItsUserAgentOverHTTP11WithoutCompression(t *testing.T) {
	site := newSite(t)
	doc, err := Fetch(site.URL + "/headers")
	if err != nil {
		t.Fatal(err)
	}
	p := Extract(doc.HTML)
	assertStr(t, "User-Agent", p.Title, ptr(UserAgent))
	assertStr(t, "Accept-Encoding|Proto", p.Description, ptr("|HTTP/1.1"))
}

func TestReadSourceClosedPortIsAReadError(t *testing.T) {
	// Port 1 (tcpmux) is reserved and nothing listens on it here.
	e := errorOf(ReadSource("http://127.0.0.1:1/"))
	if !strings.HasPrefix(e, "cannot fetch http://127.0.0.1:1/: could not connect") {
		t.Errorf("closed port: %q", e)
	}
}

func TestReadSourceRejectsURLsItCannotFetch(t *testing.T) {
	for source, want := range map[string]string{
		"http://":          "cannot fetch http://: invalid URL (no host)",
		"http://[::1":      "cannot fetch http://[::1: invalid URL (",
		"https://a b.test": "cannot fetch https://a b.test: invalid URL (",
	} {
		if e := errorOf(ReadSource(source)); !strings.HasPrefix(e, want) {
			t.Errorf("ReadSource(%q) error = %q, want prefix %q", source, e, want)
		}
	}
}

func TestReadSourceReadsLocalFilesWithoutTheNetwork(t *testing.T) {
	doc, err := ReadSource("fixtures/full.html")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Source != "fixtures/full.html" || doc.FinalURL != nil || doc.Status != nil || len(doc.Redirects) != 0 {
		t.Errorf("a file has fetch details: %+v", doc)
	}
	assertStr(t, "Canonical", Extract(doc.HTML).Canonical, ptr("https://acme.example/rockets"))
	prefixed, err := ReadSource("file://fixtures/bare.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prefixed.HTML, "no metadata") {
		t.Errorf("file:// read the wrong file: %q", prefixed.HTML)
	}
}

func TestReadSourceMissingFileHintsAtURLs(t *testing.T) {
	const hint = "(to fetch a URL, start it with http:// or https://)"
	e := errorOf(ReadSource("example.com"))
	if !strings.HasPrefix(e, "cannot read file example.com: ") || !strings.HasSuffix(e, hint) {
		t.Errorf("example.com: %q", e)
	}
	if e := errorOf(ReadSource("www.example.com/pricing")); !strings.HasSuffix(e, hint) {
		t.Errorf("www.example.com/pricing: %q", e)
	}
	for _, source := range []string{"fixtures/nope", "nope.html", "./nope", "fixtures"} {
		if e := errorOf(ReadSource(source)); strings.Contains(e, "to fetch a URL") {
			t.Errorf("%s hints at a URL: %q", source, e)
		}
	}
}

func TestIsURL(t *testing.T) {
	for _, s := range []string{"https://example.com", "HTTP://example.com"} {
		if !isURL(s) {
			t.Errorf("isURL(%q) = false", s)
		}
	}
	for _, s := range []string{"example.com", "file:///tmp/a.html", "ftp://example.com"} {
		if isURL(s) {
			t.Errorf("isURL(%q) = true", s)
		}
	}
}

func TestIsHTMLType(t *testing.T) {
	for _, s := range []string{"text/html", "Text/HTML; charset=utf-8", "application/xhtml+xml", ""} {
		if !isHTMLType(s) {
			t.Errorf("isHTMLType(%q) = false", s)
		}
	}
	for _, s := range []string{"application/json", "image/png", "text/plain"} {
		if isHTMLType(s) {
			t.Errorf("isHTMLType(%q) = true", s)
		}
	}
}
