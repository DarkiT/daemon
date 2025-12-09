// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"text/template"
	"time"
)

const maxPathSize = 32 * 1024

const (
	version                   = "darwin-launchd"
	defaultDarwinLogDirectory = "/var/log"
)

// launchd 依赖软等待（实验性）相关配置。
const (
	launchdWaitMaxRetries = 30
	launchdWaitInterval   = 2 * time.Second
)

type darwinSystem struct{}

func (darwinSystem) String() string {
	return version
}

func (darwinSystem) Detect() bool {
	return true
}

func (darwinSystem) Interactive() bool {
	return interactive
}

func (darwinSystem) New(i Interface, c *Config) (Service, error) {
	s := &darwinLaunchdService{
		i:      i,
		Config: c,

		userService: c.Option.bool(optionUserService, optionUserServiceDefault),
	}

	return s, nil
}

func init() {
	ChooseSystem(darwinSystem{})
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
	// TODO: The PPID of Launchd is 1. The PPid of a service process should match launchd's PID.
	return os.Getppid() != 1, nil
}

type darwinLaunchdService struct {
	i Interface
	*Config

	userService bool
}

func (s *darwinLaunchdService) String() string {
	if len(s.DisplayName) > 0 {
		return s.DisplayName
	}
	return s.Name
}

func (s *darwinLaunchdService) Platform() string {
	return version
}

func (s *darwinLaunchdService) getHomeDir() (string, error) {
	u, err := user.Current()
	if err == nil {
		return u.HomeDir, nil
	}

	// alternate methods
	homeDir := os.Getenv("HOME") // *nix
	if homeDir == "" {
		return "", errors.New("User home directory not found.")
	}
	return homeDir, nil
}

func (s *darwinLaunchdService) getServiceFilePath() (string, error) {
	if s.userService {
		homeDir, err := s.getHomeDir()
		if err != nil {
			return "", err
		}
		return homeDir + "/Library/LaunchAgents/" + s.Name + ".plist", nil
	}
	return "/Library/LaunchDaemons/" + s.Name + ".plist", nil
}

func (s *darwinLaunchdService) logDir() (string, error) {
	if customDir := s.Option.string(optionLogDirectory, ""); customDir != "" {
		return customDir, nil
	}
	if !s.userService {
		return defaultDarwinLogDirectory, nil
	}
	return s.getHomeDir()
}

func (s *darwinLaunchdService) getLogPaths() (string, string, error) {
	logDir, err := s.logDir()
	if err != nil {
		return "", "", err
	}
	return s.getLogPath(logDir, "out"), s.getLogPath(logDir, "err"), nil
}

func (s *darwinLaunchdService) getLogPath(logDir, logType string) string {
	return fmt.Sprintf("%s/%s.%s.log", logDir, s.Name, logType)
}

func (s *darwinLaunchdService) template() *template.Template {
	functions := template.FuncMap{
		"bool": func(v bool) string {
			if v {
				return "true"
			}
			return "false"
		},
	}

	customConfig := s.Option.string(optionLaunchdConfig, "")

	if customConfig != "" {
		return template.Must(template.New("").Funcs(functions).Parse(customConfig))
	}
	return template.Must(template.New("").Funcs(functions).Parse(launchdConfig))
}

func (s *darwinLaunchdService) Install() error {
	confPath, err := s.getServiceFilePath()
	if err != nil {
		return err
	}
	_, err = os.Stat(confPath)
	if err == nil {
		return fmt.Errorf("Init already exists: %s", confPath)
	}

	if s.userService {
		// Ensure that ~/Library/LaunchAgents exists.
		err = os.MkdirAll(filepath.Dir(confPath), 0700)
		if err != nil {
			return err
		}
	}

	f, err := os.Create(confPath)
	if err != nil {
		return err
	}
	defer f.Close()

	return s.render(f)
}

func (s *darwinLaunchdService) render(wr io.Writer) error {
	path, err := s.execPath()
	if err != nil {
		return err
	}

	programArgs, err := s.buildProgramArguments(path)
	if err != nil {
		return err
	}

	stdOutPath, stdErrPath, _ := s.getLogPaths()
	var to = &struct {
		*Config
		Path string
		// ProgramArguments 用于 launchd ProgramArguments，可能包含等待脚本包装后的命令。
		ProgramArguments []string

		KeepAlive, RunAtLoad bool
		SessionCreate        bool
		StandardOutPath      string
		StandardErrorPath    string
		ExitTimeOut          int
	}{
		Config:            s.Config,
		Path:              path,
		ProgramArguments:  programArgs,
		KeepAlive:         s.Option.bool(optionKeepAlive, optionKeepAliveDefault),
		RunAtLoad:         s.Option.bool(optionRunAtLoad, optionRunAtLoadDefault),
		SessionCreate:     s.Option.bool(optionSessionCreate, optionSessionCreateDefault),
		StandardOutPath:   stdOutPath,
		StandardErrorPath: stdErrPath,
		ExitTimeOut:       s.Option.int(optionExitTimeOut, optionExitTimeOutDefault),
	}

	return s.template().Execute(wr, to)
}

