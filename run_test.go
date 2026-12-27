package linkpreview

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type runResult struct {
	code     int
	out, err string
}

func run(args ...string) runResult {
	var out, errOut bytes.Buffer
	code := Run(args, &out, &errOut)
	return runResult{code, out.String(), errOut.String()}
}

func TestRunReportShowsFinalURLAndEachRedirect(t *testing.T) {
	base := newSite(t).URL
	r := run(base + "/old")
	if r.code != 0 || r.err != "" {
		t.Fatalf("exit %d, stderr %q", r.code, r.err)
	}
	for _, want := range []string{
		"\n  Final URL     " + base + "/page\n  Status        200\n  Redirects     2\n",
		"\n                1. 301 " + base + "/old\n                2. 302 " + base + "/moved\n",
		"\n  Content type  text/html; charset=utf-8\n",
		"\n  Title         Acme Rockets – Launch faster\n",
	} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
	if !strings.HasPrefix(r.out, "Link preview for "+base+"/old\n") {
		t.Errorf("output starts wrong:\n%s", r.out)
	}
}

func TestRunJSONPrintsTheSameReport(t *testing.T) {
	base := newSite(t).URL
	// Flags may follow the source.
	r := run(base+"/page", "--json")
	if r.code != 0 || r.err != "" {
		t.Fatalf("exit %d, stderr %q", r.code, r.err)
	}
	var root Report
	if err := json.Unmarshal([]byte(r.out), &root); err != nil {
		t.Fatal(err)
	}
	assertStr(t, "final_url", root.FinalURL, ptr(base+"/page"))
	if root.Status == nil || *root.Status != 200 {
		t.Errorf("status = %v", root.Status)
	}
	assertStr(t, "preview.image", root.Preview.Image, ptr("https://acme.example/img/og-rockets.png"))
	if root.Twitter[0].Content != "summary_large_image" {
		t.Errorf("twitter[0] = %+v", root.Twitter[0])
	}
}

func TestRunUnreadablePageExits1WithTheReason(t *testing.T) {
	base := newSite(t).URL
	r := run(base + "/missing")
	if r.code != 1 || r.out != "" || r.err != "link-preview: HTTP 404 from "+base+"/missing\n" {
		t.Errorf("got %+v", r)
	}
	j := run("--json", base+"/data.json")
	var root failure
	if err := json.Unmarshal([]byte(j.out), &root); err != nil {
		t.Fatal(err)
	}
	if j.code != 1 || root.Source != base+"/data.json" ||
		!strings.HasSuffix(root.Error, "is not an HTML page (Content-Type: application/json)") {
		t.Errorf("got %+v", j)
	}
}

func TestRunLocalFileHasNoFetchedSection(t *testing.T) {
	r := run("fixtures/full.html")
	if r.code != 0 || !strings.HasPrefix(r.out, "Link preview for fixtures/full.html\n\nPage\n") ||
		!strings.HasSuffix(r.out, "\nWarnings: none\n") {
		t.Errorf("got %+v", r)
	}
}

func TestRunMissingFileExits1AndUsageErrorsExit2(t *testing.T) {
	r := run("fixtures/does-not-exist.html")
	if r.code != 1 || !strings.HasPrefix(r.err, "link-preview: cannot read file fixtures/does-not-exist.html: ") {
		t.Errorf("missing file: %+v", r)
	}
	for _, args := range [][]string{{}, {"--nope", "fixtures/full.html"}, {"a.html", "b.html"}, {"--"}} {
		r := run(args...)
		if r.code != 2 || r.out != "" || !strings.Contains(r.err, "Usage: link-preview [--json] URL|FILE") {
			t.Errorf("run(%q) = %+v, want exit 2 with usage", args, r)
		}
	}
	// After --, a leading dash is part of a file name.
	if r := run("--", "-nope.html"); r.code != 1 || !strings.Contains(r.err, "cannot read file -nope.html") {
		t.Errorf("after --: %+v", r)
	}
}

func TestRunHelpAndVersion(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		if r := run(flag); r.code != 0 || !strings.HasPrefix(r.out, "Usage: link-preview") || r.err != "" {
			t.Errorf("%s: %+v", flag, r)
		}
	}
	for _, flag := range []string{"-V", "--version"} {
		if r := run(flag); r.code != 0 || r.out != "link-preview 0.1.0\n" {
			t.Errorf("%s: %+v", flag, r)
		}
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestRunClosedStdoutExits1Quietly(t *testing.T) {
	var errOut bytes.Buffer
	if code := Run([]string{"fixtures/full.html"}, brokenWriter{}, &errOut); code != 1 || errOut.Len() != 0 {
		t.Errorf("exit %d, stderr %q", code, errOut.String())
	}
}
