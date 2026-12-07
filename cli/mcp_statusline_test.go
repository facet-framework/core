package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/facet-framework/core/registry"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPStatuslineProvider(t *testing.T) {
	root := t.TempDir()
	ctx := t.Context()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	server, err := buildMCPServer(facet.OpenSet(root)).Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "statusline-test", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	tools, err := client.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var advertised string
	for _, tool := range tools.Tools {
		if tool.Name == "facet_statusline" {
			meta, err := json.Marshal(tool.Meta["openai/ui"])
			if err != nil {
				t.Fatal(err)
			}
			advertised = string(meta)
		}
	}
	if want := `{"entrypoints":[{"resourceUri":"ui://facet/statusline","type":"statusline"}]}`; advertised != want {
		t.Fatalf("provider entrypoint = %s, want %s", advertised, want)
	}

	check := func(want string) {
		t.Helper()
		response, err := client.ReadResource(ctx, &mcp.ReadResourceParams{URI: statuslineURI})
		if err != nil {
			t.Fatal(err)
		}
		if len(response.Contents) != 1 {
			t.Fatalf("resource count = %d, want 1", len(response.Contents))
		}
		content := response.Contents[0]
		if content.URI != statuslineURI || content.MIMEType != "application/json" || content.Text != want {
			t.Fatalf("resource = %+v, want status line JSON %s", content, want)
		}
	}
	check("null")
	record := strings.Replace(statusRecord, "lifecycle: planned", "lifecycle: active", 1) + `
knowledge:
  common_pitfalls:
    question: What should readers know?
`
	write(t, filepath.Join(root, "docs/facets/features/demo/thing/widget.yaml"), record)
	check(`"FACET 1 records · 1 active · 1 need knowledge"`)
	write(t, filepath.Join(root, "docs/facets/features/demo/thing/widget.yaml"), "[")
	check(`"FACET 1 records"`)
}

func TestStatuslineCountsSymlinkedRecordFiles(t *testing.T) {
	root := t.TempDir()
	record := filepath.Join(root, "docs/facets/features/demo/thing/widget.yaml")
	write(t, filepath.Join(root, "record.yaml"), statusRecord)
	if err := os.MkdirAll(filepath.Dir(record), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "record.yaml"), record); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("the test cannot create symlinks on Windows: %v", err)
		}
		t.Fatal(err)
	}
	if label := statuslineLabel(t.Context(), facet.OpenSet(root)); label == nil || *label != "FACET 1 records · 0 active" {
		t.Fatalf("status line for a registry with a symlinked record = %v", label)
	}
}
