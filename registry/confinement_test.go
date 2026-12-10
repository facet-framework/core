package facet

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/facet-framework/core/internal/safepath"
	"github.com/facet-framework/core/internal/yamlguard"
)

const confinedRecord = "schema_version: \"0.1\"\nid: %s\nlifecycle: active\nintent:\n  summary: A record.\n"

func recordBody(id string) string { return fmt.Sprintf(confinedRecord, id) }

// symlinkOrSkip creates a link, skipping where the platform cannot.
func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func TestCommittedRegistryPathsMustStayInsideTheRepository(t *testing.T) {
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "features", "leak", "secret", "file.yaml"), recordBody("leak/secret/file"))
	for name, config := range map[string]string{
		"parent records":          "records: ../outside\n",
		"absolute records":        "records: " + filepath.ToSlash(outside) + "\n",
		"parent schema":           "schema: ../../etc\n",
		"parent source":           "sources: [src, ../sibling]\n",
		"nested parent source":    "sources: [src/../../sibling]\n",
		"cancelled parent source": "sources: [src/../lib]\n",
		"registry parent records": "registries:\n  web:\n    records: ../outside\n",
		"registry absolute source": "registries:\n  web:\n    records: docs/facets\n    sources: [" +
			filepath.ToSlash(outside) + "]\n",
		"empty source": "sources: ['']\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := project(t, "schema_version: \"0.1\"\n"+config)
			if _, err := LoadConfig(root); err == nil || !strings.Contains(err.Error(), "inside the repository") && !strings.Contains(err.Error(), "must not be empty") {
				t.Fatalf("configuration naming a location outside the repository was accepted: %v", err)
			}
		})
	}
	t.Run("records reached through a link out of the repository", func(t *testing.T) {
		root := project(t, "schema_version: \"0.1\"\nrecords: linked/facets\n")
		symlinkOrSkip(t, outside, filepath.Join(root, "linked", "facets"))
		if _, err := LoadConfig(root); err == nil || !strings.Contains(err.Error(), "inside the repository") {
			t.Fatalf("records directory linked out of the repository was accepted: %v", err)
		}
		// The fallback every interface uses when the configuration is refused
		// reads the default layout, never the linked tree.
		if records, err := Open(root).LoadFeatures(); err != nil || len(records) != 0 {
			t.Fatalf("fallback registry read %d records, %v", len(records), err)
		}
	})
}

func TestRepositoryLayoutsInsideTheCheckoutStillLoad(t *testing.T) {
	root := project(t, `schema_version: "0.1"
registries:
  web:
    records: apps/web/docs/facets
    sources: [apps/web, ./packages/shared/]
  api:
    records: services/api/facets
    schema: services/api/facets/schema
    sources: [services/api]
`)
	writeFile(t, filepath.Join(root, "apps/web/docs/facets/features/web/page/home.yaml"), recordBody("web/page/home"))
	real := filepath.Join(root, "services", "api", "records")
	writeFile(t, filepath.Join(real, "features", "api", "call", "get.yaml"), recordBody("api/call/get"))
	// A records directory may be a link to another directory of the repository.
	symlinkOrSkip(t, real, filepath.Join(root, "services", "api", "facets"))
	cfg, err := LoadConfig(root)
	if err != nil {
		t.Fatalf("in-repository monorepo layout refused: %v", err)
	}
	for _, reg := range cfg.All() {
		records, err := reg.LoadFeatures()
		if err != nil || len(records) != 1 {
			t.Fatalf("registry %s: %d records, %v", reg.Name, len(records), err)
		}
	}
}

func TestTheEnvironmentMayStillPointRecordsAtAScratchTree(t *testing.T) {
	root := project(t, "")
	scratch := t.TempDir()
	writeFile(t, filepath.Join(scratch, "features", "tmp", "scratch", "one.yaml"), recordBody("tmp/scratch/one"))
	t.Setenv("FACET_RECORDS_DIR", scratch)
	records, err := Open(root).LoadFeatures()
	if err != nil || len(records) != 1 {
		t.Fatalf("records from FACET_RECORDS_DIR: %d, %v", len(records), err)
	}
}

func TestRecordDiscoveryRefusesALinkOutOfTheRepository(t *testing.T) {
	root := project(t, "")
	writeFile(t, filepath.Join(root, "docs/facets/features/app/main/ok.yaml"), recordBody("app/main/ok"))
	secret := filepath.Join(t.TempDir(), "secret.yaml")
	writeFile(t, secret, "id: app/main/leak\ntoken: outside-bytes\n")
	symlinkOrSkip(t, secret, filepath.Join(root, "docs/facets/features/app/main/leak.yaml"))
	records, err := Open(root).LoadFeatures()
	if !errors.Is(err, ErrRecordFile) {
		t.Fatalf("a record linked out of the repository was read: %d records, %v", len(records), err)
	}
}

