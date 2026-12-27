package linkpreview

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// fetched is fixtures/name as if it had been fetched from url.
func fetched(t *testing.T, name, url string) Document {
	t.Helper()
	b, err := os.ReadFile("fixtures/" + name)
	if err != nil {
		t.Fatal(err)
	}
	status, contentType := 200, "text/html"
	return Document{Source: url, FinalURL: &url, Status: &status, ContentType: &contentType, HTML: string(b)}
}

func htmlDoc(html string) Document {
	return Document{Source: "page.html", HTML: html}
}

func assertWarnings(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Warnings =\n  %q\nwant\n  %q", got, want)
	}
}

func assertCard(t *testing.T, got, want Card) {
	t.Helper()
	assertStr(t, "Preview.Title", got.Title, want.Title)
	assertStr(t, "Preview.Description", got.Description, want.Description)
	assertStr(t, "Preview.Image", got.Image, want.Image)
	assertStr(t, "Preview.URL", got.URL, want.URL)
	assertStr(t, "Preview.SiteName", got.SiteName, want.SiteName)
	assertStr(t, "Preview.Card", got.Card, want.Card)
}

func TestReportCompletePageHasFullPreviewAndNoWarnings(t *testing.T) {
	r := BuildReport(fetched(t, "full.html", "https://acme.example/rockets?ref=share"))
	assertCard(t, r.Preview, Card{
		Title:       ptr("Acme Rockets"),
		Description: ptr("Reusable rockets for small teams."),
		Image:       ptr("https://acme.example/img/og-rockets.png"),
		URL:         ptr("https://acme.example/rockets"),
		SiteName:    ptr("Acme"),
		Card:        ptr("summary_large_image"),
	})
	assertWarnings(t, r.Warnings, []string{})
	assertStr(t, "Title", r.Title, ptr("Acme Rockets – Launch faster"))
}

func TestReportResolvesRelativeURLsAgainstBaseAndFinalURL(t *testing.T) {
	r := BuildReport(fetched(t, "relative.html", "https://site.example/2026/hello"))
	assertStr(t, "Canonical", r.Canonical, ptr("https://site.example/blog/posts/hello?ref=nav"))
	assertStr(t, "Preview.Image", r.Preview.Image, ptr("https://site.example/img/cover.jpg"))
	assertStr(t, "Preview.URL", r.Preview.URL, ptr("https://site.example/blog/posts/hello?ref=nav"))
	assertWarnings(t, r.Warnings, []string{
		"The title is 83 characters. Search results usually cut titles after about 60.",
		"The meta description is 172 characters. Search results usually cut it after about 160.",
		"No og:description. Facebook, LinkedIn and Slack fall back to the meta description.",
		"og:image is a relative URL (../img/cover.jpg). Crawlers expect an absolute URL.",
		"No og:url. Shares of this page may be counted under different URLs.",
		"No twitter:card. X needs it to show a card for the link.",
		"The page is encoded as windows-1252. v1 reads text as UTF-8, so accented or non-Latin characters may be wrong.",
	})
}

func TestReportAbsoluteBaseAndCharacterCounts(t *testing.T) {
	// 61 characters, but 63 bytes: the limit counts characters.
	title := strings.Repeat("é", 2) + strings.Repeat("a", 59)
	r := BuildReport(htmlDoc(`<base href="https://cdn.example/x/"><title>` + title + `</title><meta property=og:image content=i.png>`))
	assertStr(t, "Preview.Image", r.Preview.Image, ptr("https://cdn.example/x/i.png"))
	if r.Warnings[0] != "The title is 61 characters. Search results usually cut titles after about 60." {
		t.Errorf("Warnings[0] = %q", r.Warnings[0])
	}
	at60 := BuildReport(htmlDoc("<title>" + strings.Repeat("é", 60) + "</title>"))
	if strings.HasPrefix(at60.Warnings[0], "The title is") {
		t.Errorf("a 60-character title warned: %q", at60.Warnings[0])
	}
}

