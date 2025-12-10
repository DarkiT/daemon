package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExecPath(t *testing.T) {
	cfg := &Config{Executable: "./testbin"}
	path, err := cfg.execPath()
	if err != nil {
		t.Fatalf("execPath err: %v", err)
	}
	if !filepath.IsAbs(path) {
		t.Fatalf("execPath should return absolute path, got %s", path)
	}

	cfg2 := &Config{}
	path2, err := cfg2.execPath()
	if err != nil {
		t.Fatalf("execPath default err: %v", err)
	}
	if path2 == "" {
		t.Fatalf("expected non-empty executable path")
	}
	if _, err := os.Stat(path2); err != nil {
		t.Fatalf("current executable path should exist: %v", err)
	}
}