// buildProgramArguments 生成 launchd ProgramArguments。
//
// 实验性：当配置了 StructuredDeps（after/require）时，通过软等待脚本轮询依赖，超时仅记录警告。
func (s *darwinLaunchdService) buildProgramArguments(path string) ([]string, error) {
	deps := s.Config.groupDependenciesByType()

	// launchd 仅软支持 after/require，其他类型提前告警。
	s.Config.warnUnsupportedStructuredDeps(ConsoleLogger, "launchd", map[DependencyType]bool{
		DependencyAfter:   true,
		DependencyRequire: true,
	})

	afterDeps := deps[DependencyAfter]
	requireDeps := deps[DependencyRequire]
	warnBefore := deps[DependencyBefore]
	warnWant := deps[DependencyWant]

	if len(afterDeps) == 0 && len(requireDeps) == 0 && len(warnBefore) == 0 && len(warnWant) == 0 {
		return append([]string{path}, s.Config.Arguments...), nil
	}

	scriptPath, err := s.createDependencyWaitScript(afterDeps, requireDeps, warnBefore, warnWant)
	if err != nil {
		return nil, err
	}

	args := []string{"/bin/sh", scriptPath, path}
	args = append(args, s.Config.Arguments...)
	return args, nil
}

// createDependencyWaitScript 创建软等待脚本并返回路径。
//
// 优先写入服务目录，若不可写则回退到临时目录，仍保持继续启动能力。
func (s *darwinLaunchdService) createDependencyWaitScript(afterDeps, requireDeps, warnBefore, warnWant []string) (string, error) {
	scriptContent := s.renderDependencyWaitScript(afterDeps, requireDeps, warnBefore, warnWant)

	primaryPath, err := s.waitScriptPath()
	if err != nil {
		return "", err
	}

	if err := os.WriteFile(primaryPath, []byte(scriptContent), 0o755); err != nil {
		fallback := filepath.Join(os.TempDir(), s.Name+"-wait.sh")
		if errFallback := os.WriteFile(fallback, []byte(scriptContent), 0o755); errFallback != nil {
			return "", fmt.Errorf("write launchd wait script failed: %w; fallback failed: %v", err, errFallback)
		}
		_ = ConsoleLogger.Warningf("launchd: failed to write wait script to %s, fallback to %s: %v", primaryPath, fallback, err)
		return fallback, nil
	}

	return primaryPath, nil
}

func (s *darwinLaunchdService) waitScriptPath() (string, error) {
	confPath, err := s.getServiceFilePath()
	if err != nil {
		return "", err
	}

	return filepath.Join(filepath.Dir(confPath), s.Name+"-wait.sh"), nil
}

// renderDependencyWaitScript 生成 launchd 依赖软等待脚本内容（实验性）。
func (s *darwinLaunchdService) renderDependencyWaitScript(afterDeps, requireDeps, warnBefore, warnWant []string) string {
	var sb strings.Builder

	sb.WriteString("#!/bin/sh\n")
	sb.WriteString("# launchd experimental dependency soft-wait script generated by kardianos/service\n")
	sb.WriteString("SERVICE_NAME=" + shellEscape(s.Name) + "\n")
	sb.WriteString("MAX_RETRIES=" + strconv.Itoa(launchdWaitMaxRetries) + "\n")
	sb.WriteString("SLEEP_SECONDS=" + strconv.Itoa(int(launchdWaitInterval/time.Second)) + "\n")

	writeList := func(name string, items []string) {
		sb.WriteString(name + "=")
		if len(items) == 0 {
			sb.WriteString("\"\"\n")
			return
		}
		sb.WriteString("\"")
		for i, dep := range items {
			if i > 0 {
				sb.WriteString(" ")
			}
			sb.WriteString(strings.ReplaceAll(dep, "\"", "\\\""))
		}
		sb.WriteString("\"\n")
	}

	writeList("AFTER_DEPS", afterDeps)
	writeList("REQUIRE_DEPS", requireDeps)
	writeList("WARN_BEFORE_DEPS", warnBefore)
	writeList("WARN_WANT_DEPS", warnWant)

	sb.WriteString(`

log() {
	echo "[launchd-deps][${SERVICE_NAME}] $*"
}

check_dep() {
	dep_name="$1"
	launchctl list "$dep_name" >/dev/null 2>&1
}

wait_deps() {
	dep_type="$1"
	deps="$2"
	[ -z "$deps" ] && return 0

	for dep in $deps; do
		attempt=0
		while [ $attempt -lt $MAX_RETRIES ]; do
			if check_dep "$dep"; then
				log "$dep_type dependency ${dep} is available"
				break
			fi
			attempt=$((attempt + 1))
			sleep $SLEEP_SECONDS
		done

		if [ $attempt -ge $MAX_RETRIES ]; then
			log "warning: $dep_type dependency ${dep} not ready after $MAX_RETRIES tries; continue start"
		fi

	done
}

warn_unsupported() {
	dep_type="$1"
	deps="$2"
	[ -z "$deps" ] && return 0

	for dep in $deps; do
		log "warning: launchd ignores $dep_type dependency ${dep}"
	done
}

wait_deps "after" "$AFTER_DEPS"
wait_deps "require" "$REQUIRE_DEPS"
warn_unsupported "before" "$WARN_BEFORE_DEPS"
warn_unsupported "want" "$WARN_WANT_DEPS"

exec "$@"
`)

	return sb.String()
}

