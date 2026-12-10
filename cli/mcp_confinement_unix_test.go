//go:build unix

package cli

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/facet-framework/core/registry"
)

func TestAnchorResolveRefusesAFIFOWithoutOpeningIt(t *testing.T) {
	root, _ := confinedProject(t)
	if err := syscall.Mkfifo(filepath.Join(root, "pipe.go"), 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := anchorResolve(context.Background(), facet.OpenSet(root), resolveInput{Path: "pipe.go"})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("anchor_resolve answered for a FIFO")
		}
	case <-time.After(10 * time.Second):
		// Opening a FIFO for reading blocks until a writer appears.
		t.Fatal("anchor_resolve blocked on a FIFO")
	}
}