func TestReportLocalFileKeepsRelativeURLsAsWritten(t *testing.T) {
	b, err := os.ReadFile("fixtures/relative.html")
	if err != nil {
		t.Fatal(err)
	}
	r := BuildReport(Document{Source: "relative.html", HTML: string(b)})
	assertStr(t, "Canonical", r.Canonical, ptr("posts/hello?ref=nav"))
	assertStr(t, "Preview.Image", r.Preview.Image, ptr("../img/cover.jpg"))
}

func TestReportBarePageWarnsAboutEveryMissingTag(t *testing.T) {
	r := BuildReport(fetched(t, "bare.html", "https://site.example/bare"))
	assertCard(t, r.Preview, Card{URL: ptr("https://site.example/bare")})
	if len(r.Warnings) != 8 {
		t.Fatalf("got %d warnings, want 8: %q", len(r.Warnings), r.Warnings)
	}
	if r.Warnings[0] != "No <title>. Search results and browser tabs fall back to the URL." {
		t.Errorf("Warnings[0] = %q", r.Warnings[0])
	}
	if r.Warnings[7] != "No twitter:card. X needs it to show a card for the link." {
		t.Errorf("Warnings[7] = %q", r.Warnings[7])
	}
}

func TestReportPreviewFallsBackFromOpenGraphToTwitterToHTML(t *testing.T) {
	tw := BuildReport(htmlDoc("<title>Plain</title><meta name=twitter:title content=Tweet><meta name=twitter:image content=https://x.example/t.png>"))
	assertStr(t, "twitter title", tw.Preview.Title, ptr("Tweet"))
	assertStr(t, "twitter image", tw.Preview.Image, ptr("https://x.example/t.png"))
	plain := BuildReport(htmlDoc("<title>Plain</title><meta name=description content=Desc>"))
	assertStr(t, "plain title", plain.Preview.Title, ptr("Plain"))
	assertStr(t, "plain description", plain.Preview.Description, ptr("Desc"))
	urlForm := BuildReport(htmlDoc("<meta property=og:image:url content=https://x.example/u.png>"))
	assertStr(t, "og:image:url", urlForm.Preview.Image, ptr("https://x.example/u.png"))
	emptyOG := BuildReport(htmlDoc("<title>Plain</title><meta property=og:title content=''>"))
	assertStr(t, "empty og:title", emptyOG.Preview.Title, ptr("Plain"))
}

func TestReportHTTPCharsetWinsOverMetaCharset(t *testing.T) {
	doc := fetched(t, "full.html", "https://acme.example/rockets")
	doc.ContentType = ptr("text/html; charset=ISO-8859-1")
	assertWarnings(t, BuildReport(doc).Warnings, []string{
		"The page is encoded as iso-8859-1. v1 reads text as UTF-8, so accented or non-Latin characters may be wrong.",
	})
}

func TestReportRedirectFromHTTPSToHTTPIsAWarning(t *testing.T) {
	doc := fetched(t, "full.html", "http://acme.example/rockets")
	doc.Redirects = []Hop{{"https://acme.example/r", 301}}
	assertWarnings(t, BuildReport(doc).Warnings, []string{
		"A redirect goes from https:// to http://. Some apps refuse to show a card for it.",
	})
	safe := fetched(t, "full.html", "https://acme.example/rockets")
	safe.Redirects = []Hop{{"http://acme.example/r", 301}}
	assertWarnings(t, BuildReport(safe).Warnings, []string{})
}

