//go:build unix

package resources

import (
	"io/fs"
	"path/filepath"
	"syscall"
)

// measureDir soma os blocos alocados sob root, como o du: não segue
// symlinks, não sai do sistema de arquivos de root, conta cada hardlink uma
// vez e pula os diretórios de exclude. Erros de leitura são ignorados.
func measureDir(root string, exclude []string) int64 {
	var rootDev uint64
	var total int64
	seen := map[[2]uint64]bool{}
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
		info, err := d.Info()
		if err != nil {
			return nil
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			total += info.Size()
			return nil
		}
		if path == root {
			rootDev = uint64(st.Dev)
		} else if d.IsDir() && uint64(st.Dev) != rootDev {
			return fs.SkipDir
		}
		if st.Nlink > 1 && !d.IsDir() {
			k := [2]uint64{uint64(st.Dev), uint64(st.Ino)}
			if seen[k] {
				return nil
			}
			seen[k] = true
		}
		total += st.Blocks * 512
		return nil
	})
	return total
}
