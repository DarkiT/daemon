//go:build linux

package service

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeInitctl(t *testing.T, dir, logFile string) {
	body := `#!/bin/sh
LOG="` + logFile + `"
case "$1" in
  --version)
    echo "initctl (upstart 1.12.1)"
    exit 0
    ;;
  status)
    status=${INITCTL_STATUS:-start/running}
    echo "$2 $status"
    if [ "$status" = "error" ]; then exit 1; else exit 0; fi
    ;;
  start|stop|restart)
    echo "$@" >> "$LOG"
    exit ${INITCTL_EXIT_CODE:-0}
    ;;
esac
exit 0
`
	writeExecutable(t, dir, "initctl", body)
}

func TestIsUpstart(t *testing.T) {
	tmp := t.TempDir()
	bridge := filepath.Join(tmp, "upstart-udev-bridge")
	if err := os.WriteFile(bridge, []byte(""), 0o644); err != nil {
		t.Fatalf("write bridge: %v", err)
	}
	initctlPath := filepath.Join(tmp, "initctl")
	if err := os.WriteFile(initctlPath, []byte(""), 0o755); err != nil {
		t.Fatalf("write initctl: %v", err)
	}
	oldBridge, oldInitctl, oldStat := upstartBridgeBin, upstartInitctl, upstartStat
	upstartBridgeBin, upstartInitctl = bridge, initctlPath
	upstartStat = os.Stat
	t.Cleanup(func() {
		upstartBridgeBin, upstartInitctl, upstartStat = oldBridge, oldInitctl, oldStat
	})

	if !isUpstart() {
		t.Fatalf("expected upstart detection true")
	}

	upstartBridgeBin = filepath.Join(tmp, "missing")
	upstartInitctl = filepath.Join(tmp, "missing2")
	if isUpstart() {
		t.Fatalf("expected false without binaries")
	}
}

func TestUpstartInstallAndStatus(t *testing.T) {
	mockRootInstall(t)
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	logFile := filepath.Join(tmp, "initctl.log")
	writeInitctl(t, binDir, logFile)

	oldEtc, oldInitctl, oldBridge, oldStat := upstartEtcDir, upstartInitctl, upstartBridgeBin, upstartStat
	upstartEtcDir = tmp
	upstartInitctl = filepath.Join(binDir, "initctl")
	upstartBridgeBin = filepath.Join(binDir, "upstart-udev-bridge")
	_ = os.WriteFile(upstartBridgeBin, []byte(""), 0o644)
	upstartStat = os.Stat
	t.Cleanup(func() {
		upstartEtcDir, upstartInitctl, upstartBridgeBin, upstartStat = oldEtc, oldInitctl, oldBridge, oldStat
	})

	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	_ = os.MkdirAll(filepath.Join(tmp, "init"), 0o755)

	opts := KeyValue{optionLogOutput: true, optionLogDirectory: filepath.Join(tmp, "logs")}
	cfg := &Config{Name: "upstartsvc", DisplayName: "Up", Option: opts}
	svcIface, err := newUpstartService(&stubInterface{}, "linux-upstart", cfg)
	if err != nil {
		t.Fatalf("newUpstartService err: %v", err)
	}
	svc := svcIface.(*upstart)

	if err := svc.Install(); err != nil {
		t.Fatalf("Install err: %v", err)
	}
	conf, _ := svc.configPath()
	content, _ := os.ReadFile(conf)
	if !strings.Contains(string(content), "exec") {
		t.Fatalf("expected exec line in config")
	}

	t.Setenv("INITCTL_STATUS", "start/running")
	st, err := svc.Status()
	if err != nil || st != StatusRunning {
		t.Fatalf("running expected, got %v err %v", st, err)
	}

	t.Setenv("INITCTL_STATUS", "stop/waiting")
	st, err = svc.Status()
	if err != nil || st != StatusStopped {
		t.Fatalf("stopped expected, got %v err %v", st, err)
	}

	t.Setenv("INITCTL_STATUS", "missing")
	st, err = svc.Status()
	if err == nil || st != StatusUnknown {
		t.Fatalf("not installed expected, got %v err %v", st, err)
	}

	if svc.String() == "" || svc.Platform() == "" {
		t.Fatalf("string/platform should not be empty")
	}

	savedSystem := system
	system = fakeSystem{name: "fake", detect: true, interactive: true}
	if _, err := svc.Logger(nil); err != nil {
		t.Fatalf("Logger err: %v", err)
	}
	system = savedSystem
	_, _ = svc.SystemLogger(nil)

	if err := svc.Uninstall(); err != nil {
		t.Fatalf("Uninstall err: %v", err)
	}
}

func TestUpstartRunStartStop(t *testing.T) {
	tmp := t.TempDir()
	writeInitctl(t, tmp, filepath.Join(tmp, "log"))
	t.Setenv("PATH", tmp+":"+os.Getenv("PATH"))

	oldEtc := upstartEtcDir
	upstartEtcDir = tmp
	t.Cleanup(func() { upstartEtcDir = oldEtc })
	_ = os.MkdirAll(filepath.Join(tmp, "init"), 0o755)

	opts := KeyValue{optionRunWait: func() {}}
	cfg := &Config{Name: "upstartsvc", Option: opts}
	svcIface, err := newUpstartService(&stubInterface{}, "linux-upstart", cfg)
	if err != nil {
		t.Fatalf("newUpstartService err: %v", err)
	}
	svc := svcIface.(*upstart)
	iface := &stubInterface{}
	svc.i = iface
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
}

func TestUpstartRunWithSignal(t *testing.T) {
	iface := &stubInterface{}
	cfg := &Config{Name: "upstartsvc"}
	svcIface, err := newUpstartService(iface, "linux-upstart", cfg)
	if err != nil {
		t.Fatalf("newUpstartService err: %v", err)
	}
	svc := svcIface.(*upstart)

	done := make(chan error, 1)
	go func() { done <- svc.Run() }()
	time.Sleep(50 * time.Millisecond)
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	if err := <-done; err != nil {
		t.Fatalf("Run err: %v", err)
	}
}
