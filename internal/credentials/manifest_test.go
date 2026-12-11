package credentials

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureManifestSeedsCarbonConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "carbon")
	path, err := ensureManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "secretspec.toml"); path != want {
		t.Fatalf("got manifest path %q, want %q", path, want)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(content, manifest) {
		t.Fatal("the generated manifest differs from the bundled template")
	}
}

func TestEnsureManifestPreservesUserFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secretspec.toml")
	custom := []byte("[providers]\nlocal = \"env://\"\n")
	if err := os.WriteFile(path, custom, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureManifest(dir); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(content, custom) {
		t.Fatal("the user's existing manifest was changed")
	}
}
