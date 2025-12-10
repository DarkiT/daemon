package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"syscall"
	"text/template"
	"time"
)

// 可测试的可变路径/命令。
var (
	openrcEtcDir     = "/etc"        //nolint:gochecknoglobals
	openrcInitDir    = "init.d"      //nolint:gochecknoglobals
	openrcServiceCmd = "rc-service"  //nolint:gochecknoglobals
	openrcUpdateCmd  = "rc-update"   //nolint:gochecknoglobals
	openrcLookPath   = exec.LookPath //nolint:gochecknoglobals
)

func isOpenRC() bool {
	if _, err := openrcLookPath("openrc-init"); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(openrcEtcDir, "inittab")); err == nil {
		filerc, err := os.Open(filepath.Join(openrcEtcDir, "inittab"))
		if err != nil {
			return false
		}
		defer filerc.Close()

		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(filerc)
		contents := buf.String()

		re := regexp.MustCompile(`::sysinit:.*openrc.*sysinit`)
		matches := re.FindStringSubmatch(contents)

		return len(matches) > 0
	}
	return false
}

type openrc struct {
	i        Interface
	platform string
	*Config
}

func (s *openrc) String() string {
	if len(s.DisplayName) > 0 {
		return s.DisplayName
	}
	return s.Name
}

func (s *openrc) Platform() string {
	return s.platform
}

func (s *openrc) template() *template.Template {
	customScript := s.Option.string(optionOpenRCScript, "")

	if customScript != "" {
		return template.Must(template.New("").Funcs(getTemplateFunctions()).Parse(customScript))
	}
	return template.Must(template.New("").Funcs(getTemplateFunctions()).Parse(openRCScript))
}

func newOpenRCService(i Interface, platform string, c *Config) (Service, error) {
	s := &openrc{
		i:        i,
		platform: platform,
		Config:   c,
	}
	return s, nil
}

var errNoUserServiceOpenRC = errors.New("user services are not supported on OpenRC")

func (s *openrc) configPath() (string, error) {
	if s.Option.bool(optionUserService, optionUserServiceDefault) {
		return "", errNoUserServiceOpenRC
	}

	return filepath.Join(openrcEtcDir, openrcInitDir, s.Config.Name), nil
}

func (s *openrc) Install() error {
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

	err = os.Chmod(confPath, 0o755)
	if err != nil {
		return err
	}

	path, err := s.execPath()
	if err != nil {
		return err
	}

	to := &struct {
		*Config
		Path         string
		LogDirectory string
	}{
		s.Config,
		path,
		s.Option.string(optionLogDirectory, defaultLogDirectory),
	}

	err = s.template().Execute(f, to)
	if err != nil {
		return err
	}
	// run rc-update
	return s.runAction("add")
}

func (s *openrc) Uninstall() error {
	confPath, err := s.configPath()
	if err != nil {
		return err
	}
	if err := os.Remove(confPath); err != nil {
		return err
	}
	return s.runAction("delete")
}

func (s *openrc) Logger(errs chan<- error) (Logger, error) {
	if system.Interactive() {
		return ConsoleLogger, nil
	}
	return s.SystemLogger(errs)
}

func (s *openrc) SystemLogger(errs chan<- error) (Logger, error) {
	return newSysLogger(s.Name, errs)
}

func (s *openrc) Run() error {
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

func (s *openrc) Status() (Status, error) {
	// On OpenRC, rc-service returns the following exit codes:
	// 0 - service status successful
	// 1 - service status failed, can be various reasons (not installed, etc)
	// 3 - service is stopped
	// see https://github.com/OpenRC/openrc/blob/master/src/rc-service/rc-service.c#L153-L157

	// To be able to detect whether a service is installed or not, we need to try to resolve the service
	err := run(openrcServiceCmd, "--resolve", s.Name)
	if err != nil {
		return StatusUnknown, ErrNotInstalled
	}

	_, out, err := runWithOutput(openrcServiceCmd, s.Name, "status")
	if err != nil {
		if exiterr, ok := err.(*exec.ExitError); ok {
			// The program has exited with an exit code != 0
			exitCode := exiterr.ExitCode()
			switch {
			case exitCode == 1:
				return StatusUnknown, err
			case exitCode == 3:
				return StatusStopped, nil
			default:
				return StatusUnknown, fmt.Errorf("unknown error: %v - %w", out, err)
			}
		} else {
			return StatusUnknown, err
		}
	}
	return StatusRunning, nil
}

func (s *openrc) Start() error {
	return run(openrcServiceCmd, s.Name, "start")
}

func (s *openrc) Stop() error {
	return run(openrcServiceCmd, s.Name, "stop")
}

func (s *openrc) Restart() error {
	err := s.Stop()
	if err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	return s.Start()
}

func (s *openrc) runAction(action string) error {
	return s.run(action, s.Name)
}

func (s *openrc) run(action string, args ...string) error {
	return run(openrcUpdateCmd, append([]string{action}, args...)...)
}

const openRCScript = `#!/sbin/openrc-run
supervisor=supervise-daemon
name="{{.DisplayName}}"
description="{{.Description}}"
command={{.Path|cmdEscape}}
{{- if .Arguments }}
command_args="{{range .Arguments}}{{.}} {{end}}"
{{- end }}
{{- if .UserName }}
command_user="{{.UserName}}"
{{- end }}
name=$(basename $(readlink -f $command))
supervise_daemon_args="--stdout {{.LogDirectory}}/${name}.log --stderr {{.LogDirectory}}/${name}.err"

{{range $k, $v := .EnvVars -}}
export {{$k}}={{$v|shquote}}
{{end -}}

{{- if or .StructuredDeps .Dependencies }}
depend() {
{{- if .StructuredDeps}}
{{- $deps := .GroupDependenciesByType}}
{{- if $deps.require}}need {{join $deps.require " "}}{{end}}
{{- if or $deps.after $deps.want}}use {{join (concat $deps.after $deps.want) " "}}{{end}}
{{- if $deps.before}}before {{join $deps.before " "}}{{end}}
{{- else if .Dependencies }}
{{- range $i, $dep := .Dependencies}}
{{"\t"}}{{$dep}}{{end}}
{{- end}}
}
{{- end}}
`
