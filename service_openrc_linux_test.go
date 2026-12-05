//go:build linux

package service

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeRCService(t *testing.T, dir, logFile string) {
	body := `#!/bin/sh
LOG="` + logFile + `"
if [ "$1" = "--resolve" ]; then
  if [ "${RC_RESOLVE:-0}" = "1" ]; then exit 1; else exit 0; fi
fi
name=$1
action=$2
if [ "$action" = "status" ]; then
  status=${RC_STATUS:-running}
  case "$status" in
    running)
      echo "running"
      exit 0
      ;;
    stopped)
      echo "stopped"
      exit 3
      ;;
    error)
      echo "err"
      exit 1
      ;;
  esac
fi
echo "$name $action" >> "$LOG"
exit 0
`
	writeExecutable(t, dir, "rc-service", body)
}

func writeRCUpdate(t *testing.T, dir, logFile string) {
	body := `#!/bin/sh
echo "$@" >> "` + logFile + `"
exit 0
`
	writeExecutable(t, dir, "rc-update", body)
}

func TestIsOpenRC(t *testing.T) {
	oldLook, oldEtc := openrcLookPath, openrcEtcDir
	t.Cleanup(func() {
		openrcLookPath, openrcEtcDir = oldLook, oldEtc
	})

	tmp := t.TempDir()
	openrcEtcDir = tmp
	inittab := filepath.Join(tmp, "inittab")
	if err := os.WriteFile(inittab, []byte("::sysinit:/sbin/openrc sysinit"), 0o644); err != nil {
		t.Fatalf("write inittab: %v", err)
	}
	openrcLookPath = func(string) (string, error) { return "/sbin/openrc-init", nil }
	if !isOpenRC() {
		t.Fatalf("expected isOpenRC true")
	}
	openrcLookPath = func(string) (string, error) { return "", os.ErrNotExist }
	_ = os.WriteFile(inittab, []byte(""), 0o644)
	if isOpenRC() {
		t.Fatalf("expected isOpenRC false when binaries missing")
	}
}

func TestOpenRCInstallStatusLifecycle(t *testing.T) {
	mockRootInstall(t)
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	_ = os.MkdirAll(binDir, 0o755)
	logFile := filepath.Join(tmp, "rc-service.log")
	updateLog := filepath.Join(tmp, "rc-update.log")
	writeRCService(t, binDir, logFile)
	writeRCUpdate(t, binDir, updateLog)
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))

	oldEtc := openrcEtcDir
	openrcEtcDir = tmp
	t.Cleanup(func() { openrcEtcDir = oldEtc })
	_ = os.MkdirAll(filepath.Join(tmp, openrcInitDir), 0o755)

	opts := KeyValue{optionLogDirectory: filepath.Join(tmp, "logs")}
	cfg := &Config{Name: "openrcsvc", DisplayName: "OpenRC", Option: opts}
	svcIface, err := newOpenRCService(&stubInterface{}, "linux-openrc", cfg)
	if err != nil {
		t.Fatalf("newOpenRCService err: %v", err)
	}
	svc := svcIface.(*openrc)

	if err := svc.Install(); err != nil {
		t.Fatalf("Install err: %v", err)
	}
	conf, _ := svc.configPath()
	if _, err := os.Stat(conf); err != nil {
		t.Fatalf("config missing: %v", err)
	}

	// running
	st, err := svc.Status()
	if err != nil || st != StatusRunning {
		t.Fatalf("running expected, got %v err %v", st, err)
	}
	// stopped
	t.Setenv("RC_STATUS", "stopped")
	st, err = svc.Status()
	if err != nil || st != StatusStopped {
		t.Fatalf("stopped expected, got %v err %v", st, err)
	}
	// not installed
	t.Setenv("RC_RESOLVE", "1")
	st, err = svc.Status()
	if err == nil || st != StatusUnknown {
		t.Fatalf("expected not installed, got %v err %v", st, err)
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

	if err := svc.Uninstall(); err != nil {
		t.Fatalf("Uninstall err: %v", err)
	}
	if _, err := os.Stat(conf); !os.IsNotExist(err) {
		t.Fatalf("config should be removed, got %v", err)
	}

	if svc.String() == "" || svc.Platform() == "" {
		t.Fatalf("string/platform should not be empty")
	}
	savedSystem := system
	system = fakeSystem{name: "fake", detect: true, interactive: true}
	_, _ = svc.Logger(nil)
	system = savedSystem
	_, _ = svc.SystemLogger(nil)

	data, _ := os.ReadFile(updateLog)
	if !strings.Contains(string(data), "add") || !strings.Contains(string(data), "delete") {
		t.Fatalf("rc-update log missing entries: %s", string(data))
	}
}

