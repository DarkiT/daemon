package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrepareRuntimeDirs(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	logs := filepath.Join(root, "logs")
	pid := filepath.Join(root, "run", "app.pid")
	c := &Config{
		Name:             "app",
		WorkingDirectory: work,
		Option: KeyValue{
			optionLogDirectory: logs,
			optionPIDFile:      pid,
		},
	}
	if err := c.prepareRuntimeDirs(); err != nil {
		t.Fatalf("prepareRuntimeDirs: %v", err)
	}
	for _, dir := range []string{work, logs, filepath.Dir(pid)} {
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			t.Fatalf("expected dir %s: %v", dir, err)
		}
	}
}

func TestShouldChownRuntimeDir(t *testing.T) {
	if shouldChownRuntimeDir("/var/log") {
		t.Fatal("must not chown /var/log")
	}
	if shouldChownRuntimeDir("/var/run") {
		t.Fatal("must not chown /var/run")
	}
	if shouldChownRuntimeDir("/tmp") {
		t.Fatal("must not chown /tmp")
	}
	if !shouldChownRuntimeDir("/var/lib/mysvc") {
		t.Fatal("should chown service-owned dir")
	}
}

func TestOpenInstallFileForce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unit")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err := openInstallFile(path, 0o644, false)
	if err == nil {
		t.Fatal("expected ErrAlreadyInstalled")
	}
	f, existed, err := openInstallFile(path, 0o644, true)
	if err != nil || !existed {
		t.Fatalf("force open: existed=%v err=%v", existed, err)
	}
	_, _ = f.WriteString("new")
	_ = f.Close()
	data, _ := os.ReadFile(path)
	if string(data) != "new" {
		t.Fatalf("overwrite failed: %q", data)
	}
}
