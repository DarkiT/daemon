//go:build linux

package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeServiceCommand(t *testing.T, dir, logFile string) {
	body := `#!/bin/sh
LOG="` + logFile + `"
name=$1
action=$2
if [ "$action" = "status" ]; then
  status=${SERVICE_STATUS:-Running}
  echo "$status"
  if [ "$status" = "error" ]; then exit 1; else exit 0; fi
fi
echo "$name $action" >> "$LOG"
exit 0
`
	writeExecutable(t, dir, "service", body)
}

func newSysvServiceForTest(t *testing.T, opts KeyValue) *sysv {
	cfg := &Config{Name: "sysvt", DisplayName: "SysV", Option: opts}
	svc, err := newSystemVService(&stubInterface{}, "linux-systemv", cfg)
	if err != nil {
		t.Fatalf("newSystemVService err: %v", err)
	}
	return svc.(*sysv)
}

func TestSysvUserServiceRejected(t *testing.T) {
	opts := KeyValue{optionUserService: true}
	_, err := newSystemVService(
		&stubInterface{},
		"linux-systemv",
		&Config{Name: "bad", Option: opts},
	)
	if !errors.Is(err, errNoUserServiceSystemV) {
		t.Fatalf("expected user service rejection, got %v", err)
	}
}

func TestSysvInstallAndStatus(t *testing.T) {
	mockRootInstall(t)
	tmp := t.TempDir()
	logDir := filepath.Join(tmp, "logs")
	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	logFile := filepath.Join(tmp, "service.log")
	writeServiceCommand(t, binDir, logFile)
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))

	// prepare fake /etc tree
	sysvEtcDir = tmp
	t.Cleanup(func() { sysvEtcDir = "/etc" })
	for _, lvl := range []string{"0", "1", "2", "3", "4", "5", "6"} {
		if err := os.MkdirAll(filepath.Join(tmp, "rc"+lvl+".d"), 0o755); err != nil {
			t.Fatalf("mkdir rc%s: %v", lvl, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(tmp, sysvInitDirName), 0o755); err != nil {
		t.Fatalf("mkdir init.d: %v", err)
	}

	opts := KeyValue{optionLogOutput: true, optionLogDirectory: logDir}
	svc := newSysvServiceForTest(t, opts)

	if err := svc.Install(); err != nil {
		t.Fatalf("Install err: %v", err)
	}

	confPath, _ := svc.configPath()
	info, err := os.Stat(confPath)
	if err != nil || info.Mode()&0o111 == 0 {
		t.Fatalf("config not executable: %v %v", info, err)
	}

	// check symlink created for start level
	startLink := filepath.Join(tmp, "rc2.d", sysvStartPrefix+svc.Name)
	if _, err := os.Lstat(startLink); err != nil {
		t.Fatalf("expected start symlink, got %v", err)
	}

	// Status running
	t.Setenv("SERVICE_STATUS", "Running")
	st, err := svc.Status()
	if err != nil || st != StatusRunning {
		t.Fatalf("status running expected, got %v err %v", st, err)
	}

	t.Setenv("SERVICE_STATUS", "Stopped")
	st, err = svc.Status()
	if err != nil || st != StatusStopped {
		t.Fatalf("status stopped expected, got %v err %v", st, err)
	}

	t.Setenv("SERVICE_STATUS", "Unknown")
	st, err = svc.Status()
	if !errors.Is(err, ErrNotInstalled) || st != StatusUnknown {
		t.Fatalf("expected not installed, got %v err %v", st, err)
	}

	if svc.String() == "" || svc.Platform() == "" {
		t.Fatalf("String/Platform should return values")
	}

	savedSystem := system
	system = fakeSystem{name: "fake", detect: true, interactive: true}
	if _, err := svc.Logger(nil); err != nil {
		t.Fatalf("Logger err: %v", err)
	}
	system = savedSystem
	_, _ = svc.SystemLogger(nil) // may return error depending on syslog availability

	if err := svc.Install(); !errors.Is(err, ErrAlreadyInstalled) {
		t.Fatalf("second install without Force: %v", err)
	}
	svc.Force = true
	if err := svc.Install(); err != nil {
		t.Fatalf("force install: %v", err)
	}

	if err := svc.Uninstall(); err != nil {
		t.Fatalf("Uninstall err: %v", err)
	}
	if _, err := os.Stat(confPath); !os.IsNotExist(err) {
		t.Fatalf("config should be removed after uninstall")
	}
}

func TestSysvRunAndRestart(t *testing.T) {
	tmp := t.TempDir()
	logFile := filepath.Join(tmp, "service.log")
	writeServiceCommand(t, tmp, logFile)
	t.Setenv("PATH", tmp+":"+os.Getenv("PATH"))
	sysvEtcDir = tmp
	t.Cleanup(func() { sysvEtcDir = "/etc" })
	_ = os.MkdirAll(filepath.Join(tmp, sysvInitDirName), 0o755)

	opts := KeyValue{}
	svc := newSysvServiceForTest(t, opts)

	iface := &stubInterface{}
	svc.i = iface
	opts[optionRunWait] = func() {} // quick return
	svc.Config.Option = opts

	if err := svc.Run(); err != nil {
		t.Fatalf("Run err: %v", err)
	}
	if iface.startN != 1 || iface.stopN != 1 {
		t.Fatalf("expected start/stop once, got %d/%d", iface.startN, iface.stopN)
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

	data, _ := os.ReadFile(logFile)
	if !strings.Contains(string(data), "sysvt start") || !strings.Contains(string(data), "sysvt stop") {
		t.Fatalf("expected start/stop logged, got %s", string(data))
	}
}