func TestRecordDiscoveryFollowsALinkInsideTheRepository(t *testing.T) {
	root := project(t, "")
	writeFile(t, filepath.Join(root, "shared", "kept.yaml"), recordBody("app/main/kept"))
	symlinkOrSkip(t, filepath.Join(root, "shared", "kept.yaml"), filepath.Join(root, "docs/facets/features/app/main/kept.yaml"))
	records, err := Open(root).LoadFeatures()
	if err != nil || len(records) != 1 || records[0].ID != "app/main/kept" {
		t.Fatalf("in-repository link: %v, %v", records, err)
	}
}

func TestRecordLoadingBoundsSizeAndAliasExpansion(t *testing.T) {
	t.Run("oversized record", func(t *testing.T) {
		root := project(t, "")
		body := recordBody("app/main/big") + "notes: |\n" + strings.Repeat("  padding line of prose\n", MaxRecordBytes/20)
		writeFile(t, filepath.Join(root, "docs/facets/features/app/main/big.yaml"), body)
		if _, err := Open(root).LoadFeatures(); !errors.Is(err, safepath.ErrTooLarge) {
			t.Fatalf("a record above %d bytes was read: %v", MaxRecordBytes, err)
		}
	})
	t.Run("alias expansion", func(t *testing.T) {
		root := project(t, "")
		var b strings.Builder
		b.WriteString(recordBody("app/main/laughs"))
		b.WriteString("l0: &l0 [x, x, x, x, x, x, x, x, x, x]\n")
		for i := 1; i < 9; i++ {
			fmt.Fprintf(&b, "l%d: &l%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*l%d, ", i-1), 10), ", "))
		}
		writeFile(t, filepath.Join(root, "docs/facets/features/app/main/laughs.yaml"), b.String())
		if _, err := Open(root).LoadFeatures(); !errors.Is(err, yamlguard.ErrRejected) {
			t.Fatalf("a record expanding to a billion nodes was decoded: %v", err)
		}
	})
	t.Run("anchors that stay small", func(t *testing.T) {
		root := project(t, "")
		writeFile(t, filepath.Join(root, "docs/facets/features/app/main/anchored.yaml"),
			recordBody("app/main/anchored")+"defaults: &d {team: web}\nlineage:\n  owner:\n    <<: *d\n")
		if records, err := Open(root).LoadFeatures(); err != nil || len(records) != 1 {
			t.Fatalf("a record with a small anchor was refused: %v", err)
		}
	})
}

func TestOwnersRefusesIDsOutsideTheFeatureGrammar(t *testing.T) {
	root := project(t, "")
	writeFile(t, filepath.Join(root, "docs/facets/features/app/main/ok.yaml"), recordBody("app/main/ok"))
	writeFile(t, filepath.Join(root, "notes.yaml"), "secret: in-repo-but-not-a-record\n")
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "loot.yaml"), "secret: outside\n")
	rel, err := filepath.Rel(filepath.Join(root, "docs/facets/features"), filepath.Join(outside, "loot"))
	if err != nil {
		t.Fatal(err)
	}
	set := OpenSet(root)
	for _, id := range []string{
		"../../../notes",
		filepath.ToSlash(rel),
		"app/main/../../../../notes",
		"x:../../../notes",
		"App/Main/Ok",
		"app/main",
	} {
		if owners := set.Owners(id); len(owners) != 0 {
			t.Errorf("Owners(%q) = %d registries; an id outside the grammar names no record", id, len(owners))
		}
	}
	if owners := set.Owners("app/main/ok"); len(owners) != 1 {
		t.Fatalf("a canonical id lost its owner: %d", len(owners))
	}
}

// aliasBomb is a mapping whose aliases write out to a billion nodes.
func aliasBomb(key string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s:\n  l0: &l0 [x, x, x, x, x, x, x, x, x, x]\n", key)
	for i := 1; i < 9; i++ {
		fmt.Fprintf(&b, "  l%d: &l%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*l%d, ", i-1), 10), ", "))
	}
	return b.String()
}

func TestEveryCommittedYAMLDocumentIsDecodedWithinTheLimits(t *testing.T) {
	bomb := aliasBomb("extra")
	for name, decode := range map[string]func() error{
		"glossary":    func() error { _, err := parseGlossary([]byte("schema_version: \"0.1\"\n" + bomb)); return err },
		"taxonomy":    func() error { _, err := parseTaxonomy([]byte("schema_version: \"0.1\"\n" + bomb)); return err },
		"variant map": func() error { _, err := parseVariantMap([]byte("schema_version: \"0.1\"\n" + bomb)); return err },
		"configuration": func() error {
			_, err := LoadConfig(project(t, "schema_version: \"0.1\"\n"+bomb))
			return err
		},
		"schema-checked document": func() error {
			if decodeYAMLFields([]byte(bomb)) != nil {
				return nil
			}
			return yamlguard.ErrRejected
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := decode(); !errors.Is(err, yamlguard.ErrRejected) {
				t.Fatalf("an alias expansion to a billion nodes was decoded: %v", err)
			}
		})
	}
}
