# API 参考（godoc 风格）

以下内容基于 `github.com/darkit/daemon` 当前代码编写，注释采用 GoDoc 风格，便于直接粘贴到源码或内部 Wiki。示例涵盖常见平台差异与最佳实践。

## 0. 简洁入口

```go
// Run 用 run 函数与选项创建服务，再按 os.Args[1:] 执行控制或前台运行。
func Run(fn func(context.Context) error, opts ...ConfigOption) error

// NewConfig 使用函数式选项创建并校验 Config。
func NewConfig(opts ...ConfigOption) (*Config, error)

// NewService 接受 Interface、Runner 或 func(context.Context) error。
func NewService(impl any, c *Config) (Service, error)

// Execute 仅当首参（或 --service/--service=）是合法控制动作时 Control，否则 Run。
func Execute(s Service, args ...string) error

// Ready 通知服务管理器业务已就绪（systemd READY=1；Windows 解除 StartPending）。
func Ready() error

// Reinstall 覆盖已有服务配置；嵌入 *Config 时临时打开 Force 后 Install。
func Reinstall(s Service) error

func After(name string) Dependency
func Before(name string) Dependency
func Require(name string) Dependency
func Want(name string) Dependency
```

`Config.Name` 不能为空、不能含空格或 `/` `\`；`Timeout` 不能为负。`Status.String()` 返回 `running` / `stopped` / `unknown`。
`Control` 动作含 `install/uninstall/reinstall/start/stop/restart/status`。默认 `Install` 遇已存在配置返回 `ErrAlreadyInstalled`；`WithForce(true)` 或 `reinstall` 覆盖。`WithNotify(true)` 启用就绪通知。

## 1. StructuredDeps API

```go
// DependencyType 描述依赖的语义类别。
type DependencyType string

const (
    // DependencyAfter 软顺序依赖：在目标服务之后启动。
    DependencyAfter DependencyType = "after"
    // DependencyBefore 软顺序依赖：应在目标服务之前启动。
    DependencyBefore DependencyType = "before"
    // DependencyRequire 硬依赖：缺失即视为失败。
    DependencyRequire DependencyType = "require"
    // DependencyWant 推荐依赖：缺失不失败。
    DependencyWant DependencyType = "want"
)

// Dependency 定义结构化依赖条目。
type Dependency struct {
    Name string         // 依赖服务名称，必填。
    Type DependencyType // 依赖类型，空值默认 after。
}

// Config.StructuredDeps 提供跨平台的结构化依赖，优先于旧字段 Dependencies。
```

- 校验规则：`Name` 不能为空；`Type` 留空时自动视为 `after`；未知类型报错。
- 去重：同类型下重复 `Name` 会被折叠。
- 旧格式兼容：当同时存在 `StructuredDeps` 与含 `=` 的 `Dependencies` 时，仅以 `StructuredDeps` 生效并记录警告。

**平台差异**

- Windows：支持 `after/require/want`；`before` 被忽略并输出警告，最终映射到 SCM `Dependencies`。
- systemd：完整映射到 `After/Before/Requires/Wants`。
- OpenRC：`need`←`require`，`use`←`after|want`，`before` 直接写入 `before`。
- sysv：写入 LSB 头部的 `Required-Start` / `Should-Start` / `X-Start-Before`。
- upstart：仅支持 `after(require)` → `start on started`，其他类型忽略并告警。
- launchd：实验性软等待脚本，仅处理 `after` 与 `require`，其余类型仅告警。

**最佳实践**

- Linux 优先用 `StructuredDeps`，避免手写 unit 行；同时删除含 `=` 的旧 `Dependencies`。
- Windows 如需“启动前必须有 X”，设置 `DependencyRequire`；如仅需排序，用 `DependencyAfter`。
- 避免在跨平台配置中使用 `DependencyBefore`（Windows 不支持）。

**使用场景示例**

```go
// systemd：等待网络与 PostgreSQL，缺一则启动失败。
cfg := &service.Config{
    Name: "orders",
    StructuredDeps: []service.Dependency{
        service.After("network.target"),
        service.Require("postgresql"),
    },
}

// Windows：只做启动顺序，不阻断。
cfg.StructuredDeps = []service.Dependency{
    {Name: "Tcpip", Type: service.DependencyAfter},
    {Name: "EventLog", Type: ""}, // 空值=after
}

// OpenRC：在本机自建 logger 前启动，防止早期日志丢失。
cfg.StructuredDeps = []service.Dependency{
    {Name: "localmount", Type: service.DependencyRequire},
    {Name: "rsyslog", Type: service.DependencyBefore},
}
```

## 2. TimeoutConfig API

```go
// TimeoutConfig 定义启动、停止、重启（间隔）超时。0 值使用平台默认。
type TimeoutConfig struct {
    Start   time.Duration // 启动超时；0=默认。systemd→TimeoutStartSec，Windows 等待 Start 完成。
    Stop    time.Duration // 停止超时；0=默认。systemd/launchd 显式写入，Windows 默认为 20s。
    Restart time.Duration // 重启间隔；systemd/launchd 生效，upstart 兼容，0=默认 120s(systemd)。
}
```

**0 值行为**

- systemd：`RestartSec` 默认 120s；`TimeoutStartSec/StopSec` 省略即用 systemd 默认。
- Windows：Start 不等待；Stop 使用注册表 `WaitToKillServiceTimeout`，找不到时 20s。
- launchd：`Stop`→`ExitTimeOut`，`Restart`→`ThrottleInterval`，0 则不写入。
- upstart：仅 `Restart` 作为 `post-stop` 间隔；Start/Stop 仍由 init 默认值。

**配置建议**

- CPU/IO 密集启动（如 JVM）设置 `Start=60s`；但避免过大，防止管理器误判卡死。
- 对幂等停止流程（需完成清理）设置 `Stop=30s`，并与业务超时对齐。
- 高频崩溃服务将 `Restart` 调整到 10–30s，配合 `StartLimit*` 避免重启风暴。

**使用场景示例**

```go
// systemd：慢启动 + 慢优雅关停。
cfg.Timeout = service.TimeoutConfig{Start: 45 * time.Second, Stop: 30 * time.Second, Restart: 15 * time.Second}

