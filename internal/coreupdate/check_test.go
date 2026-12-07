package coreupdate

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckSelectsPublishedPlatformRelease(t *testing.T) {
	makeRelease := func(version string, draft, prerelease, compatible bool) map[string]any {
		platform := "linux_amd64"
		if !compatible {
			platform = "linux_arm64"
		}
		return map[string]any{
			"tag_name": "v" + version, "draft": draft, "prerelease": prerelease,
			"assets": []map[string]string{
				{"name": "checksums.txt", "state": "uploaded"},
				{"name": fmt.Sprintf("facet_%s_%s.tar.gz", version, platform), "state": "uploaded"},
			},
		}
	}
	releases := []map[string]any{
		makeRelease("0.3.0-rc.2", false, true, true),
		makeRelease("0.4.0", true, false, true),
		makeRelease("0.1.0", false, false, true),
		makeRelease("0.3.0-rc.11", false, true, true),
		makeRelease("0.3.0", false, false, false),
		makeRelease("0.2.0", false, false, true),
	}
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(releases)
	}))
	defer httpServer.Close()
	for _, tc := range []struct{ running, want string }{
		{"0.1.0+build", "0.2.0"},
		{"0.3.0-rc.1", "0.3.0-rc.11"},
		{"0.4.0", ""},
	} {
		got, err := check(t.Context(), httpServer.Client(), httpServer.URL, tc.running, "linux", "amd64")
		if err != nil || got != tc.want {
			t.Errorf("%s: check = %q, %v; want %q", tc.running, got, err, tc.want)
		}
	}
}

func TestClaimCheckRateLimitsConcurrentAttempts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache", "check")
	var claimed atomic.Int32
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() {
			due, err := ClaimCheck(t.Context(), path, time.Hour)
			if err != nil {
				t.Error(err)
			}
			if due {
				claimed.Add(1)
			}
		})
	}
	workers.Wait()
	if got := claimed.Load(); got != 1 {
		t.Fatalf("%d processes claimed the interval, want 1", got)
	}
	stale := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}
	if due, err := ClaimCheck(t.Context(), path, time.Hour); err != nil || !due {
		t.Fatalf("expired check: due=%t, err=%v", due, err)
	}
}
