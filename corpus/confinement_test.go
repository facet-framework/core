package corpus

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/facet-framework/core/registry"
)

func TestBuildRefusesARecordLinkedOutOfTheRepository(t *testing.T) {
	reg := project(t, map[string]string{
		"docs/facets/features/tasks/create/quick-add.yaml": quickAdd,
	})
	secret := filepath.Join(t.TempDir(), "secret.yaml")
	if err := os.WriteFile(secret, []byte("id: tasks/create/leak\ntoken: outside-bytes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(reg.RecordsDir, "features/tasks/create/leak.yaml")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	corpus, err := Build(reg, nil)
	if !errors.Is(err, facet.ErrRecordFile) {
		var leaked bool
		if corpus != nil {
			for _, body := range corpus.Records {
				leaked = leaked || strings.Contains(body, "outside-bytes")
			}
		}
		t.Fatalf("a record linked out of the repository was built into the corpus (leaked: %v): %v", leaked, err)
	}
}
