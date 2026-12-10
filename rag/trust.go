package rag

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// The key named by embedding.api_key_env is sent only to an origin the user
// trusts. The endpoint usually comes from .facetrc.yaml, which any contributor
// can change; without this rule a commit could pick both an ambient secret and
// an endpoint that collects it.
//
// @facet: navigation/retrieval/embedding-configuration
// @facet-role: related

// TrustedOriginsEnv lists further trusted origins, separated by commas.
const TrustedOriginsEnv = "FACET_RAG_TRUSTED_ORIGINS"

// TrustedOriginsPath is the user's file of trusted origins. It lives in the
// user's configuration directory, outside every repository, so a repository
// cannot trust an origin for itself.
func TrustedOriginsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "facet", "embedding-origins.json"), nil
}

type trustedOriginsFile struct {
	Trusted []string `json:"trusted"`
}

// Origin normalises a URL to scheme://host:port with the default port made
// explicit, so "https://example.com" and "https://example.com:443/v1" agree.
func Origin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" || u.Hostname() == "" {
		return "", fmt.Errorf("%q is not an http or https URL", raw)
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[scheme]
	}
	return scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port), nil
}

// Trusted reports whether the key may be sent to the origin of baseURL:
// an origin listed in FACET_RAG_TRUSTED_ORIGINS or the user's trusted-origins
// file. No origin is trusted by default, a hosted API or a loopback address
// included: the committed configuration also names the variable whose value is
// sent, so only the user may decide that a key leaves for a given origin.
func Trusted(baseURL string) (bool, error) {
	origin, err := Origin(baseURL)
	if err != nil {
		return false, err
	}
	listed := strings.Split(os.Getenv(TrustedOriginsEnv), ",")
	if path, err := TrustedOriginsPath(); err == nil {
		raw, err := os.ReadFile(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			return false, err
		default:
			var file trustedOriginsFile
			if err := json.Unmarshal(raw, &file); err != nil {
				return false, fmt.Errorf("%s: %w", path, err)
			}
			listed = append(listed, file.Trusted...)
		}
	}
	for _, entry := range listed {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		if o, err := Origin(entry); err == nil && o == origin {
			return true, nil
		}
	}
	return false, nil
}

// untrustedNotice is the warning for a key withheld from an untrusted origin.
func untrustedNotice(origin, keyEnv string) string {
	what := "the key in " + keyEnv + " is not sent to it"
	where := "the user file <config dir>/facet/embedding-origins.json"
	if path, err := TrustedOriginsPath(); err == nil {
		where = path
	}
	return fmt.Sprintf("warning: the embedding endpoint %s comes from %s and is not a trusted origin, so %s. "+
		"To trust it, add %s to %s (comma-separated) or to the \"trusted\" list in %s, or pass --embed-url",
		origin, ConfigHint, what, origin, TrustedOriginsEnv, where)
}

// sameOriginRedirects refuses a redirect to another origin, so a bearer token
// never follows a response to a host it was not meant for.
func sameOriginRedirects(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	from, err := Origin(via[0].URL.String())
	if err != nil {
		return err
	}
	to, err := Origin(req.URL.String())
	if err != nil {
		return err
	}
	if from != to {
		return fmt.Errorf("refusing a redirect from %s to %s", from, to)
	}
	return nil
}
