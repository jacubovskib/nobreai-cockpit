//go:build windows

package resources

import (
	"io/fs"
	"path/filepath"
)

// measureDir soma o tamanho dos arquivos sob root no Windows, pulando
// symlinks (WalkDir não os segue) e diretórios em exclude.
func measureDir(root string, exclude []string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if path != root && d.IsDir() && excluded(path, exclude) {
			return fs.SkipDir
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
