// @facet: registry/layout/surface-references
// @facet-role: related

package facet

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/facet-framework/core/internal/lockdir"
	"github.com/facet-framework/core/pkg/filelock"
)

// SurfaceMapName is the private mapping file in a registry's records directory.
const SurfaceMapName = "surface-refs.json"

const surfaceTokenPrefix = "fref_"

// surfaceMapLockTimeout bounds the wait for another addition to finish.
const surfaceMapLockTimeout = 30 * time.Second

// IsSurfaceToken accepts the canonical representation of a 128-bit opaque ref.
func IsSurfaceToken(value string) bool {
	encoded, ok := strings.CutPrefix(value, surfaceTokenPrefix)
	if !ok || len(encoded) != base64.RawURLEncoding.EncodedLen(16) {
		return false
	}
	var decoded [16]byte
	n, err := base64.RawURLEncoding.Strict().Decode(decoded[:], []byte(encoded))
	return err == nil && n == len(decoded)
}

type surfaceMapEntries map[string]string

func (entries *surfaceMapEntries) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return errors.New("surface mapping refs must be an object")
	}
	if *entries != nil {
		return errors.New("surface mapping repeats the refs object")
	}
	decoded := make(surfaceMapEntries)
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return err
		}
		token, ok := key.(string)
		if !ok {
			return errors.New("surface mapping keys must be strings")
		}
		if _, exists := decoded[token]; exists {
			return fmt.Errorf("duplicate opaque surface token %q", token)
		}
		var target string
		if err := decoder.Decode(&target); err != nil {
			return err
		}
		decoded[token] = target
	}
	if _, err := decoder.Token(); err != nil {
		return err
	}
	*entries = decoded
	return nil
}

// SurfaceMap associates opaque source tokens with the targets in one registry.
type SurfaceMap map[string]SurfaceRef

// SurfaceMapPath locates the private mapping for the selected registry.
func (r Registry) SurfaceMapPath() string { return filepath.Join(r.RecordsDir, SurfaceMapName) }

// LoadSurfaceMap returns nil when the mapping is unavailable and a non-nil
// map when the file is available, even if it is empty.
func (r Registry) LoadSurfaceMap() (SurfaceMap, error) {
	_, mapping, err := r.loadSurfaceMap()
	return mapping, err
}

// loadSurfaceMap also returns the entries as written, so a writer can keep
// them verbatim. Both are nil when the file is absent.
func (r Registry) loadSurfaceMap() (map[string]string, SurfaceMap, error) {
	root, err := os.OpenRoot(r.RecordsDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	info, err := root.Stat(SurfaceMapName)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("surface mapping must be a regular file")
	}
	file, err := root.Open(SurfaceMapName)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()

	raw, err := decodeSurfaceMap(file)
	if err != nil {
		return nil, nil, err
	}
	tokens := make([]string, 0, len(raw))
	for token := range raw {
		tokens = append(tokens, token)
	}
	sort.Strings(tokens)
	mapping := make(SurfaceMap, len(tokens))
	for _, token := range tokens {
		if !IsSurfaceToken(token) {
			return nil, nil, fmt.Errorf("invalid opaque surface token %q", token)
		}
		target := parseSurfaceRef("", 0, raw[token])
		if target.ID == "" || !target.BelongsTo(r.Name) {
			return nil, nil, fmt.Errorf("surface token %q requires a readable target in the same registry", token)
		}
		if sc, repeated := repeatedScenario(target.Scenarios); repeated {
			return nil, nil, fmt.Errorf("surface token %q names scenario %q twice", token, sc)
		}
		mapping[token] = target
	}
	return raw, mapping, nil
}

// decodeSurfaceMap reads {"version":1,"refs":{…}} strictly: exactly the two
// keys, spelt in lower case, each once, version the integer 1, refs an object
// of strings without a repeated key, and nothing after the object. A token
// stream is used because encoding/json matches field names case-insensitively
// and lets a repeated key overwrite the first.
func decodeSurfaceMap(in io.Reader) (map[string]string, error) {
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("invalid surface mapping JSON: "+format, args...)
	}
	decoder := json.NewDecoder(in)
	start, err := decoder.Token()
	if err != nil {
		return nil, invalid("%v", err)
	}
	if start != json.Delim('{') {
		return nil, invalid("the mapping must be a JSON object")
	}
	var version int
	var refs surfaceMapEntries
	seen := map[string]bool{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, invalid("%v", err)
		}
		name, _ := key.(string)
		if seen[name] {
			return nil, invalid("key %q repeats", name)
		}
		seen[name] = true
		switch name {
		case "version":
			if err := decoder.Decode(&version); err != nil {
				return nil, invalid("version: %v", err)
			}
		case "refs":
			if err := decoder.Decode(&refs); err != nil {
				return nil, invalid("refs: %v", err)
			}
		default:
			return nil, invalid("unknown key %q; only \"version\" and \"refs\" are allowed", name)
		}
	}
	if _, err := decoder.Token(); err != nil {
		return nil, invalid("%v", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("surface mapping must contain a single JSON object")
	}
	if !seen["version"] || version != 1 || refs == nil {
		return nil, errors.New("surface mapping requires version 1 and a refs object")
	}
	return refs, nil
}

