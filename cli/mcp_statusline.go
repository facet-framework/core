// @facet: authoring/session/statusline
// @facet-role: related
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/facet-framework/core/registry"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const statuslineURI = "ui://facet/statusline"

func addStatuslineProvider(server *mcp.Server, set facet.RegistrySet) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "facet_statusline",
		Title:       "FACET registry",
		Description: "Show FACET feature counts in the Codex CLI status line.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		Meta: mcp.Meta{
			"openai/ui": map[string]any{
				"entrypoints": []map[string]string{{"type": "statusline", "resourceUri": statuslineURI}},
			},
		},
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: "The FACET status line is available at " + statuslineURI},
		}}, nil, nil
	})
	server.AddResource(&mcp.Resource{
		URI: statuslineURI, Name: "FACET status line", MIMEType: "application/json",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		// Reuse the resolved project layout so footer reads scan only
		// current records and do not recapture implementation views.
		label := statuslineLabel(ctx, set)
		text, err := json.Marshal(label)
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{
			{URI: statuslineURI, MIMEType: "application/json", Text: string(text)},
		}}, nil
	})
}

func statuslineLabel(ctx context.Context, set facet.RegistrySet) *string {
	const detailLimit = 500
	// Codex drops a provider when one read exceeds one second. Reserve time
	// for decoding the last record and sending the MCP response.
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	type recordFile struct {
		reg  facet.Registry
		path string
	}
	var files []recordFile
	total := 0
	for _, reg := range set {
		dir := reg.CategoryDir("features")
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if path == dir && os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			isFile := entry.Type().IsRegular() || entry.Type()&os.ModeSymlink != 0
			// An extension file belongs to its record and is no record.
			if _, _, extension := facet.SplitExtensionPath(path); isFile && filepath.Ext(path) == ".yaml" && !extension {
				total++
				if total <= detailLimit {
					files = append(files, recordFile{reg, path})
				}
			}
			return nil
		})
		if err != nil {
			return nil
		}
	}
	if total == 0 {
		return nil
	}
	label := fmt.Sprintf("FACET %d records", total)
	if total > detailLimit {
		return &label
	}
	active, gaps := 0, 0
	for _, file := range files {
		path := file.path
		if ctx.Err() != nil {
			return &label
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 128<<10 {
			return &label
		}
		// The full record: knowledge may live in an extension.
		record, err := file.reg.LoadRecord(path, "features")
		if err != nil {
			// A record may be temporarily invalid while it is being edited.
			return &label
		}
		if record.ActiveAnywhere() {
			active++
		}
		if len(record.KnowledgeGaps()) > 0 {
			gaps++
		}
	}
	label += fmt.Sprintf(" · %d active", active)
	if gaps > 0 {
		label += fmt.Sprintf(" · %d need knowledge", gaps)
	}
	return &label
}
