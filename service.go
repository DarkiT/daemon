// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

// Package service provides a simple way to create a system service.
// Currently supports Windows, Linux/(systemd | Upstart | SysV | OpenRC), and OSX/Launchd.
//
// Windows controls services by setting up callbacks that is non-trivial. This
// is very different than other systems. This package provides the same API
// despite the substantial differences.
// It also can be used to detect how a program is called, from an interactive
// terminal or from a service manager.
//
// Basic usage示例（最小化）：
//
//	package main
//
//	import (
//		"log"
//
//		"github.com/kardianos/service"
//	)
//
//	var logger service.Logger
//
//	type program struct{}
//
//	func (p *program) Start(s service.Service) error {
//		// Start should not block. Do the actual work async.
//		go p.run()
//		return nil
//	}
//	func (p *program) run() {
//		// Do work here
//	}
//	func (p *program) Stop(s service.Service) error {
//		// Stop should not block. Return with a few seconds.
//		return nil
//	}
//
//	func main() {
//		svcConfig := &service.Config{
//			Name:        "GoServiceTest",
//			DisplayName: "Go Service Test",
//			Description: "This is a test Go service.",
//		}
//
//		prg := &program{}
//		s, err := service.New(prg, svcConfig)
//		if err != nil {
//			log.Fatal(err)
//		}
//		logger, err = s.Logger(nil)
//		if err != nil {
//			log.Fatal(err)
//		}
//		err = s.Run()
//		if err != nil {
//			logger.Error(err)
//		}
//	}
//
// 高级示例（结构化依赖、超时及跨平台日志配置）：
//
//	import "time"
//
//	func buildConfig() *service.Config {
//		return &service.Config{
//			Name: "myapp",
//			StructuredDeps: []service.Dependency{
//				{Name: "network.target", Type: service.DependencyAfter}, // systemd/launchd 会等待网络
//				{Name: "postgresql", Type: service.DependencyRequire},   // Windows/Systemd 映射为硬依赖
//			},
//			Timeout: service.TimeoutConfig{ // 0 使用各平台默认
//				Start:   30 * time.Second,
//				Stop:    20 * time.Second,
//				Restart: 5 * time.Second,
//			},
//		}
//	}
//
// Linux 下可使用 GenerateLogrotateConfig 写入 /etc/logrotate.d/myapp，
// systemd 可将 GenerateSystemdJournalConfig 输出放到 /etc/systemd/journald.conf.d/，
// Windows 则可用 GenerateWindowsEventLogConfig 输出的 PowerShell 注册事件源。
// 平台未使用的配置安全忽略。
package service // import "github.com/kardianos/service"

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	optionKeepAlive            = "KeepAlive"
	optionKeepAliveDefault     = true
	optionRunAtLoad            = "RunAtLoad"
	optionRunAtLoadDefault     = false
	optionUserService          = "UserService"
	optionUserServiceDefault   = false
	optionSessionCreate        = "SessionCreate"
	optionSessionCreateDefault = false
	optionLogOutput            = "LogOutput"
	optionLogOutputDefault     = false
	optionPrefix               = "Prefix"
	optionPrefixDefault        = "application"
	optionExitTimeOut          = "ExitTimeOut"
	optionExitTimeOutDefault   = 0

	optionRunWait            = "RunWait"
	optionReloadSignal       = "ReloadSignal"
	optionPIDFile            = "PIDFile"
	optionLimitNOFILE        = "LimitNOFILE"
	optionLimitNOFILEDefault = -1 // -1 = don't set in configuration
	optionRestart            = "Restart"
	optionExecStartPre       = "ExecStartPre"
	optionExecStartPost      = "ExecStartPost"
	optionExecStopPost       = "ExecStopPost"
	optionOnFailureUnit      = "OnFailureUnit"
	optionKillMode           = "KillMode"
	optionKillSignal         = "KillSignal"
	optionTimeoutStopSec     = "TimeoutStopSec"

	optionSuccessExitStatus = "SuccessExitStatus"

	optionSystemdScript  = "SystemdScript"
	optionSysvScript     = "SysvScript"
	optionRCSScript      = "RCSScript"
	optionUpstartScript  = "UpstartScript"
	optionLaunchdConfig  = "LaunchdConfig"
	optionOpenRCScript   = "OpenRCScript"
	optionPreStartScript = "PreStartScript"
	optionPostStopScript = "PostStopScript"

	optionLogDirectory = "LogDirectory"
	optionRestartSec   = "RestartSec"
)

