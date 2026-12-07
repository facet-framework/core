package facet

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/facet-framework/core/internal/lockdir"
)

const exampleSurfaceToken = "fref_3q2-7w8kQYKJc9tUEdXv7A"

func TestOpaqueSurfaceTokenCanonicalEncoding(t *testing.T) {
	line := `<button data-facet-ref="` + exampleSurfaceToken + `">Go</button>`
	refs := ScanSurfaceContent("index.html", []byte(line))
	if len(refs) != 1 || refs[0].Malformed() || refs[0].ID != "" || refs[0].Token != exampleSurfaceToken {
		t.Fatalf("unexpected opaque surface scan: %+v", refs)
	}
	for _, invalid := range []string{
		exampleSurfaceToken + "=",
		strings.TrimSuffix(exampleSurfaceToken, "A") + "B",
		strings.Replace(exampleSurfaceToken, "-", "+", 1),
		"fref_short",
	} {
		if IsSurfaceToken(invalid) || !parseSurfaceRef("", 0, invalid).Malformed() {
			t.Errorf("%q must be rejected", invalid)
		}
	}
}

func TestOpaqueSurfaceLintReportsMappingAvailability(t *testing.T) {
	root := project(t, "")
	provenRecord(t, root, "workspace/search/palette", "open-from-keyboard")
	writeFile(t, filepath.Join(root, "src", "index.html"), `<button data-facet-ref="`+exampleSurfaceToken+`">Open</button>`)
	check := func(severity Severity, message string) {
		t.Helper()
		rep := lintProject(t, root)
		found := append(surfaceFindings(t, root), findings(rep, CheckSurfaceRefsMapping)...)
		if len(found) != 1 || found[0].Severity != severity || !strings.Contains(found[0].Message, message) {
			t.Fatalf("expected %s mentioning %q, got %+v", severity, message, found)
		}
	}
	rep := lintProject(t, root)
	if got := findings(rep, CheckSurfaceRefsMapping); len(got) != 1 || got[0].Severity != SeverityInfo ||
		!strings.Contains(got[0].Message, "checked opaque token syntax only") {
		t.Fatalf("an absent mapping must be one passing %s info, got %+v", CheckSurfaceRefsMapping, rep.Findings)
	}
	if got := surfaceFindings(t, root); len(got) != 0 {
		t.Fatalf("an absent mapping must not be reported as a surface-refs verdict, got %+v", got)
	}

	path := filepath.Join(root, "docs", "facets", SurfaceMapName)
	writeFile(t, path, `{"version":1,"refs":{}}`)
	check(SeverityError, "has no entry")

	writeFile(t, path, `{"version":2,"refs":{}}`)
	check(SeverityError, "requires version 1")

	writeFile(t, path, `{"version":1,"refs":{"`+exampleSurfaceToken+`":"workspace/search/palette#search-records"}}`)
	check(SeverityError, "no test claims through proves")

	writeFile(t, path, `{"version":1,"refs":{"`+exampleSurfaceToken+`":"workspace/search/palette#search-records","`+exampleSurfaceToken+`":"workspace/search/palette#open-from-keyboard"}}`)
	check(SeverityError, "duplicate opaque surface token")

	writeFile(t, path, `{"version":1,"refs":{"`+exampleSurfaceToken+`":"workspace/search/palette#open-from-keyboard"}}`)
	if found := surfaceFindings(t, root); len(found) != 0 {
		t.Fatalf("expected clean mapped surface: %+v", found)
	}
}

func TestOpaqueSurfaceLocalLookupKeepsOriginalScanOpaque(t *testing.T) {
	const target = "workspace/search/palette"
	reg := Registry{RecordsDir: t.TempDir(), Name: "web"}
	writeFile(t, reg.SurfaceMapPath(), `{"version":1,"refs":{"`+exampleSurfaceToken+`":"web:`+target+`#open-from-keyboard"}}`)
	line := `<button data-facet-ref="` + exampleSurfaceToken + `">Open</button>`
	ref := ScanSurfaceContent("index.html", []byte(line))[0]
	mapping, err := reg.LoadSurfaceMap()
	if err != nil {
		t.Fatal(err)
	}
	resolved := mapping.Resolve(ref)
	if resolved.ID != target || resolved.Registry != "web" || resolved.Token != exampleSurfaceToken ||
		len(resolved.Scenarios) != 1 || resolved.Scenarios[0] != "open-from-keyboard" {
		t.Fatalf("unexpected mapped surface: %+v", resolved)
	}
	exported, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(exported), target) || !strings.Contains(string(exported), exampleSurfaceToken) {
		t.Fatalf("source scan must preserve the token without the mapping: %s", exported)
	}
}

