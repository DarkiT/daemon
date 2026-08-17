---
name: darkit-service
description: >-
  Use this skill whenever writing, reviewing, or debugging Go code that runs a
  program as a system service/daemon across platforms with the daemon module
  (github.com/darkit/daemon, package service) — a hardened kardianos/service
  fork that installs and controls services via systemd / upstart / SysV / OpenRC
  / procd (Linux), launchd (macOS), the Windows Service Control Manager, and
  FreeBSD/Solaris/AIX. Trigger on: making a Go program installable as a service,
  writing install/uninstall/start/stop/restart CLI control, implementing the
  service Start/Stop lifecycle, configuring systemd unit options (Restart,
  StartLimit, ExecStartPre/Post, OnFailure), launchd KeepAlive, user-level
  services, service dependencies, or generating correct per-OS service config.
  Also use when someone mentions darkit/daemon, service.New, service.Control,
  ServiceRunner, or "run Go program as a daemon/Windows service/launchd agent".
  Emphasize correct per-OS config generation and privilege drop.
---

# darkit-service

`daemon`（`github.com/darkit/daemon`，包名 `service`）让一个 Go 程序在各平台**作为系统服务运行**：
统一的安装/控制 API 背后按平台生成正确的服务配置——Linux 的 **systemd/upstart/SysV/OpenRC/procd**、
macOS 的 **launchd**、Windows 的 **服务控制管理器(SCM)**，以及 FreeBSD/Solaris/AIX。
是 kardianos/service 的安全加固分支。

> 导入：`import service "github.com/darkit/daemon"`。

## 快速上手

优先用 `Run` + 函数式选项。仅当首参是合法控制动作（或 `--service`）时拦截；业务 flag 会落到 Run：

```go
func main() {
    err := service.Run(func(ctx context.Context) error {
        <-ctx.Done()
        return nil
    },
        service.WithName("myservice"),
        service.WithDisplayName("My Service"),
        service.WithAfter("network.target"),
        service.WithRequire("postgresql"),
        service.WithRestart("on-failure"),
        service.WithNotify(true),
    )
    if err != nil { log.Fatal(err) }
}
```

需要拆开构造时用 `NewConfig` / `NewService` / `Execute`。传统 `Interface`（Start/Stop 都必须**非阻塞**返回）仍然可用：

```go
type program struct{}

func (p *program) Start(s service.Service) error {
    go p.run() // 必须立即返回，后台工作放 goroutine
    return nil
}
func (p *program) Stop(s service.Service) error {
    return nil
}
func (p *program) run() { /* 主循环 */ }

func main() {
    cfg := &service.Config{Name: "myservice", DisplayName: "My Service"}
    s, err := service.New(&program{}, cfg)
    if err != nil { log.Fatal(err) }
    if err := service.Execute(s, os.Args[1:]...); err != nil {
        log.Fatal(err)
    }
}
```

## CLI 控制

```go
service.Execute(s, os.Args[1:]...) // 合法动作 → Control；否则 Run
service.Control(s, "install")      // install / uninstall / reinstall / start / stop / restart / status
_ = service.ValidControlActions()
_ = service.IsValidControlAction(os.Args[1])
status, _ := s.Status() // status.String() → running|stopped|unknown
_ = service.Ready()     // systemd Type=notify / Windows 延迟 Running
```

`Control` 覆盖七个动作。默认 `Install` 拒绝覆盖；`WithForce(true)` 或 `reinstall` 用于升级。系统级安装需 root / Administrator，否则 `ErrPermission`。

## Config 常用字段

| 字段 | 说明 |
| :--- | :--- |
| `Name` | 服务名（文件名/unit 名，勿含空格） |
| `DisplayName` / `Description` | 展示名 / 描述 |
| `UserName` | 以该用户身份运行（降权；systemd `User=`、launchd `UserName`、sysv `--chuid`） |
| `Arguments` | 传给可执行文件的参数 |
| `Executable` | 可执行路径（默认取当前程序） |
| `WorkingDirectory` / `ChRoot` | 工作目录 / 根目录 |
| `Dependencies` / `StructuredDeps` | 依赖（见下） |
| `EnvVars` | 注入的环境变量 |
| `Timeout` | `TimeoutConfig{Start, Stop, Restart}`，映射到各平台超时指令 |
| `AllowSudoFallback` | sysv 无 start-stop-daemon 时是否允许 su/sudo 降权回退 |
| `Force` | `Install` 覆盖已有配置，用于幂等升级 |
| `Option` | `KeyValue`，平台相关高级选项（见下） |

