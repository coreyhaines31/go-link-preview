package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// The tests run this test binary as the command: with runMainEnv set, TestMain runs main
// instead of the tests, so each case exercises the real entry point, exit codes and streams.
const runMainEnv = "LINK_PREVIEW_RUN_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runMainEnv) == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

type result struct {
	code     int
	out, err string
}

// linkPreview runs the command with args from the repository root, so fixture paths read as
// they do in the README.
func linkPreview(t *testing.T, stdout *os.File, args ...string) result {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = "../.."
	// Under -race, each child would otherwise sleep a second before exiting.
	cmd.Env = append(os.Environ(), runMainEnv+"=1", "GORACE=atexit_sleep_ms=0")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if stdout != nil {
		cmd.Stdout = stdout
	}
	err = cmd.Run()
	var exit *exec.ExitError
	code := 0
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return result{code, out.String(), errOut.String()}
}

// newSite serves fixtures/full.html at /page on a random 127.0.0.1 port, behind a redirect at
// /old, with a 404 at /missing and JSON at /data.json.
func newSite(t *testing.T) string {
	t.Helper()
	page, err := os.ReadFile("../../fixtures/full.html")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	})
	mux.HandleFunc("GET /old", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/page", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /data.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, "{}")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestCommandReportsALocalFile(t *testing.T) {
	r := linkPreview(t, nil, "fixtures/full.html")
	if r.code != 0 || r.err != "" {
		t.Fatalf("exit %d, stderr %q", r.code, r.err)
	}
	if !strings.HasPrefix(r.out, "Link preview for fixtures/full.html\n\nPage\n  Title         Acme Rockets – Launch faster\n") ||
		!strings.HasSuffix(r.out, "\nWarnings: none\n") {
		t.Errorf("stdout:\n%s", r.out)
	}
}

func TestCommandFetchesAPageOverLoopbackHTTP(t *testing.T) {
	base := newSite(t)
	r := linkPreview(t, nil, base+"/old")
	if r.code != 0 || r.err != "" {
		t.Fatalf("exit %d, stderr %q", r.code, r.err)
	}
	if !strings.Contains(r.out, "\nFetched\n  Final URL     "+base+"/page\n  Status        200\n  Redirects     1\n                1. 301 "+base+"/old\n") {
		t.Errorf("stdout:\n%s", r.out)
	}

	j := linkPreview(t, nil, "--json", base+"/page")
	var report struct {
		FinalURL string   `json:"final_url"`
		Warnings []string `json:"warnings"`
		Preview  struct {
			Card string `json:"card"`
		} `json:"preview"`
	}
	if err := json.Unmarshal([]byte(j.out), &report); err != nil {
		t.Fatalf("exit %d, bad JSON %q: %v", j.code, j.out, err)
	}
	if j.code != 0 || report.FinalURL != base+"/page" || report.Preview.Card != "summary_large_image" || report.Warnings == nil {
		t.Errorf("exit %d, report %+v", j.code, report)
	}
}

func TestCommandExitCodes(t *testing.T) {
	base := newSite(t)
	cases := []struct {
		args       []string
		code       int
		out, err   string // prefixes
		errContain string
	}{
		{[]string{"fixtures/missing.html"}, 1, "", "link-preview: cannot read file fixtures/missing.html: ", ""},
		{[]string{base + "/missing"}, 1, "", "link-preview: HTTP 404 from " + base + "/missing\n", ""},
		{[]string{"--json", base + "/data.json"}, 1, "{\n  \"source\": \"" + base + "/data.json\",\n  \"error\": ", "", ""},
		{[]string{}, 2, "", "link-preview: missing URL|FILE\n", "Usage:"},
		{[]string{"--nope", "fixtures/full.html"}, 2, "", "link-preview: unknown flag --nope\n", "Usage:"},
		{[]string{"a.html", "b.html"}, 2, "", "link-preview: unexpected argument b.html\n", "Usage:"},
		{[]string{"--version"}, 0, "link-preview 0.1.0\n", "", ""},
	}
	for _, c := range cases {
		r := linkPreview(t, nil, c.args...)
		if r.code != c.code || !strings.HasPrefix(r.out, c.out) || (c.out == "" && r.out != "") ||
			!strings.HasPrefix(r.err, c.err) || !strings.Contains(r.err, c.errContain) {
			t.Errorf("link-preview %q = exit %d\nstdout %q\nstderr %q", c.args, r.code, r.out, r.err)
		}
	}
}

func TestCommandClosedStdoutExits1Quietly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGPIPE is a Unix signal")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	defer w.Close()
	res := linkPreview(t, w, "fixtures/full.html")
	if res.code != 1 || res.err != "" {
		t.Errorf("exit %d, stderr %q", res.code, res.err)
	}
}