// Option* 常量提供跨平台 Option Key，便于调用方避免硬编码字符串。
const (
	// OptionRestart systemd：控制重启策略，对应 unit Restart=。
	OptionRestart = optionRestart
	// OptionRestartSec systemd：重启前延迟秒数，对应 RestartSec=。
	OptionRestartSec = optionRestartSec
	// OptionStartLimitBurst systemd：限流窗口内允许的最大重启次数，对应 StartLimitBurst=。
	OptionStartLimitBurst = "StartLimitBurst"
	// OptionStartLimitIntervalSec systemd：重启限流窗口长度（秒），对应 StartLimitIntervalSec=。
	OptionStartLimitIntervalSec = "StartLimitIntervalSec"
	// OptionExecStartPre systemd：主进程启动前执行的命令钩子，对应 Service.ExecStartPre=。
	OptionExecStartPre = optionExecStartPre
	// OptionExecStartPost systemd：主进程启动后执行的命令钩子，对应 Service.ExecStartPost=。
	OptionExecStartPost = optionExecStartPost
	// OptionExecStopPost systemd：停止完成后的清理钩子，对应 Service.ExecStopPost=。
	OptionExecStopPost = optionExecStopPost
	// OptionOnFailureUnit systemd：失败时要激活的 unit（Unit.OnFailure），与 Windows 的 OptionOnFailure（SCM 重启/重启机器/无动作恢复策略）语义不同。
	OptionOnFailureUnit = optionOnFailureUnit
	// OptionOnFailure Windows：服务失败后的恢复动作。
	OptionOnFailure = "OnFailure"
	// OptionOnFailureDelay Windows：服务失败后再次尝试前的延迟。
	OptionOnFailureDelay = "OnFailureDelay"
	// OptionPreStartScript upstart：服务启动前执行的脚本，对应 pre-start script。
	OptionPreStartScript = optionPreStartScript
	// OptionPostStopScript upstart：服务停止后执行的脚本，对应 post-stop script。
	OptionPostStopScript = optionPostStopScript
)

// Status represents service status as an byte value.
type Status byte

// Status of service represented as an byte.
const (
	StatusUnknown Status = iota // Status is unable to be determined due to an error or it was not installed.
	StatusRunning
	StatusStopped
)

// StructuredDeps 提供跨平台的结构化依赖管理，优先于字符串形式的 Dependencies。
//
// 优先级：StructuredDeps > Dependencies。
//
// 平台支持：
//   - Windows: 完整支持（映射到 SCM Dependencies）。
//   - systemd: 完整支持（After/Before/Requires/Wants）。
//   - OpenRC: 完整支持（need/use/before）。
//   - upstart: 部分支持（start on）。
//   - sysv: 部分支持（LSB 标签）。
//   - launchd: 实验性（轮询等待）。
//
// 示例：
//
//	cfg := &service.Config{
//	    Name: "myapp",
//	    StructuredDeps: []service.Dependency{
//	        {Name: "network.target", Type: service.DependencyAfter},
//	        {Name: "postgresql", Type: service.DependencyRequire},
//	    },
//	}
//
// DependencyType 描述依赖关系在不同平台上的语义映射，缺省值视为 DependencyAfter。
type DependencyType string

const (
	// DependencyAfter 表示软顺序依赖，常映射为 systemd/launchd After 或 Windows 服务依赖。
	DependencyAfter DependencyType = "after"
	// DependencyBefore 表示当前服务需在目标服务之前启动，映射为 systemd Before。
	DependencyBefore DependencyType = "before"
	// DependencyRequire 表示硬依赖，目标服务不可用时当前服务启动失败，映射为 systemd Requires 或 Windows SCM 依赖。
	DependencyRequire DependencyType = "require"
	// DependencyWant 表示推荐依赖，目标缺失时继续启动，映射为 systemd Wants。
	DependencyWant DependencyType = "want"
)

// Dependency 定义结构化依赖项，Name 为目标服务名，Type 控制顺序/强度。
type Dependency struct {
	Name string         // 依赖服务名称
	Type DependencyType // 依赖类型
}

