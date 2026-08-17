// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"
)

// 可注入的路径与文件操作，便于单元测试隔离真实 /etc。
var (
	sysvEtcDir      = "/etc"      //nolint:gochecknoglobals
	sysvInitDirName = "init.d"    //nolint:gochecknoglobals
	sysvRcDirFmt    = "rc%s.d"    //nolint:gochecknoglobals
	sysvStartPrefix = "S50"       //nolint:gochecknoglobals
	sysvStopPrefix  = "K02"       //nolint:gochecknoglobals
	sysvMkdirAll    = os.MkdirAll //nolint:gochecknoglobals
	sysvChmod       = os.Chmod    //nolint:gochecknoglobals
	sysvSymlink     = os.Symlink  //nolint:gochecknoglobals
)

type sysv struct {
	i        Interface
	platform string
	*Config
}

func newSystemVService(i Interface, platform string, c *Config) (Service, error) {
	s := &sysv{
		i:        i,
		platform: platform,
		Config:   c,
	}

	if s.Option.bool(optionUserService, optionUserServiceDefault) {
		// SysV 不支持用户服务，构造阶段即返回错误避免延迟暴露
		return nil, errNoUserServiceSystemV
	}

	return s, nil
}

func (s *sysv) String() string {
	if len(s.DisplayName) > 0 {
		return s.DisplayName
	}
	return s.Name
}

func (s *sysv) Platform() string {
	return s.platform
}

var errNoUserServiceSystemV = errors.New("User services are not supported on SystemV.") //nolint:revive

func (s *sysv) configPath() (string, error) {
	if s.Option.bool(optionUserService, optionUserServiceDefault) {
		return "", errNoUserServiceSystemV
	}

	return filepath.Join(sysvEtcDir, sysvInitDirName, s.Config.Name), nil
}

func (s *sysv) template() *template.Template {
	customScript := s.Option.string(optionSysvScript, "")

	if customScript != "" {
		return template.Must(template.New("").Funcs(getTemplateFunctions()).Parse(customScript))
	}
	return template.Must(template.New("").Funcs(getTemplateFunctions()).Parse(sysvScript))
}

