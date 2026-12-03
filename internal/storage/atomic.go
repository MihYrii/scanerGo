package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// AtomicWriteFile writes data to path using a temporary file in the same
// directory, fsync, and rename. The temporary file is removed on failure.
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("storage: create dir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("storage: create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		return fmt.Errorf("storage: chmod temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("storage: write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("storage: sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("storage: close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("storage: rename temp file: %w", err)
	}
	cleanup = false

	// Persist the directory entry. Windows does not support fsync on
	// directories; the target platform is Linux, so failures there are real.
	d, err := os.Open(dir)
	if err == nil {
		syncErr := d.Sync()
		closeErr := d.Close()
		if syncErr != nil && runtime.GOOS != "windows" {
			return fmt.Errorf("storage: sync dir: %w", syncErr)
		}
		if closeErr != nil {
			return fmt.Errorf("storage: close dir: %w", closeErr)
		}
	}
	return nil
}

// ReadFileIfExists is a small helper used by profile loading.
func ReadFileIfExists(path string) ([]byte, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return raw, true, nil
}
