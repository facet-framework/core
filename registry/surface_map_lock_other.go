//go:build !unix

package facet

// surfaceMapLockKey is the resolved path of the mapping; see
// surfaceMapPathKey for why case variants agree on Windows.
func surfaceMapLockKey(abs string) (string, error) {
	return surfaceMapPathKey(abs), nil
}