## 依赖：StructuredDeps（跨平台）

`StructuredDeps []Dependency`，每项 `{Name, Type}`，Type 为
`DependencyAfter/Before/Require/Want`。框架按平台映射：systemd → After/Before/Requires/Wants；
launchd 不支持依赖排序，会生成实验性软等待脚本轮询并对 before/want 仅告警。

## 平台相关高级选项（Config.Option）

用 `KeyValue`（`map[string]any`）设置。**部分键有导出常量 `service.OptionXxx`，
其余用字符串键**（下方引号内即键名）：

**systemd（导出常量）**：`OptionRestart`（默认 always）、`OptionRestartSec`、
`OptionStartLimitBurst`、`OptionStartLimitIntervalSec`、`OptionExecStartPre`、
`OptionExecStartPost`、`OptionExecStopPost`、`OptionOnFailureUnit`、`OptionPreStartScript`、
`OptionPostStopScript`。
**systemd（字符串键）**：`"KillMode"`、`"KillSignal"`、`"LimitNOFILE"`、`"ReloadSignal"`、
`"SuccessExitStatus"`、`"TimeoutStopSec"`、`"UserService"`（用户级服务，值为 bool）。

**launchd（字符串键）**：`"KeepAlive"`、`"RunAtLoad"`、`"SessionCreate"`、`"ExitTimeOut"`。

**通用（导出常量）**：`OptionForceInstall`（覆盖安装）、`OptionNotify`（就绪通知）、`OptionType`（systemd Type）。
**通用（字符串键）**：`"LogOutput"`、`"LogDirectory"`、`"PIDFile"`。

```go
cfg.Option = service.KeyValue{
    service.OptionRestart:               "on-failure",
    service.OptionStartLimitIntervalSec: 60,
    service.OptionStartLimitBurst:       3,
    service.OptionUserService:           false,
    service.OptionKeepAlive:             true,
}
```

## ServiceRunner（run-func 模式）

不想手写 Interface 时，用 `NewServiceRunner` 把一个 `func(ctx) error` 包成服务生命周期：

```go
runner := service.NewServiceRunner(func(ctx context.Context) error {
    <-ctx.Done() // ctx 取消即触发优雅停止
    return nil
})
s, _ := service.New(runner, cfg)
```

## 各 OS 配置正确性（review 要点）

- **systemd**：`StartLimitIntervalSec/StartLimitBurst` 属于 `[Unit]` 段（v230+），
  写在 `[Service]` 会被忽略；**用户级服务**（`Option` 键 `"UserService": true`）的 `[Install]` 目标是
  `default.target`，系统级才是 `multi-user.target`——本库已按此生成。
- **launchd**：plist 所有字符串值经 XML 转义；KeepAlive/RunAtLoad 为布尔，超时为整数。
- **sysv/upstart**：降权优先 `start-stop-daemon --chuid`，回退 `su -p`（受 `AllowSudoFallback` 约束），
  命令经 shell 转义防注入。
- **Windows**：通过 SCM API 注册，非文本模板。

## 关键约束（先看）

- **Start/Stop 必须非阻塞**：后台工作放 goroutine，否则 systemd/launchd 会判定启动超时。
- **UserName 降权**：设置后各平台以该用户运行；确认该用户对工作目录/日志目录有权限。
- **安装需权限**：系统级服务安装/卸载通常要 root（或 Windows 管理员）。
- **EnvVars/参数含特殊字符**：库已做各平台转义，但仍建议避免换行等异常字符。

## 进一步阅读

- `references/api.md` — Interface/Service/Config/TimeoutConfig 全字段、Control 与 Status、
  全部 Option 键、依赖类型、ServiceRunner、各平台生成配置的细节与常见坑。
