//go:build unix

package facet

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestRecordDiscoveryRefusesAFIFOWithoutOpeningIt(t *testing.T) {
	root := project(t, "")
	writeFile(t, filepath.Join(root, "docs/facets/features/app/main/ok.yaml"), recordBody("app/main/ok"))
	if err := syscall.Mkfifo(filepath.Join(root, "docs/facets/features/app/main/pipe.yaml"), 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := Open(root).LoadFeatures()
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrRecordFile) {
			t.Fatalf("a FIFO named like a record was not refused: %v", err)
		}
	case <-time.After(10 * time.Second):
		// Opening a FIFO for reading blocks until a writer appears; a loader
		// that still waits here has opened it.
		t.Fatal("loading blocked on a FIFO named like a record")
	}
}
