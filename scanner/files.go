package scanner

import (
	"fmt"
	"io"
	"os"
)

// readBounded opens relative to an OS-enforced root, so a concurrent symlink
// replacement cannot make source inspection read files outside the project.
func readBounded(root *os.Root, name string, limit int64) ([]byte, error) {
	// Check special files before opening: opening a FIFO could otherwise block.
	before, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	if before.Size() > limit {
		return nil, fmt.Errorf("source %s exceeds %d bytes", name, limit)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("source %s exceeds %d bytes", name, limit)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("source %s exceeds %d bytes", name, limit)
	}
	return data, nil
}
