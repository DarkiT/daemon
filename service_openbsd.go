// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"os"
	"path/filepath"
	"text/template"
)

// OpenBSD 使用 rc.d(8) + rc.subr(8) + rcctl(8)，与 FreeBSD 的 rc 机制同源但
// 细节不同：没有 service(8)，脚本放在 /etc/rc.d，启停走 rcctl，开机自启由
// rcctl enable 写入 rc.conf.local。
const (
	version   = "openbsd"
	configDir = "/etc/rc.d"
)

type openbsdSystem struct{}

func (openbsdSystem) String() string {
	return version
}

func (openbsdSystem) Detect() bool {
	return true
}

func (openbsdSystem) Interactive() bool {
	return interactive
}

func (openbsdSystem) New(i Interface, c *Config) (Service, error) {
	s := &openbsdService{
		i:      i,
		Config: c,
	}

	return s, nil
}

func init() {
	ChooseSystem(openbsdSystem{})
}

var interactive = false

func init() {
	var err error
	interactive, err = isInteractive()
	if err != nil {
		panic(err)
	}
}

func isInteractive() (bool, error) {
	return os.Getenv("IS_DAEMON") != "1", nil
}

type openbsdService struct {
	i Interface
	*Config
}

func (s *openbsdService) String() string {
	if len(s.DisplayName) > 0 {
		return s.DisplayName
	}
	return s.Name
}

func (s *openbsdService) Platform() string {
	return version
}

func (s *openbsdService) template() *template.Template {
	return openBSDTemplate(s.Option.string(optionSysvScript, ""))
}

func (s *openbsdService) configPath() (string, error) {
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return "", err
	}

	return filepath.Join(configDir, s.Config.Name), nil
}

func (s *openbsdService) Install() error {
	if err := s.Config.beginInstall(); err != nil {
		return err
	}
	path, err := s.execPath()
	if err != nil {
		return err
	}

	confPath, err := s.configPath()
	if err != nil {
		return err
	}
	f, _, err := openInstallFile(confPath, 0o755, s.forceInstall())
	if err != nil {
		return err
	}
	defer f.Close()

	to := &struct {
		*Config
		Path string
		Args string
	}{
		Config: s.Config,
		Path:   path,
		Args:   quoteArgs(s.Arguments),
	}

	if err := s.template().Execute(f, to); err != nil {
		return err
	}

	if err := os.Chmod(confPath, 0o755); err != nil {
		return err
	}

	// rcctl enable 把 <name>_flags=YES 写入 /etc/rc.conf.local，使其开机自启；
	// 没有这一步，脚本只是躺在 /etc/rc.d 里，重启后不会拉起。
	if err := run("rcctl", "enable", s.Name); err != nil {
		return err
	}

	return nil
}

func (s *openbsdService) Uninstall() error {
	if err := s.Config.beginUninstall(); err != nil {
		return err
	}
	cp, err := s.configPath()
	if err != nil {
		return err
	}

	// disable 失败（例如本来就没 enable）不阻断卸载。
	_ = run("rcctl", "disable", s.Name)

	return os.Remove(cp)
}

func (s *openbsdService) Status() (Status, error) {
	cp, err := s.configPath()
	if err != nil {
		return StatusUnknown, err
	}

	if _, err := os.Stat(cp); os.IsNotExist(err) {
		return StatusStopped, ErrNotInstalled
	}

	// rcctl check <name>：0 表示运行中，1 表示未运行，其它退出码才是真正的错误。
	exitCode, _, err := runCommand("rcctl", false, "check", s.Name)
	switch {
	case exitCode == 0:
		return StatusRunning, nil
	case exitCode == 1:
		return StatusStopped, nil
	case err != nil:
		return StatusUnknown, err
	default:
		return StatusRunning, nil
	}
}

func (s *openbsdService) Start() error {
	return run("rcctl", "start", s.Name)
}

func (s *openbsdService) Stop() error {
	return run("rcctl", "stop", s.Name)
}

func (s *openbsdService) Restart() error {
	return run("rcctl", "restart", s.Name)
}

func (s *openbsdService) Run() error {
	return runService(s.i, s, s.Option)
}

func (s *openbsdService) Logger(errs chan<- error) (Logger, error) {
	if interactive {
		return ConsoleLogger, nil
	}
	return s.SystemLogger(errs)
}

func (s *openbsdService) SystemLogger(errs chan<- error) (Logger, error) {
	return newSysLogger(s.Name, errs)
}