// opaqueRulesProject has one record whose open-from-keyboard scenario a test
// claims, an element carrying an opaque token and, when target is not empty,
// the private mapping naming it.
func opaqueRulesProject(t *testing.T, config, target string) string {
	t.Helper()
	root := project(t, config)
	provenRecord(t, root, "workspace/search/palette", "open-from-keyboard")
	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "src", "index.html"), `<button data-facet-ref="`+exampleSurfaceToken+`">Open</button>`)
	if target != "" {
		writeFile(t, filepath.Join(root, "docs", "facets", SurfaceMapName), `{"version":1,"refs":{"`+exampleSurfaceToken+`":"`+target+`"}}`)
	}
	return root
}

func TestOpaqueSurfaceTargetsNeedAClaimingTestAndFollowRules(t *testing.T) {
	cases := []struct {
		name, rules string
		want        Severity
		count       int
	}{
		{"default is error", "", SeverityError, 1},
		{"warning", "    surface-refs-tested: warning\n", SeverityWarning, 1},
		{"off", "    surface-refs-tested: off\n", "", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := ""
			if c.rules != "" {
				config = rulesConfig(c.rules)
			}
			rep := lintProject(t, opaqueRulesProject(t, config, "workspace/search/palette#search-records"))
			got := findings(rep, CheckSurfaceRefsTested)
			if len(got) != c.count {
				t.Fatalf("want %d %s findings, got %+v", c.count, CheckSurfaceRefsTested, rep.Findings)
			}
			if c.count == 1 && (got[0].Severity != c.want || got[0].Path != "src/index.html" || got[0].Line != 1 ||
				!strings.Contains(got[0].Message, exampleSurfaceToken) || !strings.Contains(got[0].Message, `scenario "search-records"`) ||
				!strings.Contains(got[0].Message, "no test claims through proves")) {
				t.Fatalf("want %s naming the token, file, line and scenario, got %+v", c.want, got[0])
			}
		})
	}
	rep := lintProject(t, opaqueRulesProject(t, "", "workspace/search/palette#open-from-keyboard"))
	if got := append(findings(rep, "surface-refs"), findings(rep, CheckSurfaceRefsTested)...); len(got) != 0 {
		t.Fatalf("a mapped token naming a claimed scenario must be clean, got %+v", got)
	}
}

func TestOpaqueSurfaceMappingFindingFollowsRules(t *testing.T) {
	cases := []struct {
		name, rules string
		skip        string
		want        Severity
		count       int
		failed      bool
	}{
		{"default is info", "", "", SeverityInfo, 1, false},
		{"warning", "    surface-refs-mapping: warning\n", "", SeverityWarning, 1, false},
		{"error requires the mapping", "    surface-refs-mapping: error\n", "", SeverityError, 1, true},
		{"off", "    surface-refs-mapping: off\n", "", "", 0, false},
		{"skip", "", CheckSurfaceRefsMapping, "", 0, false},
		{"surface-refs off keeps it", "    surface-refs: off\n", "", SeverityInfo, 1, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := ""
			if c.rules != "" {
				config = rulesConfig(c.rules)
			}
			skip := map[string]bool{"schema": true, "knowledge": true}
			if c.skip != "" {
				skip[c.skip] = true
			}
			rep, err := LintAll(opaqueRulesProject(t, config, ""), LintOptions{Skip: skip, Today: "2026-07-27"})
			if err != nil {
				t.Fatal(err)
			}
			got := findings(rep, CheckSurfaceRefsMapping)
			if len(got) != c.count || (c.count == 1 && got[0].Severity != c.want) {
				t.Fatalf("want %d %s finding(s) of %q, got %+v", c.count, CheckSurfaceRefsMapping, c.want, rep.Findings)
			}
			if rep.Failed() != c.failed {
				t.Fatalf("Failed() = %v, want %v: %+v", rep.Failed(), c.failed, rep.Findings)
			}
		})
	}
}

// repeatingReader returns the same bytes on every read, so a test can make the
// random source hand out a token the mapping already holds.
type repeatingReader struct{ value [16]byte }

func (r repeatingReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = r.value[i%len(r.value)]
	}
	return len(p), nil
}

// sequenceReader hands out one 16-byte value per token, in order.
type sequenceReader struct{ values [][16]byte }

