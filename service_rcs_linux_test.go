//go:build linux

package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestIsRCS(t *testing.T) {
	tmp := t.TempDir()
	rcsEtcDir = tmp
	defer func() { rcsEtcDir = "/etc" }()
	_ = os.MkdirAll(filepath.Join(tmp, rcsInitDir), 0o755)
	_ = os.WriteFile(filepath.Join(tmp, rcsInitDir, "rcS"), []byte(""), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "inittab"), []byte("::sysinit: something rcS"), 0o644)
	rcsLookPath = func(string) (string, error) { return "", os.ErrNotExist }
	if !isRCS() {
		t.Fatalf("expected isRCS true")
	}
	_ = os.Remove(filepath.Join(tmp, rcsInitDir, "rcS"))
	if isRCS() {
		t.Fatalf("expected false when rcS missing")
	}
}

func TestRCSLifecycle(t *testing.T) {
	mockRootInstall(t)
	tmp := t.TempDir()
	rcsEtcDir = tmp
	defer func() { rcsEtcDir = "/etc" }()
	rcsLookPath = func(string) (string, error) { return "", os.ErrNotExist }
	defer func() { rcsLookPath = exec.LookPath }()
	_ = os.MkdirAll(filepath.Join(tmp, rcsInitDir), 0o755)
	_ = os.MkdirAll(filepath.Join(tmp, rcsRcDir), 0o755)
	logDir := filepath.Join(tmp, "logs")
	_ = os.MkdirAll(logDir, 0o755)

	opts := KeyValue{optionLogDirectory: logDir, optionRCSScript: `#!/bin/sh
echo "$@" >> {{.LogDirectory}}/rcs.log
if [ "$1" = "status" ]; then
  if [ "${RCS_STATUS:-Running}" = "Running" ]; then
    echo "Running"
  else
    echo "Stopped"
  fi
fi
exit 0
`}
	cfg := &Config{Name: "rcssvc", DisplayName: "rcs", Option: opts}
	svcIface, err := newRCSService(&stubInterface{}, "linux-rcs", cfg)
	if err != nil {
		t.Fatalf("newRCSService err: %v", err)
	}
	svc := svcIface.(*rcs)

	if err := svc.Install(); err != nil {
		t.Fatalf("Install err: %v", err)
	}
	conf, _ := svc.configPath()
	if _, err := os.Stat(conf); err != nil {
		t.Fatalf("config missing: %v", err)
	}

	st, err := svc.Status()
	if err != nil || st != StatusRunning {
		t.Fatalf("running expected, got %v err %v", st, err)
	}
	t.Setenv("RCS_STATUS", "Stopped")
	st, err = svc.Status()
	if err != nil || st != StatusStopped {
		t.Fatalf("stopped expected, got %v err %v", st, err)
	}

	if err := svc.Start(); err != nil {
		t.Fatalf("Start err: %v", err)
	}
	if err := svc.Stop(); err != nil {
		t.Fatalf("Stop err: %v", err)
	}
	if err := svc.Restart(); err != nil {
		t.Fatalf("Restart err: %v", err)
	}

	if svc.String() == "" || svc.Platform() == "" {
		t.Fatalf("string/platform should not be empty")
	}

	opts[optionRunWait] = func() {}
	svc.Config.Option = opts
	iface := &stubInterface{}
	svc.i = iface
	if err := svc.Run(); err != nil {
		t.Fatalf("Run err: %v", err)
	}

	savedSystem := system
	system = fakeSystem{name: "fake", detect: true, interactive: true}
	_, _ = svc.Logger(nil)
	system = savedSystem
	_, _ = svc.SystemLogger(nil)

	if err := svc.Uninstall(); err != nil {
		t.Fatalf("Uninstall err: %v", err)
	}
	if _, err := os.Stat(conf); !os.IsNotExist(err) {
		t.Fatalf("config should be removed")
	}

	data, _ := os.ReadFile(filepath.Join(logDir, "rcs.log"))
	if !strings.Contains(string(data), "start") || !strings.Contains(string(data), "stop") {
		t.Fatalf("log missing operations: %s", string(data))
	}
}

func TestRCSRunWithSignal(t *testing.T) {
	iface := &stubInterface{}
	cfg := &Config{Name: "rcssvc"}
	svcIface, err := newRCSService(iface, "linux-rcs", cfg)
	if err != nil {
		t.Fatalf("newRCSService err: %v", err)
	}
	svc := svcIface.(*rcs)

	done := make(chan error, 1)
	go func() { done <- svc.Run() }()
	time.Sleep(50 * time.Millisecond)
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	if err := <-done; err != nil {
		t.Fatalf("Run err: %v", err)
	}
}

func TestRCSInstallUninstallErrors(t *testing.T) {
	tmp := t.TempDir()
	rcsEtcDir = tmp
	defer func() { rcsEtcDir = "/etc" }()
	_ = os.MkdirAll(filepath.Join(tmp, rcsInitDir), 0o755)
	_ = os.MkdirAll(filepath.Join(tmp, rcsRcDir), 0o755)

	cfg := &Config{Name: "rcssvc"}
	svcIface, err := newRCSService(&stubInterface{}, "linux-rcs", cfg)
	if err != nil {
		t.Fatalf("newRCSService err: %v", err)
	}
	svc := svcIface.(*rcs)

	conf, _ := svc.configPath()
	_ = os.WriteFile(conf, []byte("exists"), 0o644)
	if err := svc.Install(); err == nil {
		t.Fatalf("expected error for existing config")
	}

	_ = os.Remove(conf)
	if err := svc.Uninstall(); err == nil {
		t.Fatalf("expected uninstall error for missing file")
	}
}
