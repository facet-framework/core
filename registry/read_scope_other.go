//go:build !unix

package facet

import "os"

func openScopedFile(root *os.Root, rel string) (*os.File, error) {
	return root.Open(rel)
}
