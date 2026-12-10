package facet

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"time"
)

var ErrPluginHTTPRequiresChecksum = errors.New("plugin: an https:// source requires --sha256")

// ErrPluginPlainHTTPRefused means the source used http:// rather than
// https://. A checksum makes the download's integrity checkable but says
// nothing about who could read or replace it in flight before the check
// runs, which is exactly what TLS is for.
var ErrPluginPlainHTTPRefused = errors.New("plugin: only https:// sources are accepted")

// LoadOptions carries what a source needs beyond the source string itself.
type LoadOptions struct {
	// AssetSuffix selects a platform-specific GitHub release asset for native products.
	AssetSuffix string

	SHA256 string
	// HTTPClient is used for an https:// source. Nil means http.DefaultClient.
	HTTPClient *http.Client
	// GitHub carries what a github: source needs to reach an API standing in
	// for GitHub's — nil means the real one.
	GitHub *GitHubSource
}

// LoadPackage resolves src to a staged, unverified directory under work
// (which must exist and be empty) and reports whether the staged package's
// own checksum equals what was expected (for a source where one applies).
func LoadPackage(src string, work string, opts LoadOptions) (packageSHA256 string, err error) {
	switch {
	case strings.HasPrefix(src, "github:"):
		return loadFromGitHub(src, work, opts)
	case strings.HasPrefix(src, "https://"):
		return loadFromHTTPS(src, work, opts)
	case strings.HasPrefix(src, "http://"):
		return "", ErrPluginPlainHTTPRefused
	default:
		return loadFromLocal(src, work)
	}
}

func loadFromLocal(src, work string) (string, error) {
	info, err := os.Stat(src)
	if err != nil {
		return "", fmt.Errorf("plugin: %s: %w", src, err)
	}
	if info.IsDir() {
		return "", stageFromFolder(src, work)
	}
	return stageFromZipFile(src, work)
}

// stageFromFolder stages a plugin folder through a handle anchored at dir:
// every entry is opened relative to it, so an entry swapped for a link after
// the walk still cannot be read from outside the folder.
func stageFromFolder(dir, work string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var entries []sourceEntry
	err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		entries = append(entries, sourceEntry{
			name: rel,
			mode: info.Mode(),
			open: func() (io.ReadCloser, error) {
				f, err := readAnchoredRegular(root, rel)
				if err != nil {
					return nil, err
				}
				return io.NopCloser(bytes.NewReader(f.content)), nil
			},
		})
		return nil
	})
	if err != nil {
		return err
	}
	flattened, err := flattenSingleTopFolder(entries)
	if err != nil {
		return err
	}
	return stagePackage(flattened, work)
}

// stageFromZipFile stages a zip already on local disk, and returns the
// package's own SHA256 — needed so an https:// or github: caller can compare
// it against what was expected before anything from it is trusted further.
func stageFromZipFile(zipPath, work string) (string, error) {
	sum, err := fileSHA256(zipPath)
	if err != nil {
		return "", err
	}
	if err := stageZipEntries(zipPath, work); err != nil {
		return "", err
	}
	return sum, nil
}

func stageZipEntries(zipPath, work string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("plugin: %s is not a zip: %w", zipPath, err)
	}
	defer r.Close()

	entries := make([]sourceEntry, 0, len(r.File))
	for _, f := range r.File {
		f := f
		if f.FileInfo().IsDir() {
			continue
		}
		// Refuse an escaping name where the archive is read, before the
		// name flows anywhere else; stagePackage checks again at write time.
		if err := checkEntryPath(f.Name); err != nil {
			return err
		}
		entries = append(entries, sourceEntry{
			name: f.Name,
			mode: f.Mode(),
			open: func() (io.ReadCloser, error) { return f.Open() },
		})
	}
	flattened, err := flattenSingleTopFolder(entries)
	if err != nil {
		return err
	}
	return stagePackage(flattened, work)
}

func loadFromHTTPS(src, work string, opts LoadOptions) (string, error) {
	if opts.SHA256 == "" {
		return "", ErrPluginHTTPRequiresChecksum
	}
	tmp, err := os.CreateTemp("", "facet-plugin-dl-*")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	client := boundedClient(opts.HTTPClient)
	if err := downloadTo(client, src, tmp); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}

	sum, err := fileSHA256(tmpPath)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(sum, opts.SHA256) {
		return "", fmt.Errorf("%w: downloaded %s, expected %s", ErrPluginChecksumMismatch, sum, opts.SHA256)
	}
	if err := stageZipEntries(tmpPath, work); err != nil {
		return "", err
	}
	return sum, nil
}

// ErrPluginDownloadTooLarge means a source sent, or announced, more bytes
// than any package may have. The download stops there, before anything is
// checked or unpacked.
var ErrPluginDownloadTooLarge = errors.New("plugin: download exceeds the size limit")

// pluginDownloadMaxBytes bounds one downloaded package. A package unpacks to
// at most pluginPkgMaxTotalBytes, and a zip is never meaningfully larger than
// its contents. A variable so a test can lower it.
var pluginDownloadMaxBytes int64 = pluginPkgMaxTotalBytes

// pluginDownloadTimeout bounds one whole request — connect, headers and body —
// for a client that sets no deadline of its own.
var pluginDownloadTimeout = 10 * time.Minute

// pluginMetadataMaxBytes bounds a checksums.txt.
const pluginMetadataMaxBytes = 1 << 20

// boundedClient is client with an overall deadline when it has none, so a
// source that answers slowly or never stops sending cannot hold the install
// open forever.
func boundedClient(client *http.Client) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	if client.Timeout > 0 {
		return client
	}
	bounded := *client
	bounded.Timeout = pluginDownloadTimeout
	return &bounded
}

func downloadTo(client *http.Client, url string, dst io.Writer) error {
	resp, err := boundedClient(client).Get(url)
	if err != nil {
		return fmt.Errorf("plugin: fetching %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("plugin: fetching %s: server answered %s", url, resp.Status)
	}
	if resp.ContentLength > pluginDownloadMaxBytes {
		return fmt.Errorf("%w: %s announces %d bytes, the limit is %d", ErrPluginDownloadTooLarge, url, resp.ContentLength, pluginDownloadMaxBytes)
	}
	n, err := io.Copy(dst, io.LimitReader(resp.Body, pluginDownloadMaxBytes+1))
	if err != nil {
		return err
	}
	if n > pluginDownloadMaxBytes {
		return fmt.Errorf("%w: %s sent more than %d bytes", ErrPluginDownloadTooLarge, url, pluginDownloadMaxBytes)
	}
	return nil
}
