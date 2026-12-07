// @facet: delivery/distribution/core-updates
// @facet-role: related
package coreupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"

	"golang.org/x/mod/semver"
)

const Repository = "facet-framework/core"
const ReleasePage = "https://github.com/" + Repository + "/releases/tag/"
const apiURL = "https://api.github.com/repos/" + Repository + "/releases?per_page=100"
const metadataLimit = 8 << 20

type githubRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name  string `json:"name"`
		State string `json:"state"`
	} `json:"assets"`
}

// Check returns the highest eligible Core release with assets for this machine.
func Check(ctx context.Context, running string) (string, error) {
	return check(ctx, http.DefaultClient, apiURL, running, runtime.GOOS, runtime.GOARCH)
}

func check(ctx context.Context, client *http.Client, endpoint, running, goos, goarch string) (string, error) {
	current := "v" + running
	if !fullVersion(current) {
		return "", fmt.Errorf("cannot compare Core version %q", running)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "facet-core")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub release listing returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, metadataLimit+1))
	if err != nil {
		return "", err
	}
	if len(data) > metadataLimit {
		return "", fmt.Errorf("GitHub release listing exceeds %d bytes", metadataLimit)
	}
	var releases []githubRelease
	if err := json.Unmarshal(data, &releases); err != nil {
		return "", fmt.Errorf("decode GitHub release listing: %w", err)
	}

	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	best := current
	for _, release := range releases {
		tag := release.Tag
		if release.Draft || !fullVersion(tag) || semver.Compare(tag, best) <= 0 {
			continue
		}
		pre := semver.Prerelease(tag)
		if pre != "" || release.Prerelease {
			if !strings.HasPrefix(semver.Prerelease(current), "-rc.") || !strings.HasPrefix(pre, "-rc.") {
				continue
			}
		}
		archive := "facet_" + tag[1:] + "_" + goos + "_" + goarch + ext
		if release.hasAsset(archive) && release.hasAsset("checksums.txt") {
			best = tag
		}
	}
	if best == current {
		return "", nil
	}
	return best[1:], nil
}

func fullVersion(tag string) bool {
	return semver.IsValid(tag) && semver.Canonical(tag) == strings.TrimSuffix(tag, semver.Build(tag))
}

func (r githubRelease) hasAsset(name string) bool {
	for _, asset := range r.Assets {
		if asset.Name == name && asset.State == "uploaded" {
			return true
		}
	}
	return false
}
