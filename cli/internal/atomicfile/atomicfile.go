// Package atomicfile writes private files.
package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
)

// Write replaces the file in one step, so an interrupted write cannot damage it. Only the user can read the file.
func Write(path string, content []byte) error {
	// CreateTemp makes the file with mode 0600.
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name()) // Fails harmlessly after the rename.
	_, writeErr := temp.Write(content)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