func (r *sequenceReader) Read(p []byte) (int, error) {
	n := copy(p, r.values[0][:])
	r.values = r.values[1:]
	return n, nil
}

func tokenOf(t *testing.T, value [16]byte) string {
	t.Helper()
	token, err := NewSurfaceToken(repeatingReader{value})
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestNewSurfaceTokenIsCanonicalAndUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		token, err := NewSurfaceToken(nil)
		if err != nil {
			t.Fatal(err)
		}
		if !IsSurfaceToken(token) || len(token) != len("fref_")+22 || strings.ContainsAny(token, "+/=") {
			t.Fatalf("%q is not a canonical opaque token", token)
		}
		if seen[token] {
			t.Fatalf("token %q drawn twice", token)
		}
		seen[token] = true
	}
	// Bytes whose standard Base64 holds '+' and '/' pin the alphabet: unpadded
	// Base64url, not standard Base64.
	value := [16]byte{0xfb, 0xff, 0xbf, 0xff, 0xef, 0xff}
	if got := tokenOf(t, value); got != "fref_-_-__-__AAAAAAAAAAAAAA" {
		t.Fatalf("unexpected encoding %q", got)
	}
}

// isolateLockCache points the user cache, where the lock of a mapping lives,
// at a temporary directory on every platform and returns that directory.
func isolateLockCache(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	previous := lockdir.CacheDir
	lockdir.CacheDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { lockdir.CacheDir = previous })
	return dir
}

// surfaceRefRegistry has the palette record with two declared scenarios.
func surfaceRefRegistry(t *testing.T) Registry {
	t.Helper()
	isolateLockCache(t)
	root := project(t, "")
	provenRecord(t, root, "workspace/search/palette", "open-from-keyboard")
	cfg, err := LoadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.All()[0]
}