// TimeoutConfig 定义服务启动、停止和重启的超时配置，0 值表示使用平台默认。
// Start/Stop 适用于所有平台；Restart 仅 systemd/upstart 支持，用于控制重启窗口间隔。
type TimeoutConfig struct {
	Start   time.Duration // 启动超时时间（0=使用平台默认）
	Stop    time.Duration // 停止超时时间（0=使用平台默认）
	Restart time.Duration // 重启间隔时间（仅 systemd/upstart 使用，0=使用平台默认）
}

// Config provides the setup for a Service. The Name field is required.
type Config struct {
	Name        string   // Required name of the service. No spaces suggested.
	DisplayName string   // Display name, spaces allowed.
	Description string   // Long description of service.
	UserName    string   // Run as username.
	Arguments   []string // Run with arguments.

	// Optional field to specify the executable for service.
	// If empty the current executable is used.
	Executable string

	// Array of service dependencies.
	// Not yet fully implemented on Linux or OS X:
	//  1. Support linux-systemd dependencies, just put each full line as the
	//     element of the string array, such as
	//     "After=network.target syslog.target"
	//     "Requires=syslog.target"
	//     Note, such lines will be directly appended into the [Unit] of
	//     the generated service config file, will not check their correctness.
	Dependencies []string

	// StructuredDeps 使用 Dependency 定义跨平台依赖，优先于 Dependencies；空 Type 视为 DependencyAfter，
	// Windows/systemd/OpenRC 完整支持，sysv/upstart/launchd 会忽略不支持的类型。
	StructuredDeps []Dependency

	// The following fields are not supported on Windows.
	WorkingDirectory string // Initial working directory.
	ChRoot           string

	// System specific options.
	Option KeyValue

	EnvVars map[string]string

	// Timeout 配置启动、停止、重启的超时；0 使用平台默认，Restart 仅 systemd/upstart 生效。
	Timeout TimeoutConfig

	// AllowSudoFallback 仅在缺少 start-stop-daemon 等降权能力时使用 su，默认 false 保持历史行为。
	AllowSudoFallback bool
}

// 校验 StructuredDeps 配置
func (c *Config) validateStructuredDeps() error {
	for i, dep := range c.StructuredDeps {
		if dep.Name == "" {
			return fmt.Errorf("dependency at index %d has empty name", i)
		}

		switch dep.Type {
		case DependencyAfter, DependencyBefore, DependencyRequire, DependencyWant:
			// 有效类型
		case "":
			c.StructuredDeps[i].Type = DependencyAfter
		default:
			return fmt.Errorf("invalid dependency type %q for %s", dep.Type, dep.Name)
		}
	}

	return nil
}

// 检测是否使用旧格式（systemd 完整行）
func (c *Config) hasLegacyDependencyFormat() bool {
	for _, dep := range c.Dependencies {
		if strings.Contains(dep, "=") {
			return true
		}
	}

	return false
}

// 发出迁移警告
func (c *Config) warnLegacyDependencies(logger Logger) {
	if logger == nil {
		return
	}

	if c.hasLegacyDependencyFormat() && len(c.StructuredDeps) > 0 {
		_ = logger.Warning("使用了旧的 Dependencies 格式（含 '='），建议迁移到 StructuredDeps")
	}
}

// 按类型分组依赖
func (c *Config) groupDependenciesByType() map[DependencyType][]string {
	groups := make(map[DependencyType][]string)
	seen := make(map[DependencyType]map[string]struct{})

	for _, dep := range c.StructuredDeps {
		depType := dep.Type
		if depType == "" {
			depType = DependencyAfter
		}

		if dep.Name == "" {
			continue
		}

		if _, ok := seen[depType]; !ok {
			seen[depType] = make(map[string]struct{})
		}
		if _, exists := seen[depType][dep.Name]; exists {
			continue
		}

		seen[depType][dep.Name] = struct{}{}
		groups[depType] = append(groups[depType], dep.Name)
	}

	return groups
}

// GroupDependenciesByType 按依赖类型分组（字符串键），模板使用。
func (c *Config) GroupDependenciesByType() map[string][]string {
	grouped := make(map[string][]string)

	for depType, names := range c.groupDependenciesByType() {
		grouped[string(depType)] = append([]string(nil), names...)
	}

	return grouped
}

// warnUnsupportedStructuredDeps 记录当前平台不支持的依赖类型。
func (c *Config) warnUnsupportedStructuredDeps(logger Logger, platform string, supported map[DependencyType]bool) {
	if logger == nil || len(c.StructuredDeps) == 0 || len(supported) == 0 {
		return
	}

	for _, dep := range c.StructuredDeps {
		depType := dep.Type
		if depType == "" {
			depType = DependencyAfter
		}

		if !supported[depType] {
			_ = logger.Warningf("%s: dependency type %q for %s is not supported and will be ignored", platform, depType, dep.Name)
		}
	}
}

