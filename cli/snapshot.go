package cli

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/facet-framework/core/corpus"
	"github.com/spf13/cobra"
)

// snapshotFormat names the envelope, not the corpus inside it. The corpus is
// whatever corpus.Build produces; the envelope only adds where it came from,
// so a consumer can refuse an envelope it does not understand without having
// to guess from the shape of the payload.
const snapshotFormat = "facet-snapshot/1"

// snapshotOrigin says where a frozen corpus came from and when.
type snapshotOrigin struct {
	GeneratedAt     string `json:"generatedAt"`
	Commit          string `json:"commit,omitempty"`
	Branch          string `json:"branch,omitempty"`
	Remote          string `json:"remote,omitempty"`
	Registry        string `json:"registry,omitempty"`
	FacetVersion    string `json:"facetVersion"`
	ExcerptsOmitted bool   `json:"excerptsOmitted,omitempty"`
}

// snapshotEnvelope is what 'facet snapshot' writes and what a consumer of the
// snapshot ingests.
type snapshotEnvelope struct {
	Format string         `json:"format"`
	Origin snapshotOrigin `json:"origin"`
	Corpus *corpus.Corpus `json:"corpus"`
}

// newSnapshotCmd freezes the registry's corpus into one file.
//
// @facet: delivery/distribution/registry-snapshot
// @facet-role: primary
func newSnapshotCmd(version string) *cobra.Command {
	var out, registry string
	var noExcerpts bool

	cmd := &cobra.Command{
		Use:   "snapshot",
		Short: "Freeze this repository's registry corpus into one JSON file",
		Long: `Builds the registry corpus — records, anchors, taxonomy, glossary,
calibration — and writes it to one file, wrapped in an envelope that names
the commit, branch and remote it was taken from. The remote is reduced to
scheme, host, port and repository path, and a local origin is omitted.

The file is meant for a pipeline: a consumer that ingests it sees the
registry as of this commit.

A snapshot is not source-free. Every anchor carries the first source line
below it, every data-facet-ref surface the line it sits on, and the scan
lists every file it read. '--no-excerpts' drops the
source lines; the file list stays, because a consumer's coverage figures are
built from it. The local checkout path is never written.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			root := ResolveRoot(cmd)
			cfg, err := configForCommand(cmd)
			if err != nil {
				return err
			}
			reg, err := cfg.Select(registry)
			if err != nil {
				return err
			}
			if !reg.Adopted() {
				return fmt.Errorf("this project has no FACET records under %s — add records there or use --root to select a project with records", reg.Rel(reg.RecordsDir))
			}

			corpus, err := corpus.Build(reg, nil)
			if err != nil {
				return err
			}
			// The scan root is an absolute path on the machine that built the
			// snapshot. It means nothing anywhere else and says something about
			// that machine nobody asked to publish.
			corpus.Scan.Root = ""
			if noExcerpts {
				for id, anchors := range corpus.Scan.Anchors {
					for i := range anchors {
						anchors[i].Excerpt = ""
					}
					corpus.Scan.Anchors[id] = anchors
				}
				for i := range corpus.Scan.Surfaces {
					corpus.Scan.Surfaces[i].Excerpt = ""
				}
			}

			head := gitOutput(root, "rev-parse", "HEAD")
			env := snapshotEnvelope{
				Format: snapshotFormat,
				Origin: snapshotOrigin{
					GeneratedAt:     time.Now().UTC().Format(time.RFC3339),
					Commit:          head,
					Branch:          gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD"),
					Remote:          publishableRemote(gitOutput(root, "remote", "get-url", "origin")),
					Registry:        reg.Name,
					FacetVersion:    version,
					ExcerptsOmitted: noExcerpts,
				},
				Corpus: corpus,
			}

			body, err := json.Marshal(env)
			if err != nil {
				return err
			}
			if out == "" || out == "-" {
				_, err = cmd.OutOrStdout().Write(body)
				return err
			}
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(out, body, 0o644); err != nil {
				return err
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "wrote %s (%d bytes, %d records, commit %s)\n",
				out, len(body), len(corpus.Records), shortSHA(head))
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "out", "o", "", "file to write ('-' or empty for stdout)")
	cmd.Flags().StringVar(&registry, "registry", "", "registry to freeze, in a repository that declares several")
	cmd.Flags().BoolVar(&noExcerpts, "no-excerpts", false, "drop the source line quoted under every anchor and on every surface")
	return cmd
}

// gitOutput runs one git query in root and returns its trimmed output, or ""
// when git is absent or the root is not a checkout. Absent is reported as
// absent: the envelope then has no commit, which is true.
func gitOutput(root string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// publishableRemote reduces the origin remote to the identity of a network
// repository: scheme, host, port and path. A snapshot is uploaded to a third
// party, so everything else stays behind: user names and tokens in any URL
// part, query strings and fragments, and every origin that names this machine
// or its network (file URLs, local paths, loopback, private and link-local
// addresses, remote helpers). A remote that cannot be reduced this way is
// omitted rather than written as found.
func publishableRemote(remote string) string {
	if remote == "" || strings.ContainsAny(remote, " \t\r\n\\") || strings.Contains(remote, "::") {
		return ""
	}
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil || u.Opaque != "" || !publicRemoteHost(u.Hostname()) {
			return ""
		}
		switch u.Scheme {
		case "https", "http", "ssh", "git", "git+ssh":
		default:
			return ""
		}
		if port := u.Port(); port != "" {
			if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
				return ""
			}
		}
		clean := url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}
		return clean.String()
	}
	// scp-like syntax: [user@]host:path. Git reads a colon after a slash as a
	// local path, so a slash before the first colon is not a remote host.
	authority, location, ok := strings.Cut(remote, ":")
	if !ok || location == "" || strings.Contains(authority, "/") {
		return ""
	}
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		authority = authority[at+1:]
	}
	if !publicRemoteHost(authority) || strings.ContainsAny(location, "?#@") {
		return ""
	}
	return authority + ":" + location
}

// publicRemoteHost accepts a DNS name or a public IP address. A single label
// such as a Windows drive letter or an intranet name, localhost, and loopback,
// private, link-local or unspecified addresses name this machine or its
// network and are not published.
func publicRemoteHost(host string) bool {
	if host == "" {
		return false
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast())
	}
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") || !strings.Contains(lower, ".") {
		return false
	}
	for _, label := range strings.Split(lower, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	if sha == "" {
		return "unknown"
	}
	return sha
}
