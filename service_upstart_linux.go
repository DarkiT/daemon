// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"text/template"
)

// 可注入路径/命令，便于在测试环境下隔离真实系统。
var (
	upstartEtcDir    = "/etc"                      //nolint:gochecknoglobals
	upstartInitctl   = "/sbin/initctl"             //nolint:gochecknoglobals
	upstartBridgeBin = "/sbin/upstart-udev-bridge" //nolint:gochecknoglobals
	upstartStat      = os.Stat                     //nolint:gochecknoglobals
)

func isUpstart() bool {
	if _, err := upstartStat(upstartBridgeBin); err == nil {
		return true
	}
	if _, err := upstartStat(upstartInitctl); err == nil {
		if _, out, err := runWithOutput(upstartInitctl, "--version"); err == nil {
			if strings.Contains(out, "initctl (upstart") {
				return true
			}
		}
	}
	return false
}

type upstart struct {
	i        Interface
	platform string
	*Config
}

func newUpstartService(i Interface, platform string, c *Config) (Service, error) {
	s := &upstart{
		i:        i,
		platform: platform,
		Config:   c,
	}

	return s, nil
}

func (s *upstart) String() string {
	if len(s.DisplayName) > 0 {
		return s.DisplayName
	}
	return s.Name
}

func (s *upstart) Platform() string {
	return s.platform
}

// Upstart has some support for user services in graphical sessions.
// Due to the mix of actual support for user services over versions, just don't bother.
// Upstart will be replaced by systemd in most cases anyway.
var errNoUserServiceUpstart = errors.New("User services are not supported on Upstart.") //nolint:revive

func (s *upstart) configPath() (string, error) {
	if s.Option.bool(optionUserService, optionUserServiceDefault) {
		return "", errNoUserServiceUpstart
	}

	return filepath.Join(upstartEtcDir, "init", s.Config.Name+".conf"), nil
}

func (s *upstart) hasKillStanza() bool {
	defaultValue := true
	version := s.getUpstartVersion()
	if version == nil {
		return defaultValue
	}

	maxVersion := []int{0, 6, 5}
	if matches, err := versionAtMost(version, maxVersion); err != nil || matches {
		return false
	}

	return defaultValue
}

func (s *upstart) hasSetUIDStanza() bool {
	defaultValue := true
	version := s.getUpstartVersion()
	if version == nil {
		return defaultValue
	}

	maxVersion := []int{1, 4, 0}
	if matches, err := versionAtMost(version, maxVersion); err != nil || matches {
		return false
	}

	return defaultValue
}

func (s *upstart) getUpstartVersion() []int {
	_, out, err := runWithOutput(upstartInitctl, "--version")
	if err != nil {
		return nil
	}

	re := regexp.MustCompile(`initctl \(upstart (\d+.\d+.\d+)\)`)
	matches := re.FindStringSubmatch(out)
	if len(matches) != 2 {
		return nil
	}

	return parseVersion(matches[1])
}

func (s *upstart) template() *template.Template {
	customScript := s.Option.string(optionUpstartScript, "")

	if customScript != "" {
		return template.Must(template.New("").Funcs(getTemplateFunctions()).Parse(customScript))
	}

	return template.Must(template.New("").Funcs(getTemplateFunctions()).Parse(upstartScript))
}

func (s *upstart) Install() error {
	confPath, err := s.configPath()
	if err != nil {
		return err
	}
	_, err = os.Stat(confPath)
	if err == nil {
		return fmt.Errorf("Init already exists: %s", confPath)
	}

	f, err := os.Create(confPath)
	if err != nil {
		return err
	}
	defer f.Close()

	path, err := s.execPath()
	if err != nil {
		return err
	}

	if s.Option.bool(optionLogOutput, optionLogOutputDefault) {
		if err := os.MkdirAll(s.Option.string(optionLogDirectory, defaultLogDirectory), 0o755); err != nil {
			return err
		}
	}

	to := &struct {
		*Config
		Path            string
		HasKillStanza   bool
		HasSetUIDStanza bool
		LogOutput       bool
		LogDirectory    string
	}{
		s.Config,
		path,
		s.hasKillStanza(),
		s.hasSetUIDStanza(),
		s.Option.bool(optionLogOutput, optionLogOutputDefault),
		s.Option.string(optionLogDirectory, defaultLogDirectory),
	}

	s.Config.warnUnsupportedStructuredDeps(ConsoleLogger, "upstart", map[DependencyType]bool{
		DependencyAfter:   true,
		DependencyRequire: true,
	})

	return s.template().Execute(f, to)
}