//nolint:gochecknoglobals
var (
	systemMu       sync.RWMutex
	system         System
	systemRegistry []System
)

var (
	// ErrNameFieldRequired is returned when Config.Name is empty.
	ErrNameFieldRequired = errors.New("Config.Name field is required.") //nolint:revive
	// ErrNoServiceSystemDetected is returned when no system was detected.
	ErrNoServiceSystemDetected = errors.New("No service system detected.") //nolint:revive
	// ErrNotInstalled is returned when the service is not installed.
	ErrNotInstalled = errors.New("the service is not installed")
)

// New creates a new service based on a service interface and configuration.
func New(i Interface, c *Config) (Service, error) {
	if len(c.Name) == 0 {
		return nil, ErrNameFieldRequired
	}
	if err := c.validateStructuredDeps(); err != nil {
		return nil, err
	}
	if system == nil {
		return nil, ErrNoServiceSystemDetected
	}
	return system.New(i, c)
}

// KeyValue provides a list of system specific options.
//
//   - OS X
//
//   - LaunchdConfig string ()                 - Use custom launchd config.
//
//   - KeepAlive     bool   (true)             - Prevent the system from stopping the service automatically.
//
//   - RunAtLoad     bool   (false)            - Run the service after its job has been loaded.
//
//   - SessionCreate bool   (false)            - Create a full user session.
//
//   - Solaris
//
//   - Prefix        string ("application")    - Service FMRI prefix.
//
//   - POSIX
//
//   - UserService   bool   (false)            - Install as a current user service.
//
//   - SystemdScript string ()                 - Use custom systemd script.
//
//   - UpstartScript string ()                 - Use custom upstart script.
//
//   - SysvScript    string ()                 - Use custom sysv script.
//
//   - OpenRCScript  string ()                 - Use custom OpenRC script.
//
//   - RunWait       func() (wait for SIGNAL)  - Do not install signal but wait for this function to return.
//
//   - ReloadSignal  string () [USR1, ...]     - Signal to send on reload.
//
//   - PIDFile       string () [/run/prog.pid] - Location of the PID file.
//
//   - LogOutput     bool   (false)            - Redirect StdErr & StandardOutPath to files.
//
//   - Restart       string (always)           - How shall service be restarted.
//
//   - SuccessExitStatus string ()             - The list of exit status that shall be considered as successful,
//     in addition to the default ones.
//
//   - LogDirectory string(/var/log)           - The path to the log files directory
//
//   - Linux (systemd)
//
//   - LimitNOFILE   int    (-1)               - Maximum open files (ulimit -n)
//     (https://serverfault.com/questions/628610/increasing-nproc-for-processes-launched-by-systemd-on-centos-7)
//
//   - Windows
//
//   - DelayedAutoStart  bool (false)                - After booting, start this service after some delay.
//
//   - Password  string ()                           - Password to use when interfacing with the system service manager.
//
//   - Interactive       bool (false)                - The service can interact with the desktop. (more information https://docs.microsoft.com/en-us/windows/win32/services/interactive-services)
//
//   - DelayedAutoStart        bool (false)          - after booting start this service after some delay.
//
//   - StartType               string ("automatic")  - Start service type. (automatic | manual | disabled)
//
//   - OnFailure               string ("restart" )   - Action to perform on service failure. (restart | reboot | noaction)
//
//   - OnFailureDelayDuration  string ( "1s" )       - Delay before restarting the service, time.Duration string.
//
//   - OnFailureResetPeriod    int ( 10 )            - Reset period for errors, seconds.
//
//   - PIDFile       string () [/run/prog.pid] - Location of the PID file.
//
//   - LogOutput     bool   (false)            - Redirect StdErr & StandardOutPath to files.
//
//   - Restart       string (always)           - How shall service be restarted.
//
//   - SuccessExitStatus string ()             - The list of exit status that shall be considered as successful,
//     in addition to the default ones.
//
//   - LogDirectory string(/var/log)           - The path to the log files directory
//
// * Linux (systemd)
//   - LimitNOFILE   int    (-1)               - Maximum open files (ulimit -n)
//     (https://serverfault.com/questions/628610/increasing-nproc-for-processes-launched-by-systemd-on-centos-7)
//
// * Windows
//   - DelayedAutoStart        bool (false)                - After booting, start this service after some delay.
//   - Password                string ()                   - Password to use when interfacing with the system service manager.
//   - Interactive             bool (false)                - The service can interact with the desktop. (more information https://docs.microsoft.com/en-us/windows/win32/services/interactive-services)
//   - DelayedAutoStart        bool (false)                - After booting start this service after some delay.
//   - StartType               string ("automatic")        - Start service type. (automatic | manual | disabled)
//   - OnFailure               string ("restart" )         - Action to perform on service failure. (restart | reboot | noaction)
//   - OnFailureDelayDuration  string ( "1s" )             - Delay before restarting the service, time.Duration string.
//   - OnFailureResetPeriod    int ( 10 )                  - Reset period for errors, seconds.
//   - ExtraControls           ControlsHandler (nil, nil)  - Handle controls other than Stop and Shutdown.
//
//nolint:lll
type KeyValue map[string]interface{}