func readMapping(t *testing.T, reg Registry) (string, map[string]string) {
	t.Helper()
	data, err := os.ReadFile(reg.SurfaceMapPath())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Version int               `json:"version"`
		Refs    map[string]string `json:"refs"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || doc.Version != 1 {
		t.Fatalf("mapping is not version 1 JSON: %v\n%s", err, data)
	}
	if _, err := reg.LoadSurfaceMap(); err != nil {
		t.Fatalf("written mapping does not load: %v\n%s", err, data)
	}
	return string(data), doc.Refs
}

func TestAddSurfaceRefCreatesAndExtendsTheMapping(t *testing.T) {
	reg := surfaceRefRegistry(t)
	first, err := reg.AddSurfaceRef("workspace/search/palette#open-from-keyboard,search-records", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !IsSurfaceToken(first.Token) || first.Target != "workspace/search/palette#open-from-keyboard,search-records" ||
		first.Mapping != "docs/facets/"+SurfaceMapName {
		t.Fatalf("unexpected entry %+v", first)
	}
	raw, refs := readMapping(t, reg)
	if len(refs) != 1 || refs[first.Token] != first.Target {
		t.Fatalf("created mapping holds %v", refs)
	}
	if !strings.HasSuffix(raw, "}\n") {
		t.Fatalf("mapping must end with a newline: %q", raw)
	}

	// A hand-written entry keeps its spelling, a second token for the same
	// target is added beside the first, and the keys come out sorted.
	low, high := tokenOf(t, [16]byte{}), tokenOf(t, [16]byte{0xff})
	writeFile(t, reg.SurfaceMapPath(), `{"version":1,"refs":{"`+high+`":"workspace/search/palette"}}`)
	again, err := reg.AddSurfaceRef("workspace/search/palette#search-records", repeatingReader{})
	if err != nil {
		t.Fatal(err)
	}
	if again.Token != low {
		t.Fatalf("want token %s, got %+v", low, again)
	}
	other, err := reg.AddSurfaceRef("workspace/search/palette#search-records", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, refs = readMapping(t, reg)
	if len(refs) != 3 || refs[high] != "workspace/search/palette" || refs[low] != "workspace/search/palette#search-records" ||
		refs[other.Token] != "workspace/search/palette#search-records" {
		t.Fatalf("mapping lost or rewrote an entry: %v", refs)
	}
	if strings.Index(raw, low) > strings.Index(raw, high) {
		t.Fatalf("mapping keys are not sorted:\n%s", raw)
	}
}

func TestAddSurfaceRefNeverReusesAToken(t *testing.T) {
	reg := surfaceRefRegistry(t)
	taken := [16]byte{1}
	writeFile(t, reg.SurfaceMapPath(), `{"version":1,"refs":{"`+tokenOf(t, taken)+`":"workspace/search/palette#search-records"}}`)
	entry, err := reg.AddSurfaceRef("workspace/search/palette#open-from-keyboard", &sequenceReader{values: [][16]byte{taken, {2}}})
	if err != nil {
		t.Fatal(err)
	}
	if entry.Token != tokenOf(t, [16]byte{2}) {
		t.Fatalf("a token the mapping holds must be drawn again, got %+v", entry)
	}
	if _, refs := readMapping(t, reg); refs[tokenOf(t, taken)] != "workspace/search/palette#search-records" {
		t.Fatalf("the existing token was overwritten: %v", refs)
	}

	before, _ := readMapping(t, reg)
	if _, err := reg.AddSurfaceRef("workspace/search/palette#open-from-keyboard", repeatingReader{taken}); err == nil {
		t.Fatal("a random source that only repeats a taken token must fail")
	}
	if after, _ := readMapping(t, reg); after != before {
		t.Fatalf("a failed add changed the mapping:\n%s", after)
	}
}

func TestAddSurfaceRefRejectsInvalidTargetsAndKeepsTheMapping(t *testing.T) {
	reg := surfaceRefRegistry(t)
	for _, c := range []struct{ target, message string }{
		{"workspace/search/palete#search-records", "has no record"},
		{"workspace/search/palette#open-from-mouse", "not one of"},
		{"workspace/search/palette#search-records,search-records", "twice"},
		{"Workspace Search", "does not follow"},
		{exampleSurfaceToken, "does not follow"},
		{"web:workspace/search/palette#search-records", `names registry "web"`},
	} {
		if _, err := reg.AddSurfaceRef(c.target, nil); err == nil || !strings.Contains(err.Error(), c.message) {
			t.Errorf("%q: want an error mentioning %q, got %v", c.target, c.message, err)
		}
		if _, err := os.Stat(reg.SurfaceMapPath()); !os.IsNotExist(err) {
			t.Fatalf("%q: a rejected target must not create the mapping", c.target)
		}
	}

	for _, invalid := range []string{
		`{"version":2,"refs":{}}`,
		`{"version":1,"refs":{"fref_short":"workspace/search/palette"}}`,
		`{"version":1,"refs":{}`,
	} {
		writeFile(t, reg.SurfaceMapPath(), invalid)
		if _, err := reg.AddSurfaceRef("workspace/search/palette#search-records", nil); err == nil || !strings.Contains(err.Error(), "left unchanged") {
			t.Errorf("%s: want an error naming the invalid mapping, got %v", invalid, err)
		}
		if data, err := os.ReadFile(reg.SurfaceMapPath()); err != nil || string(data) != invalid {
			t.Fatalf("an invalid mapping was rewritten: %q, %v", data, err)
		}
	}
}

// Concurrent additions run read-modify-write under the lock, so none of
// them loses another's entry.
func TestAddSurfaceRefConcurrentAdditionsAllLand(t *testing.T) {
	reg := surfaceRefRegistry(t)
	const n = 16
	tokens := make(chan string, n)
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			entry, err := reg.AddSurfaceRef("workspace/search/palette#search-records", nil)
			if err != nil {
				errs <- err
				return
			}
			tokens <- entry.Token
		}()
	}
	wg.Wait()
	close(tokens)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	_, refs := readMapping(t, reg)
	got := 0
	for token := range tokens {
		got++
		if refs[token] != "workspace/search/palette#search-records" {
			t.Errorf("token %s is missing from the mapping", token)
		}
	}
	if got != n || len(refs) != n {
		t.Fatalf("want %d tokens in the mapping, got %d issued and %d stored", n, got, len(refs))
	}
}

// The lock serializing additions stays out of the records directory, where it
// would be committed or, ignored, stop the commit gate.
func TestAddSurfaceRefLeavesOnlyTheMappingInTheRecords(t *testing.T) {
	reg := surfaceRefRegistry(t)
	cache := isolateLockCache(t)
	listing := func() []string {
		t.Helper()
		var names []string
		err := filepath.WalkDir(reg.RecordsDir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				names = append(names, reg.Rel(path))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return names
	}
	before := listing()
	if _, err := reg.AddSurfaceRef("workspace/search/palette#search-records", nil); err != nil {
		t.Fatal(err)
	}
	after := listing()
	want := append(append([]string{}, before...), "docs/facets/"+SurfaceMapName)
	sort.Strings(want)
	sort.Strings(after)
	if strings.Join(after, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the records directory may gain only %s:\nbefore %v\nafter  %v", SurfaceMapName, before, after)
	}
	locks, err := filepath.Glob(filepath.Join(cache, "facet", "locks", "*.lock"))
	if err != nil || len(locks) != 1 {
		t.Fatalf("want one lock in the user cache, got %v, %v", locks, err)
	}
}

func TestSurfaceMapDecodingIsStrict(t *testing.T) {
	entry := `"` + exampleSurfaceToken + `":"workspace/search/palette#search-records"`
	for _, c := range []struct{ name, doc, message string }{
		{"upper-case version", `{"VERSION":1,"refs":{` + entry + `}}`, `unknown key "VERSION"`},
		{"capitalised refs", `{"version":1,"Refs":{` + entry + `}}`, `unknown key "Refs"`},
		{"repeated version", `{"version":1,"version":1,"refs":{` + entry + `}}`, `key "version" repeats`},
		{"repeated refs", `{"version":1,"refs":{},"refs":{` + entry + `}}`, `key "refs" repeats`},
		{"unknown key", `{"version":1,"refs":{},"extra":true}`, `unknown key "extra"`},
		{"missing version", `{"refs":{` + entry + `}}`, "requires version 1"},
		{"fractional version", `{"version":1.0,"refs":{}}`, "version"},
		{"string version", `{"version":"1","refs":{}}`, "version"},
		{"null refs", `{"version":1,"refs":null}`, "refs"},
		{"byte order mark", "\ufeff" + `{"version":1,"refs":{}}`, "invalid surface mapping JSON"},
		{"trailing value", `{"version":1,"refs":{}} {}`, "single JSON object"},
		{"array", `[]`, "must be a JSON object"},
		{"repeated scenario", `{"version":1,"refs":{"` + exampleSurfaceToken + `":"workspace/search/palette#search-records,search-records"}}`, `names scenario "search-records" twice`},
	} {
		t.Run(c.name, func(t *testing.T) {
			reg := Registry{RecordsDir: t.TempDir()}
			writeFile(t, reg.SurfaceMapPath(), c.doc)
			if _, err := reg.LoadSurfaceMap(); err == nil || !strings.Contains(err.Error(), c.message) {
				t.Fatalf("want an error mentioning %q, got %v", c.message, err)
			}
		})
	}
	reg := Registry{RecordsDir: t.TempDir()}
	writeFile(t, reg.SurfaceMapPath(), `{"refs":{`+entry+`},"version":1}`)
	if mapping, err := reg.LoadSurfaceMap(); err != nil || len(mapping) != 1 {
		t.Fatalf("keys in any order must load, got %v, %v", mapping, err)
	}
}

// A records directory reached through a symlink is still a directory; only the
// mapping itself has to be a regular file.
func TestAddSurfaceRefFollowsASymlinkedRecordsDirectory(t *testing.T) {
	isolateLockCache(t)
	root := project(t, "")
	provenRecord(t, root, "workspace/search/palette", "open-from-keyboard")
	real := filepath.Join(root, "private", "facets")
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "docs", "facets"), real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(root, "docs", "facets")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	cfg, err := LoadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	reg := cfg.All()[0]
	entry, err := reg.AddSurfaceRef("workspace/search/palette#search-records", nil)
	if err != nil {
		t.Fatal(err)
	}
	if mapping, err := (Registry{RecordsDir: real}).LoadSurfaceMap(); err != nil || mapping[entry.Token].ID != "workspace/search/palette" {
		t.Fatalf("the mapping must land in the linked directory, got %v, %v", mapping, err)
	}
}

// On a case-insensitive file system, docs/Facets and docs/facets are one
// directory and must share one lock. Case-sensitive file systems skip.
func TestSurfaceMapLockIgnoresCaseOnCaseInsensitiveFileSystems(t *testing.T) {
	isolateLockCache(t)
	root := t.TempDir()
	lower := filepath.Join(root, "docs", "facets")
	if err := os.MkdirAll(lower, 0o755); err != nil {
		t.Fatal(err)
	}
	upper := filepath.Join(root, "docs", "Facets")
	if _, err := os.Stat(upper); err != nil {
		t.Skip("the temporary directory is case-sensitive")
	}
	a, err := surfaceMapLockPath(filepath.Join(lower, SurfaceMapName))
	if err != nil {
		t.Fatal(err)
	}
	b, err := surfaceMapLockPath(filepath.Join(upper, SurfaceMapName))
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("both spellings must take one lock, got %s and %s", a, b)
	}
}
