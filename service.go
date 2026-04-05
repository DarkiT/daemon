// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

// Package service 提供跨平台的服务（守护进程）管理框架。
// 支持 Windows、Linux(systemd/Upstart/SysV/OpenRC)、macOS launchd，自动检测交互/服务模式。
//
// 基本用法（Runner 接口，推荐）：
//
//	// 注意：New() 现在仅接受 Interface 类型，Runner 请使用 NewFromRunner。
//	type myService struct{}
//
//	func (m *myService) Run(ctx context.Context) error {
//	    <-ctx.Done()
//	    return nil
//	}
//
//	func main() {
//	    cfg := &service.Config{Name: "myapp"}
//	    svc, _ := service.NewFromRunner(&myService{}, cfg)
//	    _ = svc.Run()
//	}
//
// 使用 NewFromRunner（Runner 接口，推荐）：
//
//	type myService struct{}
//	func (m *myService) Run(ctx context.Context) error {
//	    <-ctx.Done()
//	    return nil
//	}
//
//	func main() {
//	    cfg := &service.Config{Name: "myapp"}
//	    svc, _ := service.NewFromRunner(&myService{}, cfg)
//	    _ = svc.Run()
//	}
//
// 函数式用法（ServiceRunner）：
//
//	runner := service.NewServiceRunner(func(ctx context.Context) error {
//	    <-ctx.Done()
//	    return nil
//	})
//	svc, _ := service.New(runner, cfg)
//	_ = svc.Run()
//
// 传统用法（Interface，向后兼容）：
//
//	type program struct{}
//	func (p *program) Start(s service.Service) error { go p.run(); return nil }
//	func (p *program) run()                          { /* 业务逻辑 */ }
//	func (p *program) Stop(s service.Service) error  { return nil }
//
// 简化用法说明：
//
// Runner 接口消除了手动管理 goroutine、channel 和 context 的样板代码。
// 与传统 Interface 相比，减少约 80% 的代码量，同时保持相同功能。
// NewFromRunner 会自动将 Runner 包装为 ServiceRunner 并调用 New 创建 Service。
//
// 三种使用方式对比：
//
// 1. Runner 接口（推荐）：实现 Run(ctx context.Context) error 方法
//   - 使用 NewFromRunner，最简洁，框架自动管理生命周期
//   - 适合大多数场景
//
// 2. ServiceRunner 函数式（快速原型）：传入 func(ctx context.Context) error
//   - 使用 NewServiceRunner 创建，再用 New 构建 Service
//   - 无需定义类型，适合快速开发，支持自定义启动/停止逻辑
//
// 3. Interface 传统方式（向后兼容）：实现 Start/Stop 方法
//   - 使用 New，需手动管理 goroutine 和退出信号
//   - 保留用于遗留代码
//
// 迁移指南（从传统 Interface 到 Runner）：
//
// 传统方式（约 30 行）：
//
//	type program struct {
//	    quit chan struct{}
//	}
//
//	func (p *program) Start(s service.Service) error {
//	    p.quit = make(chan struct{})
//	    go p.run()
//	    return nil
//	}
//
//	func (p *program) run() {
//	    for {
//	        select {
//	        case <-p.quit:
//	            return
//	        default:
//	            // 业务逻辑
//	        }
//	    }
//	}
//
//	func (p *program) Stop(s service.Service) error {
//	    close(p.quit)
//	    return nil
//	}
//
// 简化为 Runner 方式（约 10 行）：
//
//	type program struct{}
//
//	func (p *program) Run(ctx context.Context) error {
//	    for {
//	        select {
//	        case <-ctx.Done():
//	            return nil
//	        default:
//	            // 业务逻辑
//	        }
//	    }
//	}
//
// 或使用 ServiceRunner（约 5 行）：
//
//	runner := service.NewServiceRunner(func(ctx context.Context) error {
//	    <-ctx.Done()
//	    return nil
//	})
//
// 何时选择哪种方式：
//   - 新项目：优先使用 Runner 接口或 ServiceRunner
//   - 需要自定义启动/停止逻辑：使用 ServiceRunner.StartFunc/StopFunc
//   - 需要超时控制：设置 ServiceRunner.StartTimeout/StopTimeout
//   - 遗留代码：保持 Interface 方式，或渐进式迁移到 Runner
//
// Windows controls services by setting up callbacks that is non-trivial. This
// is very different than other systems. This package provides the same API
// despite the substantial differences.
// It also can be used to detect how a program is called, from an interactive
// terminal or from a service manager.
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
package service // import "github.com/darkit/daemon"

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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
	// ErrNilConfig is returned when Config is nil.
	ErrNilConfig = errors.New("Config is nil") //nolint:revive
	// ErrNilServiceInterface is returned when Interface is nil.
	ErrNilServiceInterface = errors.New("service Interface is nil") //nolint:revive
	// ErrNilRunner is returned when Runner is nil.
	ErrNilRunner = errors.New("service: Runner is nil") //nolint:revive
	// ErrNoServiceSystemDetected is returned when no system was detected.
	ErrNoServiceSystemDetected = errors.New("No service system detected.") //nolint:revive
	// ErrNotInstalled is returned when the service is not installed.
	ErrNotInstalled = errors.New("the service is not installed")
)