func (s *sysv) Install() error {
	if err := s.Config.beginInstall(); err != nil {
		return err
	}
	confPath, err := s.configPath()
	if err != nil {
		return err
	}
	f, existed, err := openInstallFile(confPath, 0o755, s.forceInstall())
	if err != nil {
		return err
	}
	defer f.Close()

	path, err := s.execPath()
	if err != nil {
		return err
	}

	if s.Option.bool(optionLogOutput, optionLogOutputDefault) {
		if err := sysvMkdirAll(s.Option.string(optionLogDirectory, defaultLogDirectory), 0o755); err != nil {
			return err
		}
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

	s.Config.warnUnsupportedStructuredDeps(ConsoleLogger, "sysv", map[DependencyType]bool{
		DependencyAfter:   true,
		DependencyBefore:  true,
		DependencyRequire: true,
		DependencyWant:    true,
	})

	err = s.template().Execute(f, to)
	if err != nil {
		return err
	}

	if err = sysvChmod(confPath, 0o755); err != nil {
		return err
	}

	// 历史缺陷：symlink 失败被 continue 吞掉后仍 return nil，造成"虚假成功"——
	// 主脚本装了但 runlevel 软链缺失，服务开机不会自启却毫无报错。
	// 修复：聚合所有软链错误（已存在的软链视为幂等，忽略），有失败则返回错误。
	var linkErrs []error
	for _, i := range [...]string{"2", "3", "4", "5"} {
		target := filepath.Join(sysvEtcDir, fmt.Sprintf(sysvRcDirFmt, i), sysvStartPrefix+s.Name)
		if err = sysvSymlink(confPath, target); err != nil && !errors.Is(err, os.ErrExist) {
			linkErrs = append(linkErrs, fmt.Errorf("create start symlink %s: %w", target, err))
		}
	}
	for _, i := range [...]string{"0", "1", "6"} {
		target := filepath.Join(sysvEtcDir, fmt.Sprintf(sysvRcDirFmt, i), sysvStopPrefix+s.Name)
		if err = sysvSymlink(confPath, target); err != nil && !errors.Is(err, os.ErrExist) {
			linkErrs = append(linkErrs, fmt.Errorf("create stop symlink %s: %w", target, err))
		}
	}
	if len(linkErrs) > 0 {
		if rb := rollbackNewInstallFile(confPath, existed); rb != nil {
			return fmt.Errorf("install %s: rc symlink errors: %w; rollback: %v", s.Name, errors.Join(linkErrs...), rb)
		}
		return fmt.Errorf("install %s: rc symlink errors: %w", s.Name, errors.Join(linkErrs...))
	}

	return nil
}

func (s *sysv) Uninstall() error {
	if err := s.Config.beginUninstall(); err != nil {
		return err
	}
	cp, err := s.configPath()
	if err != nil {
		return err
	}
	if err := os.Remove(cp); err != nil {
		return err
	}
	// 清理 Install 时在各 runlevel 目录创建的启停软链接，避免残留悬空链接
	// （主脚本删除后这些链接会指向不存在的目标）。链接不存在时按幂等忽略。
	for _, i := range [...]string{"2", "3", "4", "5"} {
		target := filepath.Join(sysvEtcDir, fmt.Sprintf(sysvRcDirFmt, i), sysvStartPrefix+s.Name)
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, i := range [...]string{"0", "1", "6"} {
		target := filepath.Join(sysvEtcDir, fmt.Sprintf(sysvRcDirFmt, i), sysvStopPrefix+s.Name)
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *sysv) Logger(errs chan<- error) (Logger, error) {
	if system.Interactive() {
		return ConsoleLogger, nil
	}
	return s.SystemLogger(errs)
}

func (s *sysv) SystemLogger(errs chan<- error) (Logger, error) {
	return newSysLogger(s.Name, errs)
}

func (s *sysv) Run() error {
	return runService(s.i, s, s.Option)
}

func (s *sysv) Status() (Status, error) {
	_, out, err := runWithOutput("service", s.Name, "status")

	// 生成的 init 脚本在 stopped 分支会执行 `echo "Stopped"; exit 1`，
	// runWithOutput 因非零退出返回 err。若因 err != nil 直接 return，
	// 对 "Stopped" 前缀的判定就永远走不到，装好但未启动会被误报为 Unknown。
	// 因此先按脚本输出判定状态，输出无法识别时再回落到 err / ErrNotInstalled。
	switch {
	case strings.HasPrefix(out, "Running"):
		return StatusRunning, nil
	case strings.HasPrefix(out, "Stopped"):
		return StatusStopped, nil
	}

	if err != nil {
		return StatusUnknown, err
	}
	return StatusUnknown, ErrNotInstalled
}

func (s *sysv) Start() error {
	return run("service", s.Name, "start")
}

func (s *sysv) Stop() error {
	return run("service", s.Name, "stop")
}

func (s *sysv) Restart() error {
	err := s.Stop()
	if err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	return s.Start()
}

//nolint:dupword
const sysvScript = `{{- $deps := .Config.GroupDependenciesByType -}}
#!/bin/sh
# For RedHat and cousins:
# chkconfig: - 99 01
# description: {{.Description | oneline}}
# processname: {{.Path}}

### BEGIN INIT INFO
# Provides:          {{.Path}}
# Required-Start: {{join $deps.require " "}}
# Should-Start: {{join (concat $deps.after $deps.want) " "}}
{{- if $deps.before}}
# X-Start-Before: {{join $deps.before " "}}
{{- end}}
# Required-Stop:
# Default-Start:     2 3 4 5
# Default-Stop:      0 1 6
# Short-Description: {{.DisplayName | oneline}}
# Description:       {{.Description | oneline}}
### END INIT INFO

cmd="{{.Path}}{{range .Arguments}} {{.|cmd}}{{end}}"

user_name="{{.UserName}}"

name=$(basename $(readlink -f $0))
pid_file="/var/run/$name.pid"
stdout_log="{{.LogDirectory}}/$name.log"
stderr_log="{{.LogDirectory}}/$name.err"

{{range $k, $v := .EnvVars -}}
export {{$k}}={{$v|shquote}}
{{end -}}

[ -e /etc/sysconfig/$name ] && . /etc/sysconfig/$name

get_pid() {
    cat "$pid_file"
}

is_running() {
    [ -f "$pid_file" ] && cat /proc/$(get_pid)/stat > /dev/null 2>&1
}

case "$1" in
    start)
        if is_running; then
            echo "Already started"
        else
            echo "Starting $name"
            {{if .WorkingDirectory}}cd '{{.WorkingDirectory}}'{{end}}
			if [ -n "$user_name" ]; then
				if command -v start-stop-daemon >/dev/null 2>&1; then
					start-stop-daemon --start --background --make-pidfile --pidfile "$pid_file" --chuid "$user_name"{{if .WorkingDirectory}} --chdir '{{.WorkingDirectory}}'{{end}} --startas /bin/sh -- -c "$cmd >> \"$stdout_log\" 2>> \"$stderr_log\""
{{if .AllowSudoFallback}}
				elif command -v su >/dev/null 2>&1; then
					child_pid=$(su -p -s /bin/sh -c "$cmd >> \"$stdout_log\" 2>> \"$stderr_log\" & echo \\\$!" "$user_name")
					echo "$child_pid" > "$pid_file"
{{end}}
                else
                    # 安全修复：配置了 UserName 即表示该服务必须降权运行。
                    # 走到此分支说明既没有 start-stop-daemon，也没有可用的 su/sudo 降权手段
                    # （AllowSudoFallback=false 时根本不生成 su 分支）。此时绝不能以 root 静默
                    # 拉起进程——那等于把一个显式要求降权的服务提权到 root（提权漏洞）。
                    # 因此必须硬失败：打印错误并以非零码退出，拒绝降级为 root 启动。
                    echo "Error: refusing to start '$name' as root: cannot drop privileges to '$user_name'{{if .AllowSudoFallback}} (start-stop-daemon and su both unavailable){{else}} (start-stop-daemon unavailable and sudo fallback disabled){{end}}" >&2
                    exit 1
                fi
            else
                $cmd >> "$stdout_log" 2>> "$stderr_log" &
                echo $! > "$pid_file"
            fi
            if ! is_running; then
                echo "Unable to start, see $stdout_log and $stderr_log"
                exit 1
            fi
        fi
    ;;
    stop)
        if is_running; then
            echo -n "Stopping $name.."
            kill $(get_pid)
            for i in $(seq 1 10)
            do
                if ! is_running; then
                    break
                fi
                echo -n "."
                sleep 1
            done
            echo
            if is_running; then
                echo "Not stopped; may still be shutting down or shutdown may have failed"
                exit 1
            else
                echo "Stopped"
                if [ -f "$pid_file" ]; then
                    rm "$pid_file"
                fi
            fi
        else
            echo "Not running"
        fi
    ;;
    restart)
        $0 stop
        if is_running; then
            echo "Unable to stop, will not attempt to start"
            exit 1
        fi
        $0 start
    ;;
    status)
        if is_running; then
            echo "Running"
        else
            echo "Stopped"
            exit 1
        fi
    ;;
    *)
    echo "Usage: $0 {start|stop|restart|status}"
    exit 1
    ;;
esac
exit 0
`
