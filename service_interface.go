// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"fmt"
	"strings"
)

// Interface 定义传统的服务生命周期接口。
type Interface interface {
	// Start 在服务正式进入运行态前调用，必须尽快返回。
	Start(s Service) error

	// Stop 在服务停止时调用，必须尽快完成清理。
	Stop(s Service) error
}

// Shutdowner 定义区分 stop 与 shutdown 的服务接口。
type Shutdowner interface {
	Interface
	// Shutdown 在系统整体关机或重启时调用。
	Shutdown(s Service) error
}

// Service 表示可运行、可控制的服务实例。
type Service interface { //nolint:interfacebloat
	Run() error
	Start() error
	Stop() error
	Restart() error
	Install() error
	Uninstall() error
	Logger(errs chan<- error) (Logger, error)
	SystemLogger(errs chan<- error) (Logger, error)
	String() string
	Platform() string
	Status() (Status, error)
}

// Logger 定义系统日志接口。
type Logger interface {
	Error(v ...interface{}) error
	Warning(v ...interface{}) error
	Info(v ...interface{}) error

	Errorf(format string, a ...interface{}) error
	Warningf(format string, a ...interface{}) error
	Infof(format string, a ...interface{}) error
}

// ControlAction 定义 Control 可接受的动作文本。
const (
	ControlActionStart     = "start"
	ControlActionStop      = "stop"
	ControlActionRestart   = "restart"
	ControlActionInstall   = "install"
	ControlActionUninstall = "uninstall"
	ControlActionStatus    = "status"
	ControlActionReinstall = "reinstall"
)

// ValidControlActions 返回 Control 支持的动作列表，按惯用顺序排列。
// 便于 CLI 构造帮助文本或校验用户输入的子命令。
func ValidControlActions() []string {
	return []string{
		ControlActionInstall,
		ControlActionUninstall,
		ControlActionReinstall,
		ControlActionStart,
		ControlActionStop,
		ControlActionRestart,
		ControlActionStatus,
	}
}

// IsValidControlAction 判断 action 是否为 Control / Execute 支持的动作。
func IsValidControlAction(action string) bool {
	switch action {
	case ControlActionStart, ControlActionStop, ControlActionRestart,
		ControlActionInstall, ControlActionUninstall,
		ControlActionReinstall, ControlActionStatus:
		return true
	default:
		return false
	}
}

// Control 根据动作字符串对服务发起控制操作。
func Control(s Service, action string) error {
	if isNilValue(s) {
		return ErrNilService
	}

	var err error
	switch action {
	case ControlActionStart:
		err = s.Start()
	case ControlActionStop:
		err = s.Stop()
	case ControlActionRestart:
		err = s.Restart()
	case ControlActionInstall:
		err = s.Install()
	case ControlActionUninstall:
		err = s.Uninstall()
	case ControlActionReinstall:
		err = Reinstall(s)
	case ControlActionStatus:
		return writeStatus(s)
	default:
		err = fmt.Errorf("%w: %s", ErrUnknownControlAction, action)
	}
	if err != nil {
		return fmt.Errorf("Failed to %s %v: %w", action, s, err)
	}
	return nil
}

// GenerateLogrotateConfig 生成 logrotate 配置片段。
func GenerateLogrotateConfig(name, logPath string) string {
	path := strings.TrimSpace(logPath)
	if path == "" {
		path = fmt.Sprintf("/var/log/%s.log", name)
	}

	return fmt.Sprintf(`%s {
	daily
	rotate 7
	missingok
	notifempty
	compress
	delaycompress
	copytruncate
	dateext
	dateformat -%%Y%%m%%d
	create 0640 root adm
}`, path)
}

// GenerateSystemdJournalConfig 生成 systemd journald drop-in 配置片段。
func GenerateSystemdJournalConfig(name string) string {
	journalName := strings.TrimSpace(name)
	if journalName == "" {
		journalName = "service"
	}

	return fmt.Sprintf(`[Journal]
# 持久化存储，日志落到 /var/log/journal/%s
Storage=persistent

# 存储上限和保留期
SystemMaxUse=1G
SystemKeepFree=10%%
MaxRetentionSec=2592000
Compress=yes
`, journalName)
}

// GenerateWindowsEventLogConfig 生成注册 Windows EventLog 源的 PowerShell 示例。
func GenerateWindowsEventLogConfig(name, source string) string {
	logName := strings.TrimSpace(name)
	if logName == "" {
		logName = "Application"
	}
	logSource := strings.TrimSpace(source)
	if logSource == "" {
		logSource = logName
	}

	return fmt.Sprintf(`# 以管理员身份在 PowerShell 执行，先注册日志源
New-EventLog -LogName "%s" -Source "%s"
Limit-EventLog -LogName "%s" -MaximumSize 20MB -OverflowAction OverwriteAsNeeded

# 写入测试日志
Write-EventLog -LogName "%s" -Source "%s" -EntryType Information -EventId 1000 -Message "Service started"
`, logName, logSource, logName, logName, logSource)
}