func repeatedScenario(scenarios []string) (string, bool) {
	named := map[string]bool{}
	for _, sc := range scenarios {
		if named[sc] {
			return sc, true
		}
		named[sc] = true
	}
	return "", false
}

// IsSurfaceMap reports whether path is the private mapping of this registry
// or of another registry the project declares. Source walks leave it out, so
// its location never appears in a corpus or snapshot.
func (r Registry) IsSurfaceMap(path string) bool {
	registries := []Registry{r}
	if r.config != nil {
		registries = append(registries, r.config.All()...)
	}
	clean := filepath.Clean(path)
	for _, reg := range registries {
		if reg.RecordsDir != "" && clean == reg.SurfaceMapPath() {
			return true
		}
	}
	return false
}

// Resolve attaches the private target without changing the source token or
// source location. An absent mapping leaves the ref unresolved.
func (m SurfaceMap) Resolve(ref SurfaceRef) SurfaceRef {
	if target, ok := m[ref.Token]; ok {
		ref.Registry = target.Registry
		ref.ID = target.ID
		ref.Scenarios = target.Scenarios
	}
	return ref
}

// NewSurfaceToken draws 128 bits from random, crypto/rand's Reader when nil,
// and renders them as a canonical opaque token.
func NewSurfaceToken(random io.Reader) (string, error) {
	if random == nil {
		random = rand.Reader
	}
	var value [16]byte
	if _, err := io.ReadFull(random, value[:]); err != nil {
		return "", fmt.Errorf("cannot draw a random surface token: %w", err)
	}
	return surfaceTokenPrefix + base64.RawURLEncoding.EncodeToString(value[:]), nil
}

// SurfaceRefEntry is one mapping entry added by AddSurfaceRef.
type SurfaceRefEntry struct {
	Token string `json:"token"`
	// Target is the entry as written to the mapping: the feature id and
	// scenario ids, without a registry prefix, since the mapping file belongs
	// to one registry.
	Target string `json:"target"`
	// Registry is the selected registry's name, empty for a project that
	// declares none.
	Registry string `json:"registry"`
	// Mapping is the mapping file, relative to the repository root.
	Mapping string `json:"mapping"`
}

// ResolveSurfaceTarget checks a readable target against the registry: it must
// follow [registry:]feature-id[#scenario-id[,scenario-id…]], belong to this
// registry, name a feature record and only scenarios that record declares,
// each once. It returns the target without a registry prefix.
func (r Registry) ResolveSurfaceTarget(target string) (string, error) {
	ref := parseSurfaceRef("", 0, target)
	if ref.ID == "" {
		return "", fmt.Errorf("target %q does not follow [registry:]feature-id[#scenario-id[,scenario-id…]]", target)
	}
	if !ref.BelongsTo(r.Name) {
		return "", fmt.Errorf("target %q names registry %q, but the mapping belongs to %q", target, ref.Registry, r.Name)
	}
	features, err := r.LoadFeatures()
	if err != nil {
		return "", err
	}
	var rec *Record
	for i := range features {
		if features[i].ID == ref.ID {
			rec = &features[i]
			break
		}
	}
	if rec == nil {
		return "", fmt.Errorf("target %q names feature %q, which has no record in %s", target, ref.ID, r.Rel(r.RecordsDir))
	}
	declared := map[string]bool{}
	for _, id := range rec.ContractScenarios() {
		declared[id] = true
	}
	named := map[string]bool{}
	for _, sc := range ref.Scenarios {
		if named[sc] {
			return "", fmt.Errorf("target %q names scenario %q twice", target, sc)
		}
		named[sc] = true
		if !declared[sc] {
			return "", fmt.Errorf("target %q names scenario %q, which is not one of %q's contract.scenarios (%s)",
				target, sc, ref.ID, strings.Join(rec.ContractScenarios(), ", "))
		}
	}
	if len(ref.Scenarios) == 0 {
		return ref.ID, nil
	}
	return ref.ID + "#" + strings.Join(ref.Scenarios, ","), nil
}

