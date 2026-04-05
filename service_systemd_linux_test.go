//go:build linux

package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func withSystemdDetection(t *testing.T, runExists bool, comm string, look map[string]error) {
	oldRun, oldComm, oldStat, oldRead, oldLook := systemdRunPath, procOneCommPath, statFile, readFile, lookPath
	t.Cleanup(func() {
		systemdRunPath, procOneCommPath, statFile, readFile, lookPath = oldRun, oldComm, oldStat, oldRead, oldLook
	})

	tmp := t.TempDir()
	procPath := filepath.Join(tmp, "proc", "1")
	if err := os.MkdirAll(procPath, 0o755); err != nil {
		t.Fatalf("mkdir proc path: %v", err)
	}
	commPath := filepath.Join(procPath, "comm")
	if err := os.WriteFile(commPath, []byte(comm), 0o644); err != nil {
		t.Fatalf("write comm: %v", err)
	}
	procOneCommPath = commPath
	statFile = os.Stat
	readFile = os.ReadFile

	if runExists {
		runPath := filepath.Join(tmp, "run", "systemd", "system")
		if err := os.MkdirAll(runPath, 0o755); err != nil {
			t.Fatalf("mkdir run: %v", err)
		}
		systemdRunPath = runPath
	} else {
		systemdRunPath = filepath.Join(tmp, "run", "systemd", "system")
	}

	lookPath = func(name string) (string, error) {
		if err, ok := look[name]; ok {
			return "", err
		}
		return "/usr/bin/" + name, nil
	}
}

func TestIsSystemd(t *testing.T) {
	withSystemdDetection(t, true, "systemd\n", map[string]error{})
	if !isSystemd() {
		t.Fatalf("expected systemd when run path present and comm=systemd")
	}

	withSystemdDetection(t, true, "init\n", map[string]error{})
	if isSystemd() {
		t.Fatalf("expected false when PID1 not systemd")
	}

	withSystemdDetection(t, false, "systemd\n", map[string]error{"rpm-ostree": nil})
	if !isSystemd() {
		t.Fatalf("rpm-ostree presence should trigger systemd when PID1 is systemd")
	}

	withSystemdDetection(t, false, "bash\n", map[string]error{"systemctl": nil})
	if isSystemd() {
		t.Fatalf("should be false when systemctl present but PID1 not systemd")
	}
}

func setupFakeSystemctl(t *testing.T, dir, logFile string) {
	body := `#!/bin/sh
LOGFILE="` + logFile + `"
case "$1" in
  --version)
    echo "systemd 250 (test)"
    exit 0
    ;;
  is-active)
    status=${SYSTEMCTL_STATUS:-active}
    case "$status" in
      active)
        echo "active (running)"
        exit 0
        ;;
      inactive)
        echo "inactive (dead)"
        exit 3
        ;;
      activating)
        echo "activating"
        exit 0
        ;;
      failed)
        echo "failed"
        exit 3
        ;;
      *)
        echo "unknown"
        exit 1
        ;;
    esac
    ;;
  list-unit-files)
    if [ -n "${SYSTEMCTL_UNIT_OUTPUT:-}" ]; then
      printf "%s\n" "$SYSTEMCTL_UNIT_OUTPUT"
      exit 0
    fi
    if [ "${SYSTEMCTL_UNIT_PRESENT:-1}" = "1" ]; then
      echo "$4"
    fi
    exit 0
    ;;
  *)
    echo "$@" >> "$LOGFILE"
    exit ${SYSTEMCTL_EXIT_CODE:-0}
    ;;
esac
`
	writeExecutable(t, dir, "systemctl", body)
}

func newSystemdSvc(t *testing.T, opts KeyValue) *systemd {
	cfg := &Config{Name: "testsvc", DisplayName: "TestSvc", Description: "desc", Option: opts}
	svc, err := newSystemdService(&stubInterface{}, "linux-systemd", cfg)
	if err != nil {
		t.Fatalf("newSystemdService err: %v", err)
	}
	return svc.(*systemd)
}