// bool returns the value of the given name, assuming the value is a boolean.
// If the value isn't found or is not of the type, the defaultValue is returned.
func (kv KeyValue) bool(name string, defaultValue bool) bool {
	if v, found := kv[name]; found {
		if castValue, is := v.(bool); is {
			return castValue
		}
	}
	return defaultValue
}

// int returns the value of the given name, assuming the value is an int.
// If the value isn't found or is not of the type, the defaultValue is returned.
func (kv KeyValue) int(name string, defaultValue int) int {
	if v, found := kv[name]; found {
		if castValue, is := v.(int); is {
			return castValue
		}
	}
	return defaultValue
}

// string returns the value of the given name, assuming the value is a string.
// If the value isn't found or is not of the type, the defaultValue is returned.
func (kv KeyValue) string(name string, defaultValue string) string {
	if v, found := kv[name]; found {
		if castValue, is := v.(string); is {
			return castValue
		}
	}
	return defaultValue
}

// float64 returns the value of the given name, assuming the value is a float64.
// If the value isn't found or is not of the type, the defaultValue is returned.
func (kv KeyValue) float64(name string, defaultValue float64) float64 { //nolint:unused
	if v, found := kv[name]; found {
		if castValue, is := v.(float64); is {
			return castValue
		}
	}
	return defaultValue
}

// funcSingle returns the value of the given name, assuming the value is a func().
// If the value isn't found or is not of the type, the defaultValue is returned.
func (kv KeyValue) funcSingle(name string, defaultValue func()) func() {
	if v, found := kv[name]; found {
		if castValue, is := v.(func()); is {
			return castValue
		}
	}
	return defaultValue
}

// Platform returns a description of the system service.
func Platform() string {
	systemMu.RLock()
	defer systemMu.RUnlock()

	if system == nil {
		return ""
	}
	return system.String()
}

// Interactive returns false if running under the OS service manager
// and true otherwise.
func Interactive() bool {
	systemMu.RLock()
	defer systemMu.RUnlock()

	if system == nil {
		return true
	}
	return system.Interactive()
}

func newSystem() System {
	for _, choice := range systemRegistry {
		if !choice.Detect() {
			continue
		}
		return choice
	}
	return nil
}

// ChooseSystem chooses a system from the given system services.
// SystemServices are considered in the order they are suggested.
// Calling this may change what Interactive and Platform return.
func ChooseSystem(a ...System) {
	systemMu.Lock()
	defer systemMu.Unlock()

	systemRegistry = a
	system = newSystem()
}

// ChosenSystem returns the system that service will use.
func ChosenSystem() System {
	systemMu.RLock()
	defer systemMu.RUnlock()

	return system
}

// AvailableSystems returns the list of system services considered
// when choosing the system service.
func AvailableSystems() []System {
	systemMu.RLock()
	defer systemMu.RUnlock()

	return systemRegistry
}

// System represents the service manager that is available.
type System interface {
	// String returns a description of the system.
	String() string

	// Detect returns true if the system is available to use.
	Detect() bool

	// Interactive returns false if running under the system service manager
	// and true otherwise.
	Interactive() bool

	// New creates a new service for this system.
	New(i Interface, c *Config) (Service, error)
}

