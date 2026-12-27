package linkpreview

import (
	"os"
	"reflect"
	"testing"
)

func fixturePage(t *testing.T, name string) Page {
	t.Helper()
	b, err := os.ReadFile("fixtures/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return Extract(string(b))
}

func ptr(s string) *string { return &s }

// deref shows a *string in failure messages.
func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return "\"" + *s + "\""
}

func assertStr(t *testing.T, field string, got, want *string) {
	t.Helper()
	if (got == nil) != (want == nil) || got != nil && *got != *want {
		t.Errorf("%s = %s, want %s", field, deref(got), deref(want))
	}
}

func assertTags(t *testing.T, field string, got, want []Tag) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s =\n  %q\nwant\n  %q", field, got, want)
	}
}

func TestExtractCompletePageInDocumentOrder(t *testing.T) {
	p := fixturePage(t, "full.html")
	assertStr(t, "Title", p.Title, ptr("Acme Rockets – Launch faster"))
	assertStr(t, "Description", p.Description, ptr("Acme builds reusable rockets for small teams. Book a launch in minutes."))
	assertStr(t, "Canonical", p.Canonical, ptr("https://acme.example/rockets"))
	assertStr(t, "Charset", p.Charset, ptr("utf-8"))
	assertStr(t, "Base", p.Base, nil)
	assertTags(t, "OpenGraph", p.OpenGraph, []Tag{
		{"og:type", "website"},
		{"og:site_name", "Acme"},
		{"og:title", "Acme Rockets"},
		{"og:description", "Reusable rockets for small teams."},
		{"og:url", "https://acme.example/rockets"},
		{"og:image", "https://acme.example/img/og-rockets.png"},
		{"og:image:width", "1200"},
		{"og:image:height", "630"},
		{"og:image:alt", "A rocket lifting off at dawn"},
	})
	assertTags(t, "Twitter", p.Twitter, []Tag{
		{"twitter:card", "summary_large_image"},
		{"twitter:site", "@acme"},
		{"twitter:title", "Acme Rockets on X"},
		{"twitter:image", "https://acme.example/img/x-rockets.png"},
	})
}

func TestExtractSkipsCommentsScriptsStylesTemplatesAndSVGTitles(t *testing.T) {
	p := fixturePage(t, "tricky.html")
	assertStr(t, "Title", p.Title, ptr("The real title — tricky"))
	assertTags(t, "OpenGraph", p.OpenGraph, []Tag{
		{"og:title", `Tom & Jerry's "Show"`},
		{"og:description", `Single "quoted" > still inside`},
		{"og:image", "Content before property"},
		{"og:image", "https://cdn.example/second.png"},
		{"og:locale", "en_US"},
	})
}

func TestExtractFirstDescriptionAndCanonicalWin(t *testing.T) {
	p := fixturePage(t, "tricky.html")
	assertStr(t, "Description", p.Description, ptr("Unquoted"))
	// rel is a token list, so "stylesheet canonical" counts.
	assertStr(t, "Canonical", p.Canonical, ptr("https://example.com/tricky"))
	assertTags(t, "Twitter", p.Twitter, []Tag{
		{"twitter:card", "summary"},
		{"twitter:description", "Spread over lines"},
	})
}

func TestExtractBarePageYieldsNothing(t *testing.T) {
	if p := fixturePage(t, "bare.html"); !reflect.DeepEqual(p, Page{}) {
		t.Errorf("Extract(bare.html) = %+v, want an empty Page", p)
	}
}

func TestExtractKeepsBaseRelativeURLsAndLegacyCharset(t *testing.T) {
	p := fixturePage(t, "relative.html")
	assertStr(t, "Base", p.Base, ptr("/blog/"))
	assertStr(t, "Canonical", p.Canonical, ptr("posts/hello?ref=nav"))
	assertStr(t, "Charset", p.Charset, ptr("windows-1252"))
	assertTags(t, "OpenGraph", p.OpenGraph, []Tag{{"og:image", "../img/cover.jpg"}, {"og:title", "Hello"}})
}

func TestExtractUnterminatedMarkupEndsTheScan(t *testing.T) {
	cases := []struct {
		doc  string
		want Page
	}{
		{"<title>Never closed", Page{Title: ptr("Never closed")}},
		{`<meta property="og:title" content="cut`, Page{OpenGraph: []Tag{{"og:title", "cut"}}}},
		{"<!-- open comment <title>x</title>", Page{}},
		{"<", Page{}},
		{"</", Page{}},
		{"<meta", Page{}},
		{"<svg><title>tip</title>", Page{}},
		{"<script>never closed <title>x</title>", Page{}},
	}
	for _, c := range cases {
		if got := Extract(c.doc); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Extract(%q) = %+v, want %+v", c.doc, got, c.want)
		}
	}
}

func TestExtractDecodesAttributesTheWayBrowsersDo(t *testing.T) {
	p := Extract(`<meta property="og:url" content="https://x.example/?a=1&region=us&amp;b=2&copy=3&notit&lt">` +
		`<meta property="og:title" content="&#169; &copy &#x1b;[31mred">`)
	assertTags(t, "OpenGraph", p.OpenGraph, []Tag{
		{"og:url", "https://x.example/?a=1&region=us&b=2&copy=3&notit<"},
		{"og:title", "© © [31mred"},
	})
}

func TestCharsetOf(t *testing.T) {
	assertStr(t, "utf-8", charsetOf("text/html; charset=UTF-8"), ptr("utf-8"))
	assertStr(t, "quoted", charsetOf(`text/html;charset="ISO-8859-1"; x=y`), ptr("iso-8859-1"))
	assertStr(t, "none", charsetOf("text/html"), nil)
}

func TestCleanText(t *testing.T) {
	cases := map[string]string{
		"  a \n\t b  ":       "a b",
		"red\x1b[31mtext":    "red [31mtext",
		"":                   "",
		"bad \xff byte\x7f!": "bad � byte !",
	}
	for in, want := range cases {
		if got := CleanText(in); got != want {
			t.Errorf("CleanText(%q) = %q, want %q", in, got, want)
		}
	}
}
