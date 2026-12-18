// Package fileutil provides resilient atomic file replacement, retrying short
// sharing violations that Windows antivirus and indexing can cause on rename.
package fileutil

import (
	"os"
	"path/filepath"
	"time"
)

// WriteAtomic writes data to a sibling temporary file and renames it over path.
func WriteAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	var err error
	wait := 10 * time.Millisecond
	for i := range 5 {
		if err = os.Rename(tmp, path); err == nil {
			return nil
		}
		if i < 4 {
			time.Sleep(wait)
			wait *= 2
		}
	}
	_ = os.Remove(tmp)
	return err
}