func TestSystemdInstallAndRunActions(t *testing.T) {
	tmp := t.TempDir()
	logFile := filepath.Join(tmp, "systemctl.log")
	setupFakeSystemctl(t, tmp, logFile)
	t.Setenv("PATH", tmp+":"+os.Getenv("PATH"))
	t.Setenv("SYSTEMCTL_STATUS", "active")
	t.Setenv("SYSTEMCTL_UNIT_PRESENT", "1")
	t.Setenv("SYSTEMCTL_EXIT_CODE", "0")
	t.Setenv("HOME", tmp)

	opts := KeyValue{
		optionUserService:  true,
		optionLogOutput:    true,
		optionLogDirectory: filepath.Join(tmp, "logs"),
	}
	svc := newSystemdSvc(t, opts)

	if err := svc.Install(); err != nil {
		t.Fatalf("Install err: %v", err)
	}

	if svc.String() == "" || svc.Platform() == "" {
		t.Fatalf("string/platform should not be empty")
	}

	savedSystem := system
	system = fakeSystem{name: "fake", detect: true, interactive: true}
	_, _ = svc.Logger(nil)
	system = savedSystem
	_, _ = svc.SystemLogger(nil)

	conf := filepath.Join(tmp, ".config", "systemd", "user", svc.unitName())
	content, err := os.ReadFile(conf)
	if err != nil {
		t.Fatalf("read conf: %v", err)
	}
	if !strings.Contains(string(content), "ExecStart") {
		t.Fatalf("expected ExecStart in config")
	}

	logContent, _ := os.ReadFile(logFile)
	if !strings.Contains(string(logContent), "enable --user "+svc.unitName()) {
		t.Fatalf("expected enable command logged, got %s", string(logContent))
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

	stat, err := svc.Status()
	if err != nil || stat != StatusRunning {
		t.Fatalf("status running expected, got %v err %v", stat, err)
	}

	t.Setenv("SYSTEMCTL_STATUS", "inactive")
	t.Setenv("SYSTEMCTL_UNIT_PRESENT", "1")
	stat, err = svc.Status()
	if err != nil || stat != StatusStopped {
		t.Fatalf("status stopped expected, got %v err %v", stat, err)
	}

	t.Setenv("SYSTEMCTL_STATUS", "inactive")
	t.Setenv("SYSTEMCTL_UNIT_PRESENT", "0")
	stat, err = svc.Status()
	if !errors.Is(err, ErrNotInstalled) || stat != StatusUnknown {
		t.Fatalf("expected not installed, got %v err %v", stat, err)
	}

	t.Setenv("SYSTEMCTL_STATUS", "failed")
	if _, err = svc.Status(); err == nil {
		t.Fatalf("expected failure state error")
	}

	if err := svc.Uninstall(); err != nil {
		t.Fatalf("Uninstall err: %v", err)
	}
}

func TestSystemdStatusDoesNotMatchSubstringUnit(t *testing.T) {
	tmp := t.TempDir()
	setupFakeSystemctl(t, tmp, filepath.Join(tmp, "systemctl.log"))
	t.Setenv("PATH", tmp+":"+os.Getenv("PATH"))
	t.Setenv("HOME", tmp)
	t.Setenv("SYSTEMCTL_STATUS", "inactive")
	t.Setenv("SYSTEMCTL_UNIT_OUTPUT", "testsvc-helper.service enabled")

	svc := newSystemdSvc(t, KeyValue{optionUserService: true})
	stat, err := svc.Status()
	if !errors.Is(err, ErrNotInstalled) || stat != StatusUnknown {
		t.Fatalf("expected not installed for substring-only match, got %v err %v", stat, err)
	}
}

func TestSystemdRun(t *testing.T) {
	tmp := t.TempDir()
	setupFakeSystemctl(t, tmp, filepath.Join(tmp, "log"))
	t.Setenv("PATH", tmp+":"+os.Getenv("PATH"))
	t.Setenv("HOME", tmp)

	done := make(chan struct{})
	opts := KeyValue{optionUserService: true, optionRunWait: func() { close(done) }}
	iface := &stubInterface{}
	svc := newSystemdSvc(t, opts)
	svc.i = iface

	if err := svc.Run(); err != nil {
		t.Fatalf("Run err: %v", err)
	}
	<-done
	if iface.startN != 1 || iface.stopN != 1 {
		t.Fatalf("expected start/stop once, got %d/%d", iface.startN, iface.stopN)
	}
}

func TestSystemdRunWithSignal(t *testing.T) {
	opts := KeyValue{}
	svc := newSystemdSvc(t, opts)
	iface := &stubInterface{}
	svc.i = iface

	done := make(chan error, 1)
	go func() { done <- svc.Run() }()
	time.Sleep(50 * time.Millisecond)
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	if err := <-done; err != nil {
		t.Fatalf("Run err: %v", err)
	}
}

func TestSystemdConfigPathSystem(t *testing.T) {
	svc := newSystemdSvc(t, KeyValue{})
	cp, err := svc.configPath()
	if err != nil {
		t.Fatalf("configPath err: %v", err)
	}
	if !strings.Contains(cp, "/etc/systemd/system") {
		t.Fatalf("unexpected system config path: %s", cp)
	}
}