// Windows：让服务最多等待 8 秒拉起依赖。
cfg.Timeout = service.TimeoutConfig{Start: 8 * time.Second}

// launchd：限制重启节流，防止日志刷屏。
cfg.Timeout = service.TimeoutConfig{Restart: 20 * time.Second}
```

## 3. Option 常量

```go
// 重启/限流相关（systemd）
const (
    OptionRestart               = "Restart"            // Restart=always|on-failure|no
    OptionRestartSec            = "RestartSec"         // 重启前等待，字符串如 "30s"
    OptionStartLimitBurst       = "StartLimitBurst"    // 窗口内最大重启次数
    OptionStartLimitIntervalSec = "StartLimitIntervalSec" // 窗口长度（秒）
)

// 生命周期钩子（systemd）
const (
    OptionExecStartPre  = "ExecStartPre"  // 启动前命令数组/字符串
    OptionExecStartPost = "ExecStartPost" // 启动后命令
    OptionExecStopPost  = "ExecStopPost"  // 停止后清理
    OptionOnFailureUnit = "OnFailureUnit" // 失败时激活的 unit 列表
)

// Windows 故障恢复
const (
    OptionOnFailure      = "OnFailure"      // restart|reboot|noaction
    OptionOnFailureDelay = "OnFailureDelay" // time.Duration / 秒数 / 字符串，默认 1s
)

// upstart 专用脚本注入
const (
    OptionPreStartScript = "PreStartScript"
    OptionPostStopScript = "PostStopScript"
)
```

**平台差异要点**

- systemd 执行 `OptionExec*` 时遵循原样字符串，不做 shell 包装；注意转义与绝对路径。
- `OptionOnFailureUnit` 仅 systemd 有效，与 Windows 的 `OptionOnFailure` 含义不同，勿混用同一配置。
- Windows 的 `OnFailureDelay` 接受 `time.Duration`、`int`（秒）、字符串；负值会报错。

**使用场景示例**

```go
// systemd：启前检查磁盘，失败激活告警单元。
cfg.Option = service.KeyValue{
    service.OptionExecStartPre:  []string{"/usr/bin/test -w /data"},
    service.OptionOnFailureUnit: []string{"alert@%n.service"},
    service.OptionRestart:       "on-failure",
    service.OptionRestartSec:    "20s",
    service.OptionStartLimitBurst:       3,
    service.OptionStartLimitIntervalSec: 60,
}

// Windows：失败 5 秒后重启一次，10 秒内错误计数清零。
cfg.Option = service.KeyValue{
    service.OptionOnFailure:      service.OnFailureRestart,
    service.OptionOnFailureDelay: 5 * time.Second,
    service.OnFailureResetPeriod: 10,
}

// upstart：启动/停止阶段注入脚本。
cfg.Option = service.KeyValue{
    service.OptionPreStartScript: "echo pre && export ENV=prod",
    service.OptionPostStopScript: "echo cleanup && rm -f /tmp/app.pid",
}
```

## 4. 日志辅助函数

```go
// GenerateLogrotateConfig 生成 logrotate 配置。
// name: 服务名，用于文件名；logPath 为空则回退 /var/log/<name>.log。
// 返回值：字符串内容，可直接写入 /etc/logrotate.d/<name>。
func GenerateLogrotateConfig(name, logPath string) string

// GenerateSystemdJournalConfig 生成 journald drop-in 片段。
// name 为空则使用 "service"；返回字符串，写入 /etc/systemd/journald.conf.d/<name>.conf。
func GenerateSystemdJournalConfig(name string) string

// GenerateWindowsEventLogConfig 生成注册事件日志源的 PowerShell 脚本。
// name: LogName（为空默认 Application）；source: 源名称，空则等于 name。
// 返回字符串，可直接保存为 .ps1 执行。
func GenerateWindowsEventLogConfig(name, source string) string
```

**使用场景示例**

```go
// Linux：安装后写入 logrotate
cfg := service.GenerateLogrotateConfig("myapp", "/var/log/myapp.log")
_ = os.WriteFile("/etc/logrotate.d/myapp", []byte(cfg), 0o644)

// systemd：为 journald 设置持久化与容量上限
jconf := service.GenerateSystemdJournalConfig("myapp")
_ = os.WriteFile("/etc/systemd/journald.conf.d/myapp.conf", []byte(jconf), 0o644)
_ = exec.Command("systemctl", "restart", "systemd-journald").Run()

// Windows：注册事件源并写入测试日志
script := service.GenerateWindowsEventLogConfig("Application", "MyApp")
_ = os.WriteFile("C:/Temp/register-eventlog.ps1", []byte(script), 0o644)
// PowerShell 管理员执行：powershell -File C:\\Temp\\register-eventlog.ps1
```

---

如需在源码内直接暴露文档，可将上方 GoDoc 片段粘贴到相应类型/函数声明前；本文件可作为外部 API 速查手册使用。