func (s *upstart) Uninstall() error {
	cp, err := s.configPath()
	if err != nil {
		return err
	}
	if err := os.Remove(cp); err != nil {
		return err
	}
	return nil
}

func (s *upstart) Logger(errs chan<- error) (Logger, error) {
	if system.Interactive() {
		return ConsoleLogger, nil
	}
	return s.SystemLogger(errs)
}

func (s *upstart) SystemLogger(errs chan<- error) (Logger, error) {
	return newSysLogger(s.Name, errs)
}

func (s *upstart) Run() error {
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

func (s *upstart) Status() (Status, error) {
	exitCode, out, err := runWithOutput("initctl", "status", s.Name)
	if exitCode == 0 && err != nil {
		return StatusUnknown, err
	}

	switch {
	case strings.HasPrefix(out, s.Name+" start/running"):
		return StatusRunning, nil
	case strings.HasPrefix(out, s.Name+" stop/waiting"):
		return StatusStopped, nil
	default:
		return StatusUnknown, ErrNotInstalled
	}
}

func (s *upstart) Start() error {
	return run("initctl", "start", s.Name)
}

func (s *upstart) Stop() error {
	return run("initctl", "stop", s.Name)
}

func (s *upstart) Restart() error {
	return run("initctl", "restart", s.Name)
}

// The upstart script should stop with an INT or the Go runtime will terminate
// the program before the Stop handler can run.
//
//nolint:lll,dupword
const upstartScript = `# {{.Description}}

# 钩子说明：Config.Option["PreStartScript"] / ["PostStopScript"] 若提供，将原样注入对应 upstart script 块。

{{if .DisplayName}}description    "{{.DisplayName}}"{{end}}

{{if .HasKillStanza}}kill signal INT{{end}}
{{if .ChRoot}}chroot {{.ChRoot}}{{end}}
{{if .WorkingDirectory}}chdir {{.WorkingDirectory}}{{end}}
{{range $k, $v := .EnvVars -}}
env {{$k}}={{$v|shquote}}
{{end -}}
{{- $deps := .Config.GroupDependenciesByType -}}
{{- if .Config.StructuredDeps}}
{{- if or $deps.after $deps.require}}
start on ({{range $i, $dep := concat $deps.after $deps.require}}{{if $i}} and {{end}}started {{$dep}}{{end}})
{{- else}}
start on filesystem or runlevel [2345]
{{- end}}
{{- else}}
start on filesystem or runlevel [2345]
{{- end}}
stop on runlevel [!2345]

{{if and .UserName .HasSetUIDStanza}}setuid {{.UserName}}{{end}}

respawn
respawn limit 10 5
umask 022

console none

pre-start script
    test -x {{.Path}} || { stop; exit 0; }
{{- if index .Config.Option "PreStartScript"}}
# 自定义 pre-start 钩子：内容保持原样
{{index .Config.Option "PreStartScript"}}
{{- end}}
end script

# Start
script
	{{if .LogOutput}}
	stdout_log="{{.LogDirectory}}/{{.Name}}.out"
	stderr_log="{{.LogDirectory}}/{{.Name}}.err"
	{{end}}

	exec {{if and .UserName (not .HasSetUIDStanza)}}su -p -s /bin/sh -c "{{shcmd .Path .Arguments}}" {{.UserName}} {{else}}{{.Path}}{{range .Arguments}} {{.|cmd}}{{end}}{{end}}{{if .LogOutput}} >> $stdout_log 2>> $stderr_log{{end}}
end script
{{if index .Config.Option "PostStopScript"}}
# 自定义 post-stop 钩子：内容保持原样
post-stop script
{{index .Config.Option "PostStopScript"}}
end script
{{end}}
`
