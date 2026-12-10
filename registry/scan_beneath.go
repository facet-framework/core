// @facet: navigation/interfaces/mcp-server
// @facet-role: related

package facet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/facet-framework/core/internal/safepath"
)

// ErrSourcePath is a source path a caller named that is not a file inside
// the repository: empty, absolute outside it, climbing with "..", reached
// through a link that leaves it, or not a regular file.
var ErrSourcePath = errors.New("not a source file inside the repository")

// ScanFileBeneath extracts the anchors of one source file a caller named,
// confined to root. The path is repository-relative, or absolute inside root;
// it is opened through an os.Root on root, so no symbolic link leads outside
// it, and only a regular file is read. A file above the whole-file limit is
// searched in its head, where anchors sit, as a repository scan searches it;
// nothing past that head is read.
func ScanFileBeneath(ctx context.Context, root, name string) ([]Anchor, error) {
	if name == "" || strings.ContainsAny(name, "\\\x00") {
		return nil, fmt.Errorf("%w: %q", ErrSourcePath, name)
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	abs := name
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, filepath.FromSlash(name))
	}
	rel, err := safepath.Rel(root, abs)
	if err != nil {
		// An editor may name the file by the root's resolved location.
		if resolved, evalErr := filepath.EvalSymlinks(root); evalErr == nil {
			rel, err = safepath.Rel(resolved, abs)
		}
	}
	if err != nil || rel == "." {
		return nil, fmt.Errorf("%w: %q", ErrSourcePath, name)
	}
	if isProse(abs) {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Stat(rel)
	if err != nil {
		return nil, fmt.Errorf("%w: %q: %v", ErrSourcePath, name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %q is not a regular file", ErrSourcePath, name)
	}
	f, err := dir.Open(rel)
	if err != nil {
		return nil, fmt.Errorf("%w: %q: %v", ErrSourcePath, name, err)
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %q is not a regular file", ErrSourcePath, name)
	}
	limit := scanWholeFileLimit
	if opened.Size() > scanWholeFileLimit {
		limit = scanLargeHead
	}
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if int64(len(data)) == limit && opened.Size() > limit {
		// The head may end inside a line; ScanContent reads complete lines.
		if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
			data = data[:i+1]
		}
	}
	return ScanContent(abs, data), nil
}
