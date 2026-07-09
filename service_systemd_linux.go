// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"text/template"
)

// 可替换的系统探测钩子，便于测试时注入伪造文件与命令。
var (
	systemdRunPath  = "/run/systemd/system" //nolint:gochecknoglobals
	procOneCommPath = "/proc/1/comm"        //nolint:gochecknoglobals
	statFile        = os.Stat               //nolint:gochecknoglobals
	readFile        = os.ReadFile           //nolint:gochecknoglobals
	lookPath        = exec.LookPath         //nolint:gochecknoglobals
)

const defaultEnvDir = "/etc/sysconfig"

func isSystemd() bool {
	pid1IsSystemd := func() bool {
		// 校验 PID 1 进程名，防止容器/chroot 中误判为 systemd
		comm, err := readFile(procOneCommPath)
		if err != nil {
			return false
		}
		return strings.TrimSpace(string(comm)) == "systemd"
	}

	if _, err := statFile(systemdRunPath); err == nil {
		if pid1IsSystemd() {
			return true
		}
		// /run/systemd/system 可能被挂载进容器，但 PID 1 不是 systemd
		return false
	}

	if _, err := lookPath("rpm-ostree"); err == nil && pid1IsSystemd() {
		return true
	}

	if _, err := lookPath("systemctl"); err != nil {
		return false
	}

	return pid1IsSystemd()
}

type systemd struct {
	i        Interface
	platform string
	*Config
}

func newSystemdService(i Interface, platform string, c *Config) (Service, error) {
	s := &systemd{
		i:        i,
		platform: platform,
		Config:   c,
	}

	return s, nil
}

func (s *systemd) String() string {
	if len(s.DisplayName) > 0 {
		return s.DisplayName
	}
	return s.Name
}

func (s *systemd) Platform() string {
	return s.platform
}

func (s *systemd) configPath() (string, error) {
	if !s.isUserService() {
		return "/etc/systemd/system/" + s.unitName(), nil
	}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	systemdUserDir := filepath.Join(homeDir, ".config/systemd/user")
	err = os.MkdirAll(systemdUserDir, os.ModePerm)
	if err != nil {
		return "", err
	}

	return filepath.Join(systemdUserDir, s.unitName()), nil
}

func (s *systemd) envFilePath() (ep string) {
	dirs := []string{"/etc/default", "/etc/sysconfig"}
	// first lookup for existing file for backward compatibility
	for _, dir := range dirs {
		ep = filepath.Join(dir, s.Name)
		if _, err := os.Stat(ep); err == nil {
			return
		}
	}
	// if not exists, lookup system default
	for _, v := range dirs {
		if _, err := os.Stat(v); err == nil {
			ep = filepath.Join(v, s.Name)
			return
		}
	}
	return filepath.Join(defaultEnvDir, s.Name)
}

func (s *systemd) unitName() string {
	return s.Config.Name + ".service"
}

func (s *systemd) getSystemdVersion() int64 {
	_, out, err := s.runWithOutput("systemctl", "--version")
	if err != nil {
		return -1
	}

	re := regexp.MustCompile(`systemd ([0-9]+)`)
	matches := re.FindStringSubmatch(out)
	if len(matches) != 2 {
		return -1
	}

	v, err := strconv.ParseInt(matches[1], 10, 64)
	if err != nil {
		return -1
	}

	return v
}

func (s *systemd) hasOutputFileSupport() bool {
	defaultValue := true
	version := s.getSystemdVersion()
	if version == -1 {
		return defaultValue
	}

	if version < 236 {
		return false
	}

	return defaultValue
}

func (s *systemd) template() *template.Template {
	customScript := s.Option.string(optionSystemdScript, "")

	if customScript != "" {
		return template.Must(template.New("").Funcs(getTemplateFunctions()).Parse(customScript))
	}
	return template.Must(template.New("").Funcs(getTemplateFunctions()).Parse(systemdScript))
}

func (s *systemd) isUserService() bool {
	return s.Option.bool(optionUserService, optionUserServiceDefault)
}

