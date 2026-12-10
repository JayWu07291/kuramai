package sync

import (
	"os"
	"path/filepath"

	"github.com/JayWu07291/kuramai/internal/atomicfile"
)

func writePrivateFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, data)
}
