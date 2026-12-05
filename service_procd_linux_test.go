//go:build linux

package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcdLifecycle(t *testing.T) {
	mockRootInstall(t)
	tmp := t.TempDir()
	sysvEtcDir = tmp
	defer func() { sysvEtcDir = "/etc" }()
	_ = os.MkdirAll(filepath.Join(tmp, sysvInitDirName), 0o755)
	_ = os.MkdirAll(filepath.Join(tmp, procdRcDir), 0o755)

	logDir := filepath.Join(tmp, "logs")
	_ = os.MkdirAll(logDir, 0o755)
	opts := KeyValue{
		optionLogDirectory: logDir,
		optionSysvScript: `#!/bin/sh
echo "$@" >> {{.LogDirectory}}/procd.log
if [ "$1" = "status" ]; then
  if [ "${PROCD_STATUS:-running}" = "running" ]; then
    echo "running"
  else
    echo "inactive"
  fi
fi
exit 0
`,
	}
	cfg := &Config{Name: "procdsvc", DisplayName: "procd", Option: opts}
	svcIface, err := newProcdService(&stubInterface{}, "linux-procd", cfg)
	if err != nil {
		t.Fatalf("newProcdService err: %v", err)
	}
	svc := svcIface.(*procd)

	if err := svc.Install(); err != nil {
		t.Fatalf("Install err: %v", err)
	}
	conf, _ := svc.configPath()
	if _, err := os.Stat(conf); err != nil {
		t.Fatalf("config missing: %v", err)
	}

	// status running
	t.Setenv("PROCD_STATUS", "running")
	st, err := svc.Status()
	if err != nil || st != StatusRunning {
		t.Fatalf("expected running, got %v err %v", st, err)
	}
	// status stopped
	t.Setenv("PROCD_STATUS", "inactive")
	st, err = svc.Status()
	if err != nil || st != StatusStopped {
		t.Fatalf("expected stopped, got %v err %v", st, err)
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
		t.Fatalf("config should be removed")
	}

	data, _ := os.ReadFile(filepath.Join(logDir, "procd.log"))
	if !strings.Contains(string(data), "start") || !strings.Contains(string(data), "disable") {
		t.Fatalf("log missing operations: %s", string(data))
	}
}

func TestProcdStatusAcceptsExitCodeThree(t *testing.T) {
	tmp := t.TempDir()
	sysvEtcDir = tmp
	defer func() { sysvEtcDir = "/etc" }()
	initDir := filepath.Join(tmp, sysvInitDirName)
	_ = os.MkdirAll(initDir, 0o755)

	writeExecutable(t, initDir, "procdsvc", `#!/bin/sh
if [ "$1" = "status" ]; then
  echo "inactive"
  exit 3
fi
exit 0
`)

	cfg := &Config{Name: "procdsvc"}
	svcIface, err := newProcdService(&stubInterface{}, "linux-procd", cfg)
	if err != nil {
		t.Fatalf("newProcdService err: %v", err)
	}

	st, err := svcIface.Status()
	if err != nil || st != StatusStopped {
		t.Fatalf("expected stopped with exit code 3, got %v err %v", st, err)
	}
}

func TestProcdRun(t *testing.T) {
	tmp := t.TempDir()
	sysvEtcDir = tmp
	defer func() { sysvEtcDir = "/etc" }()
	_ = os.MkdirAll(filepath.Join(tmp, sysvInitDirName), 0o755)
	_ = os.MkdirAll(filepath.Join(tmp, procdRcDir), 0o755)

	opts := KeyValue{optionRunWait: func() {}}
	cfg := &Config{Name: "procdsvc", Option: opts}
	svcIface, err := newProcdService(&stubInterface{}, "linux-procd", cfg)
	if err != nil {
		t.Fatalf("newProcdService err: %v", err)
	}
	svc := svcIface.(*procd)
	iface := &stubInterface{}
	svc.i = iface
	svc.Config.Option = opts

	if err := svc.Run(); err != nil {
		t.Fatalf("Run err: %v", err)
	}
}

func TestIsProcd(t *testing.T) {
	saved := os.Getenv("PATH")
	tmp := t.TempDir()
	writeExecutable(t, tmp, "procd", "#!/bin/sh\nexit 0\n")
	os.Setenv("PATH", tmp+":"+saved)
	defer os.Setenv("PATH", saved)

	if !isProcd() {
		t.Fatalf("expected isProcd true when binary present")
	}
}

func TestProcdInstallAndUninstallErrors(t *testing.T) {
	tmp := t.TempDir()
	sysvEtcDir = tmp
	defer func() { sysvEtcDir = "/etc" }()
	_ = os.MkdirAll(filepath.Join(tmp, sysvInitDirName), 0o755)
	_ = os.MkdirAll(filepath.Join(tmp, procdRcDir), 0o755)

	cfg := &Config{Name: "procdsvc"}
	svcIface, err := newProcdService(&stubInterface{}, "linux-procd", cfg)
	if err != nil {
		t.Fatalf("newProcdService err: %v", err)
	}
	svc := svcIface.(*procd)

	conf, _ := svc.configPath()
	_ = os.MkdirAll(filepath.Dir(conf), 0o755)
	_ = os.WriteFile(conf, []byte("existing"), 0o644)
	if err := svc.Install(); err == nil {
		t.Fatalf("expected error when config already exists")
	}

	_ = os.Remove(conf)
	if err := svc.Uninstall(); err == nil {
		t.Fatalf("expected uninstall error with missing script")
	}
}
