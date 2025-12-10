//go:build linux

package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxSystemInteractive(t *testing.T) {
	ls := linuxSystemService{name: "test", detect: func() bool { return true }, interactive: func() bool { return false }, new: nil}
	if ls.Interactive() {
		t.Fatalf("expected Interactive false")
	}
}

func TestBinaryName(t *testing.T) {
	name, err := binaryName(os.Getpid())
	if err != nil {
		t.Fatalf("binaryName err: %v", err)
	}
	if name == "" {
		t.Fatalf("expected non-empty binary name")
	}
}

func TestIsInteractiveInContainer(t *testing.T) {
	tmp := t.TempDir()
	oldCgroup, oldMount, oldDocker := cgroupFile, mountInfoFile, dockerEnvFile
	defer func() { cgroupFile, mountInfoFile, dockerEnvFile = oldCgroup, oldMount, oldDocker }()

	cgroupFile = filepath.Join(tmp, "cgroup")
	mountInfoFile = filepath.Join(tmp, "mountinfo")
	dockerEnvFile = filepath.Join(tmp, ".dockerenv")
	_ = os.WriteFile(cgroupFile, []byte("1:cpu:/docker"), 0o644)
	_ = os.WriteFile(mountInfoFile, []byte("/docker/containers"), 0o644)
	_ = os.WriteFile(dockerEnvFile, []byte(""), 0o644)

	interactive, err := isInteractive()
	if err != nil {
		t.Fatalf("isInteractive err: %v", err)
	}
	if !interactive {
		t.Fatalf("expected interactive in container scenario")
	}
}

func TestIsInContainerError(t *testing.T) {
	old := cgroupFile
	oldDocker := dockerEnvFile
	defer func() { cgroupFile, dockerEnvFile = old, oldDocker }()
	dockerEnvFile = "/tmp/non-existent-dockerenv"
	cgroupFile = "/non-existent-path"
	if _, err := isInContainer(); err == nil {
		t.Fatalf("expected error on missing cgroup file")
	}
}
