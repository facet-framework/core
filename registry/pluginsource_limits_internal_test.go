package facet

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// lowerDownloadLimit makes the package size limit small enough to cross in a
// test, and restores it afterwards.
func lowerDownloadLimit(t *testing.T, limit int64) {
	t.Helper()
	old := pluginDownloadMaxBytes
	pluginDownloadMaxBytes = limit
	t.Cleanup(func() { pluginDownloadMaxBytes = old })
}

// A source that keeps sending is cut off at the limit, before any checksum or
// extraction runs, whether or not it announced a length.
func TestHTTPSDownloadStopsAtTheSizeLimit(t *testing.T) {
	lowerDownloadLimit(t, 1024)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := []byte(strings.Repeat("x", 512))
		for i := 0; i < 64; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()

	_, err := LoadPackage(srv.URL+"/pkg.facetplugin", t.TempDir(), LoadOptions{SHA256: strings.Repeat("f", 64), HTTPClient: srv.Client()})
	if !errors.Is(err, ErrPluginDownloadTooLarge) {
		t.Fatalf("an oversized download was not refused for its size: %v", err)
	}
}

// An announced length over the limit is refused before the body is read.
func TestHTTPSDownloadRefusesAnAnnouncedOversizedBody(t *testing.T) {
	lowerDownloadLimit(t, 1024)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(4096))
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(strings.Repeat("x", 4096)))
	}))
	defer srv.Close()

	_, err := LoadPackage(srv.URL+"/pkg.facetplugin", t.TempDir(), LoadOptions{SHA256: strings.Repeat("f", 64), HTTPClient: srv.Client()})
	if !errors.Is(err, ErrPluginDownloadTooLarge) || !strings.Contains(err.Error(), "announces") {
		t.Fatalf("an announced oversized body was not refused up front: %v", err)
	}
}

// The GitHub source downloads through the same limit.
func TestGitHubDownloadStopsAtTheSizeLimit(t *testing.T) {
	lowerDownloadLimit(t, 1024)
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases/tags/v1"):
			w.Write([]byte(`{"assets":[{"name":"p.facetplugin","browser_download_url":"` + srv.URL + `/dl/p.facetplugin"}]}`))
		case strings.HasSuffix(r.URL.Path, "/dl/p.facetplugin"):
			w.Write([]byte(strings.Repeat("x", 8192)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	_, err := LoadPackage("github:acme/p@v1", t.TempDir(), LoadOptions{
		GitHub: &GitHubSource{APIBase: srv.URL, DownloadBase: srv.URL, HTTPClient: srv.Client()},
	})
	if !errors.Is(err, ErrPluginDownloadTooLarge) {
		t.Fatalf("an oversized GitHub asset was not refused for its size: %v", err)
	}
}

// A client without its own deadline gets one; one that has a deadline keeps it.
func TestBoundedClientAlwaysHasADeadline(t *testing.T) {
	if boundedClient(nil).Timeout <= 0 {
		t.Fatal("the default client has no deadline")
	}
	if boundedClient(&http.Client{}).Timeout <= 0 {
		t.Fatal("a client without a deadline got none")
	}
	if got := boundedClient(&http.Client{Timeout: time.Second}).Timeout; got != time.Second {
		t.Fatalf("a client's own deadline was replaced: %v", got)
	}
	if http.DefaultClient.Timeout != 0 {
		t.Fatal("the shared default client was changed")
	}
}

// A checksums.txt over its limit is an error that says so, not a list cut
// short at the limit.
func TestGitHubChecksumsOverTheLimitIsAnError(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		line := strings.Repeat("a", 64) + "  other.facetplugin\n"
		for written := 0; written <= pluginMetadataMaxBytes; written += len(line) {
			if _, err := w.Write([]byte(line)); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	_, err := fetchChecksums(boundedClient(srv.Client()), srv.URL+"/checksums.txt")
	if !errors.Is(err, ErrPluginDownloadTooLarge) || !strings.Contains(err.Error(), "checksums.txt") {
		t.Fatalf("an oversized checksums.txt was not refused for its size: %v", err)
	}
}
