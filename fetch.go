package linkpreview

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

// Hop is one redirect that was followed: the URL that answered and its status code.
type Hop struct {
	URL    string `json:"url"`
	Status int    `json:"status"`
}

// Document is HTML and where it came from. The URL-only fields are nil for a local file.
type Document struct {
	Source      string
	FinalURL    *string
	Status      *int
	Redirects   []Hop
	ContentType *string
	HTML        string
}

// ReadError means the page could not be read: a network or file error, a status outside 200 to
// 299, too many redirects, or a response that is not HTML.
type ReadError struct {
	Message string
}

func (e *ReadError) Error() string { return e.Message }

func readErrorf(format string, args ...any) error {
	return &ReadError{Message: fmt.Sprintf(format, args...)}
}

const (
	// MaxRedirects is how many redirects Fetch follows before it gives up.
	MaxRedirects = 10
	// MaxPageBytes is the largest page Fetch reads. Larger pages are refused rather than cut, so
	// the report never describes half a page.
	MaxPageBytes = 5 * 1024 * 1024
	// UserAgent is sent with every request.
	UserAgent = "go-link-preview/0.1 (+https://github.com/coreyhaines31/go-link-preview)"
	// RequestTimeout bounds each request, including reading its body.
	RequestTimeout = 60 * time.Second
)

