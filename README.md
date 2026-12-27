# go-link-preview

`link-preview` shows what a link will look like when someone shares it. Give it a URL or a local HTML file and it prints the page title, meta description, canonical URL, Open Graph tags and Twitter card tags. It also shows the share preview most apps will build from them and lists anything missing. It is one small Go binary with no dependencies outside the standard library, and it never runs the page's JavaScript.

This is the Go version of [blood-link-preview](https://github.com/coreyhaines31/blood-link-preview), with the same flags, output, JSON shape and exit codes. There is also a Rust version, [`rust-link-preview`](https://github.com/coreyhaines31/rust-link-preview).

## Build

You need Go 1.24 or newer. CI tests Go 1.24 through 1.27 on Linux.

```sh
git clone https://github.com/coreyhaines31/go-link-preview
cd go-link-preview
go test ./...
go build -o link-preview ./cmd/link-preview
```

`go build` writes a single binary, `./link-preview`. You can also install it into `$(go env GOPATH)/bin` with:

```sh
go install github.com/coreyhaines31/go-link-preview/cmd/link-preview@latest
```

### Dependencies

None. It uses only the Go standard library (`net/http`, `net/url`, `html`, `encoding/json`, `crypto/tls`), so `go.mod` has no `require` lines.

## Run

```sh
./link-preview https://example.com/pricing
./link-preview --json https://example.com/pricing
./link-preview path/to/page.html
./link-preview --help
./link-preview --version
```

Flags can go before or after the URL, and `--` ends the flags, for a file whose name starts with `-`.

For a local file the report has no "Fetched" section, and relative URLs stay as written unless the page has an absolute `<base href>`.

```text
$ ./link-preview fixtures/full.html
Link preview for fixtures/full.html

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
```

For a URL, a "Fetched" section comes first. It shows the final URL after redirects, the status code, each redirect hop with its status, and the `Content-Type`:

```text
$ ./link-preview https://example.com/old
Link preview for https://example.com/old

Fetched
  Final URL     https://example.com/new
  Status        200
  Redirects     1
                1. 301 https://example.com/old
  Content type  text/html; charset=utf-8

Page
  …
```

A source without `http://` or `https://` is read as a file. If it looks like a domain, the error says so:

```text
$ ./link-preview example.com
link-preview: cannot read file example.com: no such file or directory (to fetch a URL, start it with http:// or https://)
```

### What it reads

- **Title:** the first `<title>`. Titles inside inline SVG or MathML are tooltips and are skipped.
- **Description:** the first `<meta name="description">`.
- **Canonical URL:** the first `<link rel="canonical">`, made absolute against the final URL and any `<base href>`.
- **Open Graph:** every `<meta property="og:…">` in document order, duplicates included, so all `og:image` tags appear.
- **Twitter card:** every `<meta name="twitter:…">` (or `property="twitter:…"`), in order.
- **Share preview:** for each field, the Open Graph tag, then the Twitter tag, then the plain HTML value. For example, the title is `og:title`, else `twitter:title`, else `<title>`. Image and URL fields are made absolute. Each app has its own rules, so treat this as the most likely result, not a guarantee.
- **Warnings:** missing title, description, canonical, `og:title`, `og:description`, `og:image`, `og:url` or `twitter:card`; a relative `og:image`; a title over 60 characters or a description over 160; a redirect from `https://` to `http://`; a declared charset other than UTF-8.

Comments and the contents of `<script>`, `<style>`, `<template>`, `<textarea>` and similar elements are skipped. A tag that only exists after JavaScript runs is not found, which matches what most link-preview crawlers see. Entities such as `&amp;` are decoded, with the browser's rule for attributes, so `?a=1&region=us` in a URL stays as written. Whitespace is collapsed, and control characters become spaces so a page can't send escape codes to your terminal.

### JSON

`--json` prints the same report. Missing values are `null`, and lists are always present:

```json
{
  "source": "https://example.com/old",
  "final_url": "https://example.com/new",
  "status": 200,
  "redirects": [{ "url": "https://example.com/old", "status": 301 }],
  "content_type": "text/html; charset=utf-8",
  "title": "…",
  "description": "…",
  "canonical": "…",
  "open_graph": [{ "property": "og:title", "content": "…" }],
  "twitter": [{ "property": "twitter:card", "content": "summary_large_image" }],
  "preview": { "title": "…", "description": "…", "image": "…", "url": "…", "site_name": "…", "card": "…" },
  "warnings": ["…"]
}
```

When the page can't be read, `--json` prints `{ "source": "…", "error": "…" }` and the command still exits 1.

### Exit codes

| Code | Meaning |
|---|---|
| 0 | The page was read. Missing tags are warnings, not failures. `--help` and `--version` also exit 0. |
| 1 | The page could not be read: a network or TLS error, a status outside 200–299, a redirect loop, more than 10 redirects, a response that isn't HTML, a page over 5 MiB, or a file that can't be opened. Also 1 when standard output is closed, as in `link-preview URL \| head`. |
| 2 | Usage error, such as a missing argument, an extra argument or an unknown flag. |

### As a Go package

The root package, `linkpreview`, holds everything the command uses:

```go
import linkpreview "github.com/coreyhaines31/go-link-preview"

doc, err := linkpreview.ReadSource("https://example.com/pricing")
if err != nil {
	log.Fatal(err) // a *linkpreview.ReadError
}
report := linkpreview.BuildReport(doc)
fmt.Print(linkpreview.RenderText(report))
```

`Extract` reads metadata from an HTML string without any I/O, and `Run` is the whole command, taking arguments and output writers.

## Tests

`go test ./...` runs 45 tests. None of them use the public internet:

- The extractor and report tests read the HTML fixtures in [`fixtures/`](fixtures/), which cover a complete page, a page with no metadata, relative URLs with `<base href>`, and a page full of traps such as tags in comments, scripts, templates and SVG.
- The fetch and command tests start a small HTTP server inside the test on a random `127.0.0.1` port with `net/http/httptest`. It serves the fixture page, redirect chains, a redirect loop, a 404, a JSON response and a page over 5 MiB.
- The end-to-end tests in [`cmd/link-preview`](cmd/link-preview/) run the real command as a child process against those fixtures and that server, and check its output, streams and exit codes.

[CI](.github/workflows/ci.yml) checks formatting, then vets, tests with `-race` and builds on Go 1.24, 1.25, 1.26 and 1.27, and runs the binary on the fixtures.

## Limits of v1

- **No JavaScript.** Pages that add their tags in the browser, as some single-page apps do, show up without them.
- **UTF-8 only.** Pages in other encodings are read as UTF-8, invalid bytes become `�`, and the report warns about it.
- **GET over HTTP/1.1, one request per hop.** There are no cookies, no logins, no custom headers and no retries. Each request times out after 60 seconds. `<meta http-equiv="refresh">` redirects are not followed.
- **No proxy.** It ignores `HTTP_PROXY` and `HTTPS_PROXY` and connects to the page directly.
- **Reads, doesn't judge images.** It doesn't download `og:image` to check its size or whether it loads.
- **Local and private addresses are allowed**, along with plain `http://`, because you run this against pages you choose, including your own staging server. Don't expose it as a service that fetches URLs for other people.
- **No compression.** It doesn't ask servers for compressed responses, so pages download uncompressed, up to 5 MiB.

Unlike the Blood version, it fetches over IPv6 as well as IPv4.

There are no accounts, no hosted service, no analytics and no tracking: the only network request is the one to the page you name, sent with the user agent `go-link-preview/0.1`.

## Related

For marketing work beyond link previews, [Marketing Skills](https://marketing-skills.com) by Corey Haines is an open library of skills that AI agents load for SEO, copywriting, conversion and other marketing tasks. [Magister](https://magistermarketing.com/) is a marketing agent platform.

## Other Go primitives

Other small open-source tools in the same set of Go primitives:

- [go-analytics](https://github.com/coreyhaines31/go-analytics): a small self-hosted collector for pageviews and custom events
- [go-seo-crawler](https://github.com/coreyhaines31/go-seo-crawler): crawls a site and reports SEO problems
- [go-forms](https://github.com/coreyhaines31/go-forms): a single-binary endpoint that stores HTML form submissions
- [go-links](https://github.com/coreyhaines31/go-links): a short-link and UTM redirector with click reports
- [go-email-verifier](https://github.com/coreyhaines31/go-email-verifier): checks whether an email address can receive mail
- [go-sitemap](https://github.com/coreyhaines31/go-sitemap): checks sitemaps and robots.txt, and generates sitemaps
- [go-structured-data](https://github.com/coreyhaines31/go-structured-data): checks a page's JSON-LD structured data
- [go-og-image](https://github.com/coreyhaines31/go-og-image): writes 1200x630 Open Graph PNG images
- [go-uptime](https://github.com/coreyhaines31/go-uptime): checks a site's status, response time, and TLS certificate expiry
- [go-webhooks](https://github.com/coreyhaines31/go-webhooks): stores incoming webhooks and forwards them with retries
- [go-invoice](https://github.com/coreyhaines31/go-invoice): renders an invoice PDF from JSON
- [go-email-auth](https://github.com/coreyhaines31/go-email-auth): checks a domain's SPF, DMARC, and DKIM records
- [go-llms-txt](https://github.com/coreyhaines31/go-llms-txt): checks that a site's llms.txt exists and has the usual shape

## License

[MIT](LICENSE)
