package coreupdate

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/facet-framework/core/pkg/filelock"
)

// ClaimCheck reserves an attempt across processes before contacting GitHub.
// Failed or interrupted requests count as attempts and respect the interval.
func ClaimCheck(ctx context.Context, path string, interval time.Duration) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false, err
	}
	defer file.Close()
	if err := filelock.Acquire(ctx, file); err != nil {
		return false, err
	}
	defer filelock.Release(file)

	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	now := time.Now()
	if info.Size() > 0 && !now.Before(info.ModTime()) && now.Sub(info.ModTime()) < interval {
		return false, nil
	}
	_, err = file.WriteAt([]byte{1}, 0)
	return err == nil, err
}