func (s *systemd) Install() error {
	confPath, err := s.configPath()
	if err != nil {
		return err
	}
	s.Config.warnLegacyDependencies(ConsoleLogger)
	_, err = os.Stat(confPath)
	if err == nil {
		return fmt.Errorf("Init already exists: %s", confPath)
	}

	f, err := os.OpenFile(confPath, os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	path, err := s.execPath()
	if err != nil {
		return err
	}

	// 用户级 systemd 服务的 [Install] 目标是 default.target；系统级才是 multi-user.target。
	// 用户服务若写 multi-user.target，登录会话不会将其纳入自启。
	wantedBy := "multi-user.target"
	if s.isUserService() {
		wantedBy = "default.target"
	}

	to := &struct {
		*Config
		Path                  string
		HasOutputFileSupport  bool
		ReloadSignal          string
		PIDFile               string
		LimitNOFILE           int
		Restart               string
		RestartSecOption      string
		RestartSecDefault     string
		SuccessExitStatus     string
		LogOutput             bool
		LogDirectory          string
		KillMode              string
		KillSignal            string
		TimeoutStopSec        string
		EnvFile               string
		StartLimitBurst       int
		StartLimitIntervalSec int
		ExecStartPre          []string
		ExecStartPost         []string
		ExecStopPost          []string
		OnFailureUnit         string
		WantedBy              string
	}{
		Config:                s.Config,
		Path:                  path,
		HasOutputFileSupport:  s.hasOutputFileSupport(),
		ReloadSignal:          s.Option.string(optionReloadSignal, ""),
		PIDFile:               s.Option.string(optionPIDFile, ""),
		LimitNOFILE:           s.Option.int(optionLimitNOFILE, optionLimitNOFILEDefault),
		Restart:               s.Option.string(optionRestart, "always"),
		RestartSecOption:      s.Option.string(optionRestartSec, ""),
		RestartSecDefault:     "120s",
		SuccessExitStatus:     s.Option.string(optionSuccessExitStatus, ""),
		LogOutput:             s.Option.bool(optionLogOutput, optionLogOutputDefault),
		LogDirectory:          s.Option.string(optionLogDirectory, defaultLogDirectory),
		KillMode:              s.Option.string(optionKillMode, ""),
		KillSignal:            s.Option.string(optionKillSignal, ""),
		TimeoutStopSec:        s.Option.string(optionTimeoutStopSec, ""),
		EnvFile:               s.envFilePath(),
		StartLimitBurst:       s.Option.int(OptionStartLimitBurst, 10),
		StartLimitIntervalSec: s.Option.int(OptionStartLimitIntervalSec, 5),
		ExecStartPre:          optionStringSlice(s.Option, optionExecStartPre),
		ExecStartPost:         optionStringSlice(s.Option, optionExecStartPost),
		ExecStopPost:          optionStringSlice(s.Option, optionExecStopPost),
		OnFailureUnit:         strings.Join(optionStringSlice(s.Option, optionOnFailureUnit), " "),
		WantedBy:              wantedBy,
	}

	err = s.template().Execute(f, to)
	if err != nil {
		return err
	}

	// enable 失败时回滚已写入的 unit 文件，避免残留半安装 unit——
	// 否则下次 Install 的 os.Stat 会命中 "already exists" 而无法自愈。
	if err := s.runAction("enable"); err != nil {
		f.Close()
		if rmErr := os.Remove(confPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return fmt.Errorf("enable failed: %v; rollback remove unit failed: %v", err, rmErr)
		}
		return err
	}

	// daemon-reload 失败同样回滚：enable 已生效，先 disable 撤销再删除 unit 文件。
	if err := s.run("daemon-reload"); err != nil {
		_ = s.runAction("disable")
		f.Close()
		if rmErr := os.Remove(confPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return fmt.Errorf("daemon-reload failed: %v; rollback remove unit failed: %v", err, rmErr)
		}
		return err
	}

	return nil
}

func (s *systemd) Uninstall() error {
	err := s.runAction("disable")
	if err != nil {
		return err
	}
	cp, err := s.configPath()
	if err != nil {
		return err
	}
	if err := os.Remove(cp); err != nil {
		return err
	}
	return s.run("daemon-reload")
}

func (s *systemd) Logger(errs chan<- error) (Logger, error) {
	if system.Interactive() {
		return ConsoleLogger, nil
	}
	return s.SystemLogger(errs)
}

func (s *systemd) SystemLogger(errs chan<- error) (Logger, error) {
	return newSysLogger(s.Name, errs)
}

func (s *systemd) Run() error {
	err := s.i.Start(s)
	if err != nil {
		return err
	}

	s.Option.funcSingle(optionRunWait, func() {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		defer stop()
		<-ctx.Done()
	})()

	return s.i.Stop(s)
}

func (s *systemd) Status() (Status, error) {
	exitCode, out, err := s.runWithOutput("systemctl", "is-active", s.unitName())
	if exitCode == 0 && err != nil {
		return StatusUnknown, err
	}

	switch {
	case strings.HasPrefix(out, "active"):
		return StatusRunning, nil
	case strings.HasPrefix(out, "inactive"):
		// inactive can also mean its not installed, check unit files
		exitCode, out, err := s.runWithOutput("systemctl", "list-unit-files", "-t", "service", s.unitName())
		if exitCode == 0 && err != nil {
			return StatusUnknown, err
		}
		if systemdUnitListed(out, s.unitName()) {
			// unit file exists, installed but not running
			return StatusStopped, nil
		}
		// no unit file
		return StatusUnknown, ErrNotInstalled
	case strings.HasPrefix(out, "activating"):
		return StatusRunning, nil
	case strings.HasPrefix(out, "failed"):
		return StatusUnknown, errors.New("service in failed state")
	default:
		return StatusUnknown, ErrNotInstalled
	}
}

func systemdUnitListed(out, unitName string) bool {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if fields[0] == unitName {
			return true
		}
	}

	return false
}

func (s *systemd) Start() error {
	return s.runAction("start")
}

func (s *systemd) Stop() error {
	return s.runAction("stop")
}

func (s *systemd) Restart() error {
	return s.runAction("restart")
}

