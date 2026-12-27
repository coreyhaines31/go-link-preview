package linkpreview

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

// newSite starts a small fixture site on a random 127.0.0.1 port, for tests that fetch over
// real HTTP. Nothing here leaves the machine. It serves fixtures/full.html at /page, plus
// redirects and failure cases, and stops when the test ends.
func newSite(t *testing.T) *httptest.Server {
	t.Helper()
	page, err := os.ReadFile("fixtures/full.html")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	})
	// A relative redirect, then a relative path without a leading slash.
	mux.HandleFunc("GET /old", redirect(301, "/moved"))
	mux.HandleFunc("GET /moved", redirect(302, "page"))
	mux.HandleFunc("GET /loop", redirect(302, "/loop"))
	mux.HandleFunc("GET /missing", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(404)
		fmt.Fprint(w, "<title>Not found</title>")
	})
	mux.HandleFunc("GET /data.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"title": "not html"}`)
	})
	mux.HandleFunc("GET /no-location", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(302)
	})
	mux.HandleFunc("GET /hop/{n}", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.PathValue("n"))
		redirect(307, fmt.Sprintf("/hop/%d", n+1))(w, r)
	})
	// /countdown/n redirects n times, then serves the page.
	mux.HandleFunc("GET /countdown/{n}", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.PathValue("n"))
		if n <= 0 {
			http.Redirect(w, r, "/page", 303)
			return
		}
		redirect(308, fmt.Sprintf("/countdown/%d", n-1))(w, r)
	})
	mux.HandleFunc("GET /big", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Big</title>")
		w.Write([]byte(strings.Repeat(" ", MaxPageBytes)))
	})
	mux.HandleFunc("GET /headers", func(w http.ResponseWriter, r *http.Request) {
		// Echoes what the client sent, so tests can check the request.
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<title>%s</title><meta name=description content=%q>",
			r.Header.Get("User-Agent"), r.Header.Get("Accept-Encoding")+"|"+r.Proto)
	})
	mux.HandleFunc("GET /bare", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<p>No metadata here.</p>")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func redirect(status int, location string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", location)
		w.WriteHeader(status)
	}
}
