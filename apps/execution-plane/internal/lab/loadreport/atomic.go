package loadreport

import (
	"fmt"
	"os"
	"path/filepath"
)

// WriteFileAtomic writes data to path atomically: it creates the parent
// directory if needed, writes to a unique temporary file in the same directory,
// fsyncs the file, renames it over the destination and fsyncs the directory, so
// a crash or concurrent reader can never observe a partially-written report.
// An existing destination is replaced atomically by the rename.
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("loadreport: mkdir %q: %w", dir, err)
		}
	}
	tmp, err := os.CreateTemp(dir, ".lab-report-*.tmp")
	if err != nil {
		return fmt.Errorf("loadreport: create temp: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("loadreport: write temp: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("loadreport: sync temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("loadreport: close temp: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return fmt.Errorf("loadreport: rename: %w", err)
	}
	// Fsync the directory so the rename is durable. Opening, syncing or closing
	// the directory is part of the durability contract and must not be silently
	// ignored after a successful rename.
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("loadreport: open report directory for sync: %w", err)
	}
	if err := d.Sync(); err != nil {
		_ = d.Close()
		return fmt.Errorf("loadreport: sync report directory: %w", err)
	}
	if err := d.Close(); err != nil {
		return fmt.Errorf("loadreport: close report directory: %w", err)
	}
	return nil
}