func (s *darwinLaunchdService) Uninstall() error {
	s.Stop()

	confPath, err := s.getServiceFilePath()
	if err != nil {
		return err
	}
	return os.Remove(confPath)
}

func (s *darwinLaunchdService) Status() (Status, error) {
	exitCode, out, err := runWithOutput("launchctl", "list", s.Name)
	if exitCode == 0 && err != nil {
		if !strings.Contains(err.Error(), "failed with stderr") {
			return StatusUnknown, err
		}
	}

	re := regexp.MustCompile(`"PID" = ([0-9]+);`)
	matches := re.FindStringSubmatch(out)
	if len(matches) == 2 {
		return StatusRunning, nil
	}

	confPath, err := s.getServiceFilePath()
	if err != nil {
		return StatusUnknown, err
	}

	if _, err = os.Stat(confPath); err == nil {
		return StatusStopped, nil
	}

	return StatusUnknown, ErrNotInstalled
}

func (s *darwinLaunchdService) Start() error {
	confPath, err := s.getServiceFilePath()
	if err != nil {
		return err
	}
	return run("launchctl", "load", confPath)
}

func (s *darwinLaunchdService) Stop() error {
	confPath, err := s.getServiceFilePath()
	if err != nil {
		return err
	}
	return run("launchctl", "unload", confPath)
}

func (s *darwinLaunchdService) Restart() error {
	err := s.Stop()
	if err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	return s.Start()
}

func (s *darwinLaunchdService) Run() error {
	err := s.i.Start(s)
	if err != nil {
		return err
	}

	s.Option.funcSingle(optionRunWait, func() {
		var sigChan = make(chan os.Signal, 3)
		// 停止信号订阅以防 Run 重入或多次调用导致 goroutine 泄漏
		defer signal.Stop(sigChan)
		signal.Notify(sigChan, syscall.SIGTERM, os.Interrupt)
		<-sigChan
	})()

	return s.i.Stop(s)
}

func (s *darwinLaunchdService) Logger(errs chan<- error) (Logger, error) {
	if interactive {
		return ConsoleLogger, nil
	}
	return s.SystemLogger(errs)
}

func (s *darwinLaunchdService) SystemLogger(errs chan<- error) (Logger, error) {
	return newSysLogger(s.Name, errs)
}

var launchdConfig = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Disabled</key>
	<false/>
	{{- if .EnvVars}}
	<key>EnvironmentVariables</key>
	<dict>
		{{- range $k, $v := .EnvVars}}
		<key>{{html $k}}</key>
		<string>{{html $v}}</string>
		{{- end}}
	</dict>
	{{- end}}
	<key>KeepAlive</key>
	<{{bool .KeepAlive}}/>
	<key>Label</key>
	<string>{{html .Name}}</string>
	<key>ProgramArguments</key>
	<array>
		{{- range .ProgramArguments}}
		<string>{{html .}}</string>
		{{- end}}
	</array>
	{{- if .ChRoot}}
	<key>RootDirectory</key>
	<string>{{html .ChRoot}}</string>
	{{- end}}
	{{- if gt .Config.Timeout.Stop 0}}
	<key>ExitTimeOut</key>
	<integer>{{printf "%.0f" .Config.Timeout.Stop.Seconds}}</integer>
	{{- else if .ExitTimeOut}}
	<key>ExitTimeOut</key>
	<integer>{{.ExitTimeOut}}</integer>
	{{- end}}
	{{- if gt .Config.Timeout.Restart 0}}
	<key>ThrottleInterval</key>
	<integer>{{printf "%.0f" .Config.Timeout.Restart.Seconds}}</integer>
	{{- end}}
	<key>RunAtLoad</key>
	<{{bool .RunAtLoad}}/>
	<key>SessionCreate</key>
	<{{bool .SessionCreate}}/>
	{{- if .StandardErrorPath}}
	<key>StandardErrorPath</key>
	<string>{{html .StandardErrorPath}}</string>
	{{- end}}
	{{- if .StandardOutPath}}
	<key>StandardOutPath</key>
	<string>{{html .StandardOutPath}}</string>
	{{- end}}
	{{- if .UserName}}
	<key>UserName</key>
	<string>{{html .UserName}}</string>
	{{- end}}
	{{- if .WorkingDirectory}}
	<key>WorkingDirectory</key>
	<string>{{html .WorkingDirectory}}</string>
	{{- end}}
	</dict>
</plist>
`