// AddSurfaceRef validates target, draws a token no entry uses yet and adds it
// to the registry's private mapping, creating the file when it is absent.
// Existing entries are kept as written; a target may carry several tokens. An
// unreadable or invalid mapping is left untouched and reported.
//
// @facet: registry/layout/surface-reference-tokens
// @facet-role: related
func (r Registry) AddSurfaceRef(target string, random io.Reader) (SurfaceRefEntry, error) {
	normalized, err := r.ResolveSurfaceTarget(target)
	if err != nil {
		return SurfaceRefEntry{}, err
	}
	path := r.SurfaceMapPath()
	// The records directory may be a symlink; the mapping itself may not.
	if info, err := os.Stat(r.RecordsDir); err != nil || !info.IsDir() {
		return SurfaceRefEntry{}, fmt.Errorf("records directory %s does not exist", r.Rel(r.RecordsDir))
	}
	// Two runs at once would each read the file and the later rename would
	// drop the other's entry, so the read-modify-write holds a lock. The lock
	// file lives outside the records directory, where it would otherwise be
	// committed or, ignored, stop the commit gate.
	lock, err := openSurfaceMapLock(path)
	if err != nil {
		return SurfaceRefEntry{}, err
	}
	defer lock.Close()
	defer filelock.Release(lock)

	// A new mapping is an ordinary registry file; a rewrite keeps the mode
	// its owner gave it.
	mode := os.FileMode(0o644)
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return SurfaceRefEntry{}, fmt.Errorf("%s must be a regular file", r.Rel(path))
		}
		mode = info.Mode().Perm()
	}
	// The whole file is validated; its entries are kept exactly as written.
	refs, _, err := r.loadSurfaceMap()
	if err != nil {
		return SurfaceRefEntry{}, fmt.Errorf("%s is invalid and was left unchanged: %w", r.Rel(path), err)
	}
	if refs == nil {
		refs = map[string]string{}
	}
	doc := struct {
		Version int               `json:"version"`
		Refs    map[string]string `json:"refs"`
	}{Version: 1, Refs: refs}

	// A collision of 128 random bits does not happen by chance; a source
	// that keeps repeating itself is broken and must not loop forever.
	var token string
	for attempt := 0; ; attempt++ {
		if attempt == 8 {
			return SurfaceRefEntry{}, errors.New("the random source keeps returning tokens the mapping already holds")
		}
		if token, err = NewSurfaceToken(random); err != nil {
			return SurfaceRefEntry{}, err
		}
		if _, taken := doc.Refs[token]; !taken {
			break
		}
	}
	doc.Refs[token] = normalized

	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	// encoding/json writes map keys sorted, so the file stays stable.
	if err := encoder.Encode(doc); err != nil {
		return SurfaceRefEntry{}, err
	}
	if err := writeSurfaceMap(path, out.Bytes(), mode); err != nil {
		return SurfaceRefEntry{}, err
	}
	return SurfaceRefEntry{Token: token, Target: normalized, Registry: r.Name, Mapping: r.Rel(path)}, nil
}

// writeSurfaceMap replaces the mapping through a temporary file and a rename,
// so an interrupted write cannot truncate it, and gives the result mode.
func writeSurfaceMap(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".facet-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// surfaceMapLockPath names the lock of one mapping: the SHA-256 of
// surfaceMapLockKey in the current user's lock directory. The lock therefore
// serializes only runs of the same user on the same machine.
func surfaceMapLockPath(mapping string) (string, error) {
	abs, err := filepath.Abs(mapping)
	if err != nil {
		return "", err
	}
	key, err := surfaceMapLockKey(abs)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(key))
	dir, err := lockdir.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, hex.EncodeToString(sum[:])[:32]+".lock"), nil
}

// surfaceMapPathKey is the absolute path of the mapping with the symlinks of
// its directory resolved, so every route through a symlink takes the same
// lock. On Windows, EvalSymlinks also replaces each name by its spelling on
// disk, so case variants of a path agree as well.
func surfaceMapPathKey(abs string) string {
	if dir, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		return filepath.Join(dir, filepath.Base(abs))
	}
	return abs
}

// openSurfaceMapLock opens and holds the lock of one mapping. The caller
// closes the file, which releases the lock. The lock file stays: removing it
// would let a waiter lock an unlinked file while a third run creates a new one.
func openSurfaceMapLock(mapping string) (*os.File, error) {
	path, err := surfaceMapLockPath(mapping)
	if err != nil {
		return nil, err
	}
	lock, err := lockdir.OpenFile(path)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), surfaceMapLockTimeout)
	defer cancel()
	if err := filelock.Acquire(ctx, lock); err != nil {
		lock.Close()
		return nil, fmt.Errorf("cannot lock %s: %w", mapping, err)
	}
	return lock, nil
}
