package credentials

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func ensureManifest(configDir string) (string, error) {
	path := filepath.Join(configDir, "secretspec.toml")
	if _, err := os.Lstat(path); err == nil {
		return path, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("inspect Secretspec manifest %q: %w", path, err)
	}
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return "", fmt.Errorf("create Carbon config directory: %w", err)
	}

	file, err := os.CreateTemp(configDir, ".secretspec-*.toml")
	if err != nil {
		return "", fmt.Errorf("prepare Secretspec manifest %q: %w", path, err)
	}
	defer os.Remove(file.Name())

	_, writeErr := file.Write(manifest)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", fmt.Errorf("write Secretspec manifest %q: %w", path, err)
	}
	// Publish the whole template without replacing a user or concurrent writer's file.
	if err := os.Link(file.Name(), path); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("create Secretspec manifest %q: %w", path, err)
	}
	return path, nil
}