func TestOpenRCRun(t *testing.T) {
	tmp := t.TempDir()
	writeRCService(t, tmp, filepath.Join(tmp, "log"))
	writeRCUpdate(t, tmp, filepath.Join(tmp, "update.log"))
	t.Setenv("PATH", tmp+":"+os.Getenv("PATH"))
	openrcEtcDir = tmp
	t.Cleanup(func() { openrcEtcDir = "/etc" })
	_ = os.MkdirAll(filepath.Join(tmp, openrcInitDir), 0o755)

	opts := KeyValue{optionRunWait: func() {}}
	cfg := &Config{Name: "openrcsvc", Option: opts}
	svcIface, err := newOpenRCService(&stubInterface{}, "linux-openrc", cfg)
	if err != nil {
		t.Fatalf("newOpenRCService err: %v", err)
	}
	svc := svcIface.(*openrc)
	iface := &stubInterface{}
	svc.i = iface
	svc.Config.Option = opts

	if err := svc.Run(); err != nil {
		t.Fatalf("Run err: %v", err)
	}
	if iface.startN != 1 || iface.stopN != 1 {
		t.Fatalf("expected start/stop once, got %d/%d", iface.startN, iface.stopN)
	}
}

func TestOpenRCRunWithSignal(t *testing.T) {
	iface := &stubInterface{}
	cfg := &Config{Name: "openrcsvc"}
	svcIface, err := newOpenRCService(iface, "linux-openrc", cfg)
	if err != nil {
		t.Fatalf("newOpenRCService err: %v", err)
	}
	svc := svcIface.(*openrc)

	done := make(chan error, 1)
	go func() { done <- svc.Run() }()
	time.Sleep(50 * time.Millisecond)
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)

	if err := <-done; err != nil {
		t.Fatalf("Run with signal err: %v", err)
	}
	if iface.startN == 0 || iface.stopN == 0 {
		t.Fatalf("expected start/stop invoked")
	}
}

func TestOpenRCInstallUninstallErrors(t *testing.T) {
	tmp := t.TempDir()
	openrcEtcDir = tmp
	defer func() { openrcEtcDir = "/etc" }()
	_ = os.MkdirAll(filepath.Join(tmp, openrcInitDir), 0o755)

	cfg := &Config{Name: "openrcsvc", Option: KeyValue{}}
	svcIface, err := newOpenRCService(&stubInterface{}, "linux-openrc", cfg)
	if err != nil {
		t.Fatalf("newOpenRCService err: %v", err)
	}
	svc := svcIface.(*openrc)

	conf, _ := svc.configPath()
	_ = os.WriteFile(conf, []byte("exists"), 0o644)
	if err := svc.Install(); err == nil {
		t.Fatalf("expected error when config exists")
	}

	_ = os.Remove(conf)
	if err := svc.Uninstall(); err == nil {
		t.Fatalf("expected uninstall error when file missing")
	}
}

func TestOpenRCWorkingDirectory(t *testing.T) {
	mockRootInstall(t)
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	_ = os.MkdirAll(binDir, 0o755)
	writeRCService(t, binDir, filepath.Join(tmp, "rc-service.log"))
	writeRCUpdate(t, binDir, filepath.Join(tmp, "rc-update.log"))
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))

	oldEtc := openrcEtcDir
	openrcEtcDir = tmp
	t.Cleanup(func() { openrcEtcDir = oldEtc })
	_ = os.MkdirAll(filepath.Join(tmp, openrcInitDir), 0o755)

	cases := []struct {
		name    string
		workDir string
		want    string
		absent  bool
	}{
		{"spaces", "/opt/slink data", "directory=" + shellEscape("/opt/slink data"), false},
		{"shell meta", "/opt/$HOME/`whoami`", "directory=" + shellEscape("/opt/$HOME/`whoami`"), false},
		{"newline injection", "/opt/slink\nexec echo pwned", "directory=" + shellEscape(templateOneline("/opt/slink\nexec echo pwned")), false},
		{"newline only", "\n", "", true},
		{"padded path", "  /opt/slink  \n", "directory=" + shellEscape("/opt/slink"), false},
		{"empty", "", "", true},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{
				Name:             fmt.Sprintf("workdir%d", i),
				WorkingDirectory: tc.workDir,
				Option:           KeyValue{optionLogDirectory: filepath.Join(tmp, "logs")},
			}
			svc, err := newOpenRCService(&stubInterface{}, "linux-openrc", cfg)
			if err != nil {
				t.Fatalf("newOpenRCService err: %v", err)
			}
			if err := svc.Install(); err != nil {
				t.Fatalf("Install err: %v", err)
			}
			conf, err := svc.(*openrc).configPath()
			if err != nil {
				t.Fatalf("configPath err: %v", err)
			}
			data, err := os.ReadFile(conf)
			if err != nil {
				t.Fatalf("read conf: %v", err)
			}
			got := string(data)
			// 空变量不能把指令粘到同一行：command= 行后必须是换行或另一条指令。
			for _, line := range strings.Split(got, "\n") {
				if strings.HasPrefix(line, "command=") && strings.Contains(line, "directory=") {
					t.Fatalf("directive glued onto command line: %q\nscript:\n%s", line, got)
				}
			}
			// shell 语法校验：缺换行会让后续指令被吞进上一条赋值。
			if out, err := exec.Command("sh", "-n", conf).CombinedOutput(); err != nil {
				t.Fatalf("generated script failed sh -n: %v\n%s\nscript:\n%s", err, out, got)
			}
			if tc.absent {
				if strings.Contains(got, "directory=") {
					t.Fatalf("unexpected directory directive:\n%s", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("want %q in script, got:\n%s", tc.want, got)
			}
		})
	}
}
