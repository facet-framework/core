//go:build unix

package facet

import (
	"os"
	"syscall"
)

func openScopedFile(root *os.Root, rel string) (*os.File, error) {
	return root.OpenFile(rel, syscall.O_RDONLY|syscall.O_NONBLOCK, 0)
}
