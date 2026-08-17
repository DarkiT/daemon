# daemon (service) API 参考

> 与 SKILL.md 配套的详尽参考，按需查阅。

## 目录

1. [核心类型](#核心类型)
2. [Config](#config)
3. [控制与状态](#控制与状态)
4. [依赖](#依赖)
5. [Option 键](#option-键)
6. [ServiceRunner](#servicerunner)
7. [各平台生成配置](#各平台生成配置)
8. [常见坑](#常见坑)

## 核心类型

```go
// 由业务实现：Start/Stop 必须非阻塞返回。
type Interface interface {
    Start(s Service) error
    Stop(s Service) error
}

// 平台服务句柄。
type Service interface {
    Install() error; Uninstall() error
    Start() error; Stop() error; Restart() error
    Status() (Status, error)
    Run() error
    String() string; Platform() string
    Logger(errs chan<- error) (Logger, error)
    SystemLogger(errs chan<- error) (Logger, error)
}

func New(i Interface, c *Config) (Service, error)
func NewService(impl any, c *Config) (Service, error) // Interface | Runner | func(ctx) error
func NewConfig(opts ...ConfigOption) (*Config, error)
func Run(fn func(context.Context) error, opts ...ConfigOption) error
func Execute(s Service, args ...string) error
```

## Config

```go
type Config struct {
    Name, DisplayName, Description string
    UserName          string          // 降权运行的用户
    Arguments         []string
    Executable        string          // 默认取当前程序
    Dependencies      []string        // 平台原生依赖行（如 "After=x"）
    StructuredDeps    []Dependency    // 跨平台结构化依赖（推荐）
    WorkingDirectory  string
    ChRoot            string
    Option            KeyValue        // map[string]any，平台相关高级选项
    EnvVars           map[string]string
    Timeout           TimeoutConfig   // {Start, Stop, Restart time.Duration}
    AllowSudoFallback bool            // sysv 无 start-stop-daemon 时允许 su/sudo 降权
    Force             bool            // Install 覆盖已有配置（幂等升级）
}
```

`Timeout` 映射到 systemd `TimeoutStartSec/StopSec`、`RestartSec`，launchd `ExitTimeOut/ThrottleInterval` 等。

## 控制与状态

```go
func Control(s Service, action string) error // 含 status / reinstall
func ValidControlActions() []string
func IsValidControlAction(action string) bool
func Reinstall(s Service) error
func Ready() error

// 动作常量
ControlActionInstall/Uninstall/Reinstall/Start/Stop/Restart/Status

// 状态
type Status int
StatusRunning / StatusStopped / StatusUnknown
var ErrNotInstalled // Status 在未安装时返回
var ErrAlreadyInstalled // Install 且未 Force
var ErrPermission       // 系统级安装/卸载权限不足
```

`Execute` 只拦截合法控制动作或 `--service`/`--service=`。`WithForce` / `reinstall` 覆盖已有配置；`WithNotify` + `Ready()` 发送就绪通知。

## 依赖

```go
type Dependency struct { Name string; Type DependencyType }
// DependencyAfter / DependencyBefore / DependencyRequire / DependencyWant
```

映射：systemd → After/Before/Requires/Wants；launchd 不支持排序，生成实验性软等待脚本
（after/require 轮询等待，before/want 仅告警）；sysv/upstart 映射到 LSB/upstart 依赖语法。

## Option 键

`Config.Option` 为 `KeyValue`（`map[string]any`）。部分有导出常量，其余用字符串键。

**导出常量（`service.OptionXxx`）**：
`OptionRestart`、`OptionRestartSec`、`OptionStartLimitBurst`、`OptionStartLimitIntervalSec`、
`OptionExecStartPre`、`OptionExecStartPost`、`OptionExecStopPost`、`OptionOnFailureUnit`、
`OptionOnFailure`、`OptionOnFailureDelay`、`OptionPreStartScript`、`OptionPostStopScript`。

**其余导出常量**：`OptionUserService`、`OptionKeepAlive`、`OptionRunAtLoad`、`OptionSessionCreate`、
`OptionLogOutput`、`OptionLogDirectory`、`OptionPIDFile`、`OptionLimitNOFILE`、`OptionKillMode`、
`OptionKillSignal`、`OptionReloadSignal`、`OptionSuccessExitStatus`、`OptionTimeoutStopSec`、
`OptionExitTimeOut`、`OptionRunWait`、`OptionInteractive`、`OptionPassword`、`OptionDelayedAutoStart`。

值类型按语义：布尔用 `true/false`，秒数/数量用整数，其余用字符串或 `[]string`（多条 ExecStartPre 等）。

## ServiceRunner

```go
func NewServiceRunner(runFunc func(ctx context.Context) error) *ServiceRunner
```

把一个 `func(ctx) error` 包成 `Interface`：Start 启动 goroutine 跑 runFunc，Stop 取消其 ctx。
适合不想手写 Start/Stop 状态机的场景。

## 各平台生成配置

- **systemd**：`[Unit]`/`[Service]`/`[Install]`。`StartLimitIntervalSec/StartLimitBurst` 在 `[Unit]`；
  用户级服务 `WantedBy=default.target`，系统级 `multi-user.target`；路径与参数经 `cmdEscape`，
  环境变量经 `systemdEnv` 转义。
- **launchd**：`.plist`，全部字符串值经 XML 转义（`{{html}}`）；KeepAlive/RunAtLoad 布尔、
  ExitTimeOut/ThrottleInterval 整数。依赖用软等待脚本包裹 ProgramArguments。
- **sysv/upstart/openrc**：init 脚本，降权优先 `start-stop-daemon --chuid`，回退 `su -p`
  （受 `AllowSudoFallback` 约束），命令经 shell 转义防注入。
- **Windows**：经 SCM API 注册/控制，无文本模板。
- 其余：FreeBSD rc、Solaris SMF、AIX。

## 常见坑

- **Start/Stop 阻塞** → systemd/launchd 判定启动超时；后台工作必须放 goroutine。
- **权限**：系统级安装/卸载需 root（Windows 管理员）；`UserName` 降权后注意目录权限。
- **Option 键拼写**：无导出常量的用字符串键，拼错会被静默忽略（不报错）。
- **依赖**：跨平台优先 `StructuredDeps`；launchd 的排序依赖是尽力而为（软等待），非强保证。
