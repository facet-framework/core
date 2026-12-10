// @facet-ignore-file

package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/facet-framework/core/registry"
)

func runRAG(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := newRootCmd()
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(append([]string{"rag"}, args...))
	err := root.Execute()
	return out.String(), err
}

// A committed embedding.index that leaves the repository is refused by every
// surface that resolves it, and nothing is written outside the checkout. The
// run's own --index-path may still name any place.
func TestCommittedIndexOutsideTheRepositoryIsRefused(t *testing.T) {
	set := indexedProject(t, false)
	root := set.Primary().Root
	outside := filepath.Join(t.TempDir(), "victim.bin")
	if err := os.WriteFile(outside, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, ".facetrc.yaml"), "embedding:\n  index: "+outside+"\n")

	if out, err := runRAG(t, "index", "--root", root); err == nil || !strings.Contains(err.Error(), "embedding.index") {
		t.Fatalf("rag index accepted a committed index outside the repository: %v\n%s", err, out)
	}
	if data, _ := os.ReadFile(outside); string(data) != "keep me" {
		t.Fatal("the file outside the repository was overwritten")
	}
	if _, err := ragQuery(context.Background(), set, ragQueryInput{Query: "invoice"}); err == nil || !strings.Contains(err.Error(), "embedding.index") {
		t.Fatalf("rag_query followed a committed index outside the repository: %v", err)
	}

	chosen := filepath.Join(t.TempDir(), "chosen.bin")
	if out, err := runRAG(t, "index", "--root", root, "--index-path", chosen); err != nil {
		t.Fatalf("--index-path outside the repository must still work: %v\n%s", err, out)
	}
	if _, err := os.Stat(chosen); err != nil {
		t.Fatalf("no index at the path the run chose: %v", err)
	}
	if out, err := runRAG(t, "query", "--root", root, "--index-path", chosen, "invoice"); err != nil || !strings.Contains(out, "billing/invoice/dunning") {
		t.Fatalf("query over the chosen index failed: %v\n%s", err, out)
	}
}

// --embed-url is the user's own choice for this run, so its origin is trusted;
// a committed base_url is not, and the run says so on stderr.
func TestEmbedURLFlagIsTheUsersChoice(t *testing.T) {
	cfg := &facet.Config{Embedding: facet.EmbeddingConfig{BaseURL: "https://committed.example/v1"}}
	if (&embedFlags{}).settings(cfg).UserBaseURL {
		t.Fatal("the committed base_url must not count as the user's choice")
	}
	if !(&embedFlags{baseURL: "https://mine.example/v1"}).settings(cfg).UserBaseURL {
		t.Fatal("--embed-url must count as the user's choice")
	}
}

func TestUntrustedCommittedEndpointIsReportedBeforeTheRun(t *testing.T) {
	set := indexedProject(t, false)
	root := set.Primary().Root
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("FACET_RAG_TRUSTED_ORIGINS", "")
	t.Setenv("GITHUB_TOKEN", "ghp_ambient_secret")
	// No index exists at the chosen path, so the run stops before any
	// request; the warning must already have been printed.
	write(t, filepath.Join(root, ".facetrc.yaml"), "embedding:\n  provider: openai\n  base_url: http://192.0.2.1:9/v1\n  model: m\n  api_key_env: GITHUB_TOKEN\n")
	var out bytes.Buffer
	cmd := newRootCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"rag", "query", "--root", root, "--index-path", filepath.Join(t.TempDir(), "none.bin"), "invoice"})
	_ = cmd.Execute()
	if !strings.Contains(out.String(), "http://192.0.2.1:9 comes from .facetrc.yaml and is not a trusted origin") {
		t.Fatalf("the run must warn about the untrusted endpoint:\n%s", out.String())
	}
}
