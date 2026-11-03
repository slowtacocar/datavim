package editorassets

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed all:nvim
var files embed.FS

// Install extracts the bundled editor runtime once per content version.
func Install() (string, error) {
	hash := sha256.New()
	err := fs.WalkDir(files, "nvim", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		hash.Write([]byte(path))
		hash.Write(data)
		return nil
	})
	if err != nil {
		return "", err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	parent := filepath.Join(cache, "datavim")
	if err = os.MkdirAll(parent, 0755); err != nil {
		return "", err
	}
	target := filepath.Join(parent, fmt.Sprintf("nvim-%x", hash.Sum(nil)[:8]))
	if _, err = os.Stat(filepath.Join(target, "nvim/init.lua")); err == nil {
		return filepath.Join(target, "nvim/init.lua"), nil
	}
	tmp, err := os.MkdirTemp(parent, ".runtime-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	err = fs.WalkDir(files, "nvim", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dest := filepath.Join(tmp, filepath.FromSlash(path))
		if entry.IsDir() {
			return os.MkdirAll(dest, 0755)
		}
		data, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, data, 0644)
	})
	if err != nil {
		return "", err
	}
	if err = os.Rename(tmp, target); err != nil {
		if _, check := os.Stat(filepath.Join(target, "nvim/init.lua")); check != nil {
			return "", err
		}
	}
	return filepath.Join(target, "nvim/init.lua"), nil
}