func TestRenderJSONHasTheDocumentedShape(t *testing.T) {
	out := RenderJSON(BuildReport(fetched(t, "full.html", "https://acme.example/rockets")))
	if !strings.HasSuffix(out, "}\n") {
		t.Errorf("JSON does not end in }\\n: %q", out[len(out)-10:])
	}
	var root struct {
		FinalURL  string `json:"final_url"`
		Status    int    `json:"status"`
		Preview   Card   `json:"preview"`
		OpenGraph []Tag  `json:"open_graph"`
	}
	if err := json.Unmarshal([]byte(out), &root); err != nil {
		t.Fatal(err)
	}
	if root.FinalURL != "https://acme.example/rockets" || root.Status != 200 ||
		deref(root.Preview.Card) != `"summary_large_image"` || root.OpenGraph[0].Property != "og:type" {
		t.Errorf("unexpected JSON: %s", out)
	}
	var keys map[string]json.RawMessage
	json.Unmarshal([]byte(out), &keys)
	for _, k := range []string{"source", "final_url", "status", "redirects", "content_type", "title", "description",
		"canonical", "open_graph", "twitter", "preview", "warnings"} {
		if _, ok := keys[k]; !ok {
			t.Errorf("JSON has no %q key", k)
		}
	}
	file := RenderJSON(BuildReport(htmlDoc("<title>x</title>")))
	for _, want := range []string{`"final_url": null`, `"redirects": []`, `"open_graph": []`, `"twitter": []`, `"warnings": [`} {
		if !strings.Contains(file, want) {
			t.Errorf("file JSON lacks %s:\n%s", want, file)
		}
	}
	bare := RenderJSON(BuildReport(htmlDoc("")))
	if !strings.Contains(bare, `"No <title>. Search`) {
		t.Errorf("JSON escapes HTML in warnings:\n%s", bare)
	}
}

func TestRenderJSONErrorNamesSourceAndReason(t *testing.T) {
	var root failure
	if err := json.Unmarshal([]byte(RenderJSONError("https://a.example/", "HTTP 404 from https://a.example/")), &root); err != nil {
		t.Fatal(err)
	}
	if root != (failure{"https://a.example/", "HTTP 404 from https://a.example/"}) {
		t.Errorf("RenderJSONError = %+v", root)
	}
}

func TestRenderTextListsEverySection(t *testing.T) {
	text := RenderText(BuildReport(fetched(t, "full.html", "https://acme.example/rockets")))
	if !strings.HasPrefix(text, "Link preview for https://acme.example/rockets\n\nFetched\n") {
		t.Errorf("text starts wrong:\n%s", text)
	}
	for _, want := range []string{
		"\n  Final URL     https://acme.example/rockets\n  Status        200\n  Redirects     none\n  Content type  text/html\n",
		"\nOpen Graph (9)\n  og:type          website\n",
		"\nTwitter card (4)\n  twitter:card   summary_large_image\n",
		"\nShare preview\n  Title         Acme Rockets\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if !strings.HasSuffix(text, "\nWarnings: none\n") {
		t.Errorf("text ends wrong:\n%s", text)
	}
	bare := RenderText(BuildReport(htmlDoc("")))
	if strings.Contains(bare, "Fetched") || !strings.Contains(bare, "\nOpen Graph: none\n") ||
		!strings.Contains(bare, "\nWarnings (8)\n  - No <title>.") {
		t.Errorf("bare text:\n%s", bare)
	}
}

func TestRenderTextMatchesTheREADMEExample(t *testing.T) {
	b, err := os.ReadFile("fixtures/full.html")
	if err != nil {
		t.Fatal(err)
	}
	got := RenderText(BuildReport(Document{Source: "fixtures/full.html", HTML: string(b)}))
	want := `Link preview for fixtures/full.html

Page
  Title         Acme Rockets – Launch faster
  Description   Acme builds reusable rockets for small teams. Book a launch in minutes.
  Canonical     https://acme.example/rockets

Open Graph (9)
  og:type          website
  og:site_name     Acme
  og:title         Acme Rockets
  og:description   Reusable rockets for small teams.
  og:url           https://acme.example/rockets
  og:image         https://acme.example/img/og-rockets.png
  og:image:width   1200
  og:image:height  630
  og:image:alt     A rocket lifting off at dawn

Twitter card (4)
  twitter:card   summary_large_image
  twitter:site   @acme
  twitter:title  Acme Rockets on X
  twitter:image  https://acme.example/img/x-rockets.png

Share preview
  Title         Acme Rockets
  Description   Reusable rockets for small teams.
  Image         https://acme.example/img/og-rockets.png
  URL           https://acme.example/rockets
  Site name     Acme
  Card type     summary_large_image

Warnings: none
`
	if got != want {
		t.Errorf("RenderText =\n%s\nwant\n%s", got, want)
	}
}