// client sends one GET per hop. It follows no redirects itself, reads no proxy settings from the
// environment, asks for no compression and speaks HTTP/1.1 only, so the only traffic is to the
// page being read.
var client = &http.Client{
	Timeout: RequestTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
	Transport: &http.Transport{
		Proxy:               nil,
		DialContext:         (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: 30 * time.Second,
		DisableCompression:  true,
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     10 * time.Second,
	},
}

// isURL reports whether source names a URL rather than a file.
func isURL(source string) bool {
	lower := asciiLower(source)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// ReadSource loads the HTML for source: it fetches it if it is an http:// or https:// URL and
// otherwise reads it as a file path. A file:// prefix is accepted for files. Nothing on the page
// is run: the body is only read.
func ReadSource(source string) (Document, error) {
	if isURL(source) {
		return Fetch(source)
	}
	path := source
	if strings.HasPrefix(source, "file://") {
		path = source[len("file://"):]
	}
	b, err := os.ReadFile(path)
	if err != nil {
		hint := ""
		if looksLikeDomain(source) {
			hint = " (to fetch a URL, start it with http:// or https://)"
		}
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return Document{}, readErrorf("cannot read file %s: %v%s", path, err, hint)
	}
	return Document{Source: source, HTML: strings.ToValidUTF8(string(b), "�")}, nil
}

// looksLikeDomain reports whether a source that is not a file looks like a URL without its
// scheme, such as "example.com/pricing": its first path segment has a dot and it does not name
// an HTML file.
func looksLikeDomain(source string) bool {
	lower := asciiLower(source)
	first, _, _ := strings.Cut(lower, "/")
	htmlFile := strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm") || strings.HasSuffix(lower, ".xhtml")
	return !strings.Contains(lower, "://") && !htmlFile && strings.Contains(first, ".") && !strings.HasPrefix(first, ".")
}

// response is what one GET answered.
type response struct {
	status int
	header http.Header
	body   []byte
}

// Fetch gets rawURL, following up to MaxRedirects redirects, and returns the final page.
func Fetch(rawURL string) (Document, error) {
	current := rawURL
	redirects := []Hop{}
	for {
		resp, err := get(current)
		if err != nil {
			return Document{}, err
		}
		if isRedirect(resp.status) {
			locations := resp.header.Values("Location")
			if len(locations) == 0 {
				return Document{}, readErrorf("HTTP %d redirect from %s has no Location header", resp.status, current)
			}
			if len(redirects) >= MaxRedirects {
				return Document{}, readErrorf("more than %d redirects, starting at %s", MaxRedirects, rawURL)
			}
			next, err := resolveURL(current, strings.TrimSpace(locations[0]))
			if err != nil {
				return Document{}, readErrorf("redirect from %s to an invalid URL: %s", current, CleanText(locations[0]))
			}
			if next == current || slices.ContainsFunc(redirects, func(h Hop) bool { return h.URL == next }) {
				return Document{}, readErrorf("redirect loop at %s", next)
			}
			redirects = append(redirects, Hop{URL: current, Status: resp.status})
			current = next
			continue
		}
		if resp.status < 200 || resp.status > 299 {
			return Document{}, readErrorf("HTTP %d from %s", resp.status, current)
		}
		var contentType *string
		if values := resp.header.Values("Content-Type"); len(values) > 0 {
			ct := CleanText(values[0])
			if !isHTMLType(ct) {
				return Document{}, readErrorf("%s is not an HTML page (Content-Type: %s)", current, ct)
			}
			contentType = &ct
		}
		status := resp.status
		return Document{
			Source:      rawURL,
			FinalURL:    &current,
			Status:      &status,
			Redirects:   redirects,
			ContentType: contentType,
			HTML:        strings.ToValidUTF8(string(resp.body), "�"),
		}, nil
	}
}

// get sends one GET request, without following redirects, and reads the whole body.
func get(rawURL string) (response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return response{}, readErrorf("cannot fetch %s: invalid URL (%v)", rawURL, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return response{}, readErrorf("cannot fetch %s: invalid URL (unsupported scheme %q)", rawURL, u.Scheme)
	}
	if u.Host == "" {
		return response{}, readErrorf("cannot fetch %s: invalid URL (no host)", rawURL)
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return response{}, readErrorf("could not build a request for %s", rawURL)
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")
	resp, err := client.Do(req)
	if err != nil {
		return response{}, readErrorf("cannot fetch %s: %s", rawURL, describe(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxPageBytes+1))
	if err != nil {
		return response{}, readErrorf("cannot fetch %s: %s", rawURL, describe(err))
	}
	if len(body) > MaxPageBytes {
		return response{}, readErrorf("cannot fetch %s: the page is larger than %d bytes", rawURL, MaxPageBytes)
	}
	return response{status: resp.StatusCode, header: resp.Header, body: body}, nil
}

func isRedirect(status int) bool {
	switch status {
	case 301, 302, 303, 307, 308:
		return true
	}
	return false
}

// isHTMLType reports whether a Content-Type names HTML or XHTML. Some servers send a page as
// text/plain, but a preview crawler would not read it either.
func isHTMLType(contentType string) bool {
	media, _, _ := strings.Cut(contentType, ";")
	media = asciiLower(strings.TrimSpace(media))
	return media == "text/html" || media == "application/xhtml+xml" || media == ""
}

// describe says in a few words why a request failed.
func describe(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var (
		dnsErr  *net.DNSError
		opErr   *net.OpError
		netErr  net.Error
		certErr *tls.CertificateVerificationError
		hostErr x509.HostnameError
		authErr x509.UnknownAuthorityError
		recErr  tls.RecordHeaderError
		alert   tls.AlertError
	)
	detail := err.Error()
	switch {
	case errors.As(err, &dnsErr):
		return fmt.Sprintf("could not resolve %s (%s)", dnsErr.Name, dnsErr.Err)
	case errors.As(err, &certErr), errors.As(err, &hostErr), errors.As(err, &authErr),
		errors.As(err, &recErr), errors.As(err, &alert),
		strings.Contains(detail, "tls: "), strings.Contains(detail, "x509: "):
		return fmt.Sprintf("TLS failed (%s)", detail)
	case errors.As(err, &netErr) && netErr.Timeout():
		return fmt.Sprintf("timed out (no answer within %s)", RequestTimeout)
	case errors.As(err, &opErr) && opErr.Op == "dial":
		return fmt.Sprintf("could not connect (%v)", opErr.Err)
	}
	return fmt.Sprintf("the connection failed (%s)", detail)
}

// resolveURL resolves ref against the absolute URL base the way a browser would and returns
// the absolute result. A relative base is an error, as in browsers.
func resolveURL(base, ref string) (string, error) {
	b, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	if !b.IsAbs() {
		return "", fmt.Errorf("base URL %q is not absolute", base)
	}
	r, err := url.Parse(ref)
	if err != nil {
		return "", err
	}
	u := b.ResolveReference(r)
	if u.Scheme == "http" || u.Scheme == "https" {
		u.Host = asciiLower(u.Host)
		if u.Path == "" && u.Opaque == "" {
			u.Path = "/"
		}
	}
	return u.String(), nil
}