func isNilValue(v interface{}) bool {
	if v == nil {
		return true
	}

	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

// newWithInterface 执行公共校验并调用底层 System 构造服务。
func newWithInterface(si Interface, c *Config) (Service, error) {
	if c == nil {
		return nil, ErrNilConfig
	}
	if isNilValue(si) {
		return nil, ErrNilServiceInterface
	}
	if len(c.Name) == 0 {
		return nil, ErrNameFieldRequired
	}
	if err := c.validateStructuredDeps(); err != nil {
		return nil, err
	}
	if system == nil {
		return nil, ErrNoServiceSystemDetected
	}

	return system.New(si, c)
}

// NewFromRunner 接收 Runner，自动包装为 ServiceRunner 后创建 Service。
func NewFromRunner(r Runner, c *Config) (Service, error) {
	if isNilValue(r) {
		return nil, ErrNilRunner
	}

	sr := NewServiceRunner(r.Run)
	return newWithInterface(sr, c)
}

// New creates a new service based on a service interface and configuration.
func New(i Interface, c *Config) (Service, error) {
	return newWithInterface(i, c)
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
//   - 自定义函数内部使用 signal.NotifyContext 时，必须调用 defer stop() 清理资源
//
//   - 示例：
//     func customWait() {
//     ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
//     defer stop()
//     <-ctx.Done()
//     }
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

// Runner 接口定义了简化的服务运行模型。
// 实现此接口的类型可以直接传递给 service.New，框架会自动将其包装为 ServiceRunner，
// ServiceRunner 再实现 Interface 接口，完成完整的生命周期适配。
//
// 生命周期通过 context 管理：
//   - Run 会在独立 goroutine 中执行
//   - ctx 被取消时应立刻返回
//   - 返回的 error 会被透传到 Service.Wait / Run
//
// 示例：
//
//	type MyService struct{}
//
//	func (s *MyService) Run(ctx context.Context) error {
//	    ticker := time.NewTicker(time.Second)
//	    defer ticker.Stop()
//	    for {
//	        select {
//	        case <-ticker.C:
//	            // 业务逻辑
//	        case <-ctx.Done():
//	            return ctx.Err()
//	        }
//	    }
//	}
type Runner interface {
	Run(ctx context.Context) error
}

// ServiceRunner 提供函数式服务运行辅助，用于快速构建服务而无需定义完整类型。
//
// 支持两种使用模式：
//   - 仅提供 RunFunc：在独立 goroutine 中运行，Stop 时取消 context
//   - 提供 StartFunc + StopFunc：分别在启动和停止时执行自定义逻辑
//
// 超时配置：
//   - StartTimeout：启动超时（默认 10 秒）
//   - StopTimeout：停止超时（默认 10 秒）
//
// 示例 1（仅 RunFunc）：
//
//	runner := &ServiceRunner{
//	    RunFunc: func(ctx context.Context) error {
//	        <-ctx.Done()
//	        return nil
//	    },
//	}
//	svc, _ := service.New(runner, cfg)
//	svc.Run()
//
// 示例 2（StartFunc + StopFunc）：
//
//	runner := &ServiceRunner{
//	    StartFunc: func(ctx context.Context) error {
//	        // 初始化资源
//	        return nil
//	    },
//	    StopFunc: func(ctx context.Context) error {
//	        // 清理资源
//	        return nil
//	    },
//	}
type ServiceRunner struct {
	// RunFunc 在独立 goroutine 中运行，当 ctx 取消时应退出。
	// 如果同时设置了 StartFunc，则 RunFunc 优先级更高。
	RunFunc func(ctx context.Context) error

	// StartFunc 在服务启动时执行，应快速返回（类似 Interface.Start）。
	// 通常用于初始化资源，实际工作在后台 goroutine 中进行。
	StartFunc func(ctx context.Context) error

	// StopFunc 在服务停止时执行，应快速清理资源（类似 Interface.Stop）。
	StopFunc func(ctx context.Context) error

	// StartTimeout 指定启动超时时间，默认 10 秒。
	// 超时后返回 context.DeadlineExceeded。
	StartTimeout time.Duration

	// StopTimeout 指定停止超时时间，默认 10 秒。
	// 超时后强制取消 context。
	StopTimeout time.Duration

	// 内部状态（私有字段，由框架管理）
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	errCh  chan error
	done   chan struct{}
}

// NewServiceRunner 创建一个新的 ServiceRunner 实例。
//
// 参数：
//   - runFunc：主运行函数，在独立 goroutine 中执行
//
// 返回的 ServiceRunner 使用默认超时（启动和停止各 10 秒）。
// 可通过修改返回值的 StartTimeout 和 StopTimeout 字段自定义超时。
//
// 示例：
//
//	runner := service.NewServiceRunner(func(ctx context.Context) error {
//	    ticker := time.NewTicker(time.Second)
//	    defer ticker.Stop()
//	    for {
//	        select {
//	        case <-ticker.C:
//	            log.Println("tick")
//	        case <-ctx.Done():
//	            return nil
//	        }
//	    }
//	})
//	runner.StopTimeout = 5 * time.Second  // 自定义停止超时
func NewServiceRunner(runFunc func(ctx context.Context) error) *ServiceRunner {
	return &ServiceRunner{
		RunFunc:      runFunc,
		StartTimeout: 10 * time.Second,
		StopTimeout:  10 * time.Second,
	}
}

func (r *ServiceRunner) resetLocked() {
	r.ctx = nil
	r.cancel = nil
	r.errCh = nil
	r.done = nil
}

func (r *ServiceRunner) resetIfCurrent(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.ctx == ctx {
		r.resetLocked()
	}
}

// Start 启动服务，实现 Interface.Start。
// 如果设置了 RunFunc，会在后台 goroutine 中运行；如果设置了 StartFunc，会在当前 goroutine 中执行。
func (r *ServiceRunner) Start(_ Service) error {
	r.mu.Lock()
	// 避免重复启动导致 panic：若已存在上下文，直接返回。
	if r.ctx != nil {
		r.mu.Unlock()
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	done := make(chan struct{})
	r.ctx = ctx
	r.cancel = cancel
	r.errCh = errCh
	r.done = done
	runFunc := r.RunFunc
	startFunc := r.StartFunc
	startTimeout := r.StartTimeout
	r.mu.Unlock()

	// 优先使用 RunFunc（长期运行模式）。
	if runFunc != nil {
		go r.runWithRecovery(ctx, runFunc, errCh, done)
		return nil
	}

	// 否则使用 StartFunc（启动-停止模式）。
	if startFunc != nil {
		startCtx := ctx
		if startTimeout > 0 {
			var cancelStart context.CancelFunc
			startCtx, cancelStart = context.WithTimeout(ctx, startTimeout)
			defer cancelStart()
		}
		if err := startFunc(startCtx); err != nil {
			cancel()
			r.resetIfCurrent(ctx)
			return err
		}
	}

	return nil
}

// Stop 停止服务，实现 Interface.Stop。
// 取消 context 并等待 RunFunc 退出或执行 StopFunc。
func (r *ServiceRunner) Stop(_ Service) error {
	r.mu.Lock()
	// 未启动直接返回，避免空指针。
	if r.ctx == nil {
		r.mu.Unlock()
		return nil
	}
	ctx := r.ctx
	cancel := r.cancel
	errCh := r.errCh
	done := r.done
	runFunc := r.RunFunc
	stopFunc := r.StopFunc
	stopTimeout := r.StopTimeout
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	// 如果使用 RunFunc 模式，等待 goroutine 退出。
	if runFunc != nil {
		stopCtx := context.Background()
		if stopTimeout > 0 {
			var cancelStop context.CancelFunc
			stopCtx, cancelStop = context.WithTimeout(stopCtx, stopTimeout)
			defer cancelStop()
		}

		select {
		case <-done:
			// 正常退出
		case <-stopCtx.Done():
			return stopCtx.Err()
		}

		// 非阻塞读取运行错误。
		var runErr error
		select {
		case runErr = <-errCh:
		default:
		}
		r.resetIfCurrent(ctx)
		return runErr
	}

	// 如果使用 StartFunc/StopFunc 模式，执行 StopFunc。
	if stopFunc != nil {
		stopCtx := context.Background()
		if stopTimeout > 0 {
			var cancelStop context.CancelFunc
			stopCtx, cancelStop = context.WithTimeout(stopCtx, stopTimeout)
			defer cancelStop()
		}
		if err := stopFunc(stopCtx); err != nil {
			return err
		}
		r.resetIfCurrent(ctx)
		return nil
	}

	r.resetIfCurrent(ctx)
	return nil
}

// runWithRecovery 在 goroutine 中运行 RunFunc，捕获 panic 并传播错误。
func (r *ServiceRunner) runWithRecovery(ctx context.Context, runFunc func(context.Context) error, errCh chan error, done chan struct{}) {
	defer close(done)
	defer func() {
		if rec := recover(); rec != nil {
			select {
			case errCh <- fmt.Errorf("panic in RunFunc: %v", rec):
			default:
			}
		}
	}()

	if err := runFunc(ctx); err != nil {
		select {
		case errCh <- err:
		default:
		}
	}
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