func (s *systemd) runWithOutput(command string, arguments ...string) (int, string, error) {
	if s.isUserService() {
		arguments = append(arguments, "--user")
	}
	return runWithOutput(command, arguments...)
}

func (s *systemd) run(action string, args ...string) error {
	if s.isUserService() {
		return run("systemctl", append([]string{action, "--user"}, args...)...)
	}
	return run("systemctl", append([]string{action}, args...)...)
}

func (s *systemd) runAction(action string) error {
	return s.run(action, s.unitName())
}

func optionStringSlice(opt KeyValue, name string) []string {
	if opt == nil {
		return nil
	}

	raw, ok := opt[name]
	if !ok {
		return nil
	}

	var candidates []string
	switch v := raw.(type) {
	case []string:
		candidates = append(candidates, v...)
	case []interface{}:
		for _, item := range v {
			candidates = append(candidates, fmt.Sprint(item))
		}
	case string:
		candidates = strings.Split(v, "\n")
	default:
		candidates = []string{fmt.Sprint(v)}
	}

	out := make([]string, 0, len(candidates))
	for _, line := range candidates {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
	}

	return out
}

const systemdScript = `[Unit]
Description={{.Description}}
ConditionFileIsExecutable={{.Path|cmdEscape}}
{{if .StructuredDeps}}
{{$deps := .GroupDependenciesByType}}
{{if $deps.after}}After={{join $deps.after " "}}
{{end}}{{if $deps.before}}Before={{join $deps.before " "}}
{{end}}{{if $deps.require}}Requires={{join $deps.require " "}}
{{end}}{{if $deps.want}}Wants={{join $deps.want " "}}
{{end}}{{else}}
{{range $i, $dep := .Dependencies}}
{{$dep}}
{{end}}{{end}}
{{if .OnFailureUnit}}
# OnFailure 钩子：失败时激活的 unit 列表，可与 Windows OnFailure 语义区分
OnFailure={{.OnFailureUnit}}
{{end}}{{if gt .StartLimitIntervalSec 0}}
# StartLimit* 指令属于 Unit 段（systemd v230+）；写在 Service 段会被忽略
StartLimitIntervalSec={{.StartLimitIntervalSec}}
{{end}}{{if gt .StartLimitBurst 0}}StartLimitBurst={{.StartLimitBurst}}
{{end}}

[Service]
{{with .ExecStartPre}}
# ExecStartPre 钩子：主进程启动前执行，支持多条 ExecStartPre= 命令
{{range .}}ExecStartPre={{.}}
{{end}}{{end}}
ExecStart={{.Path|cmdEscape}}{{range .Arguments}} {{.|cmd}}{{end}}
{{with .ExecStartPost}}
# ExecStartPost 钩子：主进程启动后执行，按 systemd ExecStartPost= 语法书写
{{range .}}ExecStartPost={{.}}
{{end}}{{end}}
{{if .ChRoot}}RootDirectory={{.ChRoot|cmd}}
{{end}}{{if .WorkingDirectory}}WorkingDirectory={{.WorkingDirectory|cmdEscape}}
{{end}}{{if .UserName}}User={{.UserName}}
{{end}}{{if .ReloadSignal}}ExecReload=/bin/kill -{{.ReloadSignal}} "$MAINPID"
{{end}}{{if .PIDFile}}PIDFile={{.PIDFile|cmd}}
{{end}}{{if and .LogOutput .HasOutputFileSupport}}
StandardOutput=file:{{.LogDirectory}}/{{.Name}}.out
StandardError=file:{{.LogDirectory}}/{{.Name}}.err
{{end}}{{if gt .LimitNOFILE -1 }}LimitNOFILE={{.LimitNOFILE}}
{{end}}{{if .Restart}}Restart={{.Restart}}
{{end}}{{if .SuccessExitStatus}}SuccessExitStatus={{.SuccessExitStatus}}
{{end}}{{if .RestartSecOption}}RestartSec={{.RestartSecOption}}{{else if gt .Config.Timeout.Restart 0}}RestartSec={{.Config.Timeout.Restart.Seconds}}{{else if .RestartSecDefault}}RestartSec={{.RestartSecDefault}}{{end}}
{{if .EnvFile}}EnvironmentFile=-{{.EnvFile}}
{{end}}{{if .KillMode }}KillMode={{.KillMode}}
{{end}}{{if .KillSignal }}KillSignal={{.KillSignal}}
{{end}}{{if .TimeoutStopSec }}TimeoutStopSec={{.TimeoutStopSec}}{{else if gt .Config.Timeout.Stop 0}}TimeoutStopSec={{.Config.Timeout.Stop.Seconds}}{{end}}
{{if gt .Config.Timeout.Start 0}}TimeoutStartSec={{.Config.Timeout.Start.Seconds}}
{{end}}{{with .ExecStopPost}}
# ExecStopPost 钩子：服务停止后执行的清理命令，遵循 systemd ExecStopPost= 语法
{{range .}}ExecStopPost={{.}}
{{end}}{{end}}

{{range $k, $v := .EnvVars}}
Environment={{systemdEnv $k $v}}
{{end}}

[Install]
WantedBy={{.WantedBy}}
`