// Interface represents the service interface for a program. Start runs before
// the hosting process is granted control and Stop runs when control is returned.
//
//  1. OS service manager executes user program.
//  2. User program sees it is executed from a service manager (IsInteractive is false).
//  3. User program calls Service.Run() which blocks.
//  4. Interface.Start() is called and quickly returns.
//  5. User program runs.
//  6. OS service manager signals the user program to stop.
//  7. Interface.Stop() is called and quickly returns.
//     - For a successful exit, os.Exit should not be called in Interface.Stop().
//  8. Service.Run returns.
//  9. User program should quickly exit.
type Interface interface {
	// Start provides a place to initiate the service. The service doesn't
	// signal a completed start until after this function returns, so the
	// Start function must not take more than a few seconds at most.
	Start(s Service) error

	// Stop provides a place to clean up program execution before it is terminated.
	// It should not take more than a few seconds to execute.
	// Stop should not call os.Exit directly in the function.
	Stop(s Service) error
}

// Shutdowner represents a service interface for a program that differentiates between "stop" and
// "shutdown". A shutdown is triggered when the whole box (not just the service) is stopped.
type Shutdowner interface {
	Interface
	// Shutdown provides a place to clean up program execution when the system is being shutdown.
	// It is essentially the same as Stop but for the case where machine is being shutdown/restarted
	// instead of just normally stopping the service. Stop won't be called when Shutdown is.
	Shutdown(s Service) error
}

// TODO: Add Configure to Service interface.

// Service represents a service that can be run or controlled.
type Service interface { //nolint:interfacebloat
	// Run should be called shortly after the program entry point.
	// After Interface.Stop has finished running, Run will stop blocking.
	// After Run stops blocking, the program must exit shortly after.
	Run() error

	// Start signals to the OS service manager the given service should start.
	Start() error

	// Stop signals to the OS service manager the given service should stop.
	Stop() error

	// Restart signals to the OS service manager the given service should stop then start.
	Restart() error

	// Install setups up the given service in the OS service manager. This may require
	// greater rights. Will return an error if it is already installed.
	Install() error

	// Uninstall removes the given service from the OS service manager. This may require
	// greater rights. Will return an error if the service is not present.
	Uninstall() error

	// Opens and returns a system logger. If the user program is running
	// interactively rather than as a service, the returned logger will write to
	// os.Stderr. If errs is non-nil errors will be sent on errs as well as
	// returned from Logger's functions.
	Logger(errs chan<- error) (Logger, error)

	// SystemLogger opens and returns a system logger. If errs is non-nil errors
	// will be sent on errs as well as returned from Logger's functions.
	SystemLogger(errs chan<- error) (Logger, error)

	// String displays the name of the service. The display name if present,
	// otherwise the name.
	String() string

	// Platform displays the name of the system that manages the service.
	// In most cases this will be the same as service.Platform().
	Platform() string

	// Status returns the current service status.
	Status() (Status, error)
}

// ControlAction list valid string texts to use in Control.
const (
	ControlActionStart     = "start"
	ControlActionStop      = "stop"
	ControlActionRestart   = "restart"
	ControlActionInstall   = "install"
	ControlActionUninstall = "uninstall"
)

// Control issues control functions to the service from a given action string.
func Control(s Service, action string) error {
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
	default:
		err = fmt.Errorf("Unknown action %s", action)
	}
	if err != nil {
		return fmt.Errorf("Failed to %s %v: %w", action, s, err)
	}
	return nil
}

// GenerateLogrotateConfig 返回 logrotate 配置片段，可直接写入 /etc/logrotate.d/<name>。
// 参数 name 用于推导默认日志路径（/var/log/<name>.log），logPath 留空时采用默认；仅 Linux/Unix 使用，其他平台可安全忽略。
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

// GenerateSystemdJournalConfig 生成 systemd journald 的 drop-in 片段，放置于 /etc/systemd/journald.conf.d/<name>.conf。
// 参数 name 作为日志目录名（默认 "service"），仅 systemd 上生效，非 systemd 平台调用后输出可忽略。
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

// GenerateWindowsEventLogConfig 返回注册 Windows EventLog 源的 PowerShell 示例。
// 参数 name 为日志名称（默认 Application），source 为空时回退为 name；仅 Windows 有意义。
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

// Logger writes to the system log.
type Logger interface {
	Error(v ...interface{}) error
	Warning(v ...interface{}) error
	Info(v ...interface{}) error

	Errorf(format string, a ...interface{}) error
	Warningf(format string, a ...interface{}) error
	Infof(format string, a ...interface{}) error
}
