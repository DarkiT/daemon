# Changelog

本文件遵循 Keep a Changelog 规范，版本号遵循语义化版本。

模块路径始终为 `github.com/darkit/daemon`（无 `/v2`）。Git 标签在 `v1.2.4` 之后从未发布过 `v2.x`；此前文档将未打标签的改动误标为 `2.0.0` / `2.1.0`，现已并入 **v1.3.0**。

## [Unreleased]

### Added

- 暂无。

### Changed

- 暂无。

### Fixed

- 暂无。

## [1.3.1] - 2026-12-05

自 [v1.3.0](#130---2026-08-17) 以来的修复版本。

### Fixed

- [OpenBSD] build tag 增加 `openbsd`，修复 `defaultLogDirectory` 未定义导致的交叉编译失败；补齐基于 `rc.d(8)` / `rcctl(8)` 的服务实现与 rc.d 脚本模板。
- [OpenRC] 服务脚本模板支持 `WorkingDirectory`，生成 `directory=` 指令，Alpine 下服务进程的工作目录不再依赖未显式指定的默认值。
- [OpenRC] 加固工作目录模板的空值处理：纯换行/纯空白路径不再生成无效 `directory=" "` 指令，值经 `oneline|trim|shquote` 处理以避免脚本注入。

## [1.3.0] - 2026-08-17

自 [v1.2.4](#124---2025-07-14) 以来的全部未发布改动。含新公开 API（次版本），以及曾被误写入 `[2.0.0]` 的 StructuredDeps / Timeout / 钩子等工作。

### Added

- [跨平台] 函数式配置：`NewConfig` / `WithName` / `WithAfter` / `WithRequire` 等选项，以及 `After` / `Require` / `Before` / `Want` 依赖构造函数。
- [跨平台] 统一入口：`Run`、`Execute`、`NewService`（接受 Interface、Runner 或 `func(ctx) error`）。
- [跨平台] `Config.Validate` 校验服务名（禁止空格与路径分隔符）与负超时；`Status.String` 输出稳定状态名。
- [跨平台] 补齐 Option 导出常量（`OptionUserService`、`OptionKeepAlive`、`OptionPIDFile` 等），避免手写字符串键。
- [跨平台] `Control` / `Execute` 支持 `status`、`reinstall`；`Reinstall` 覆盖已有配置而不先卸载。
- [跨平台] `Config.Force` / `WithForce` / `OptionForceInstall`：幂等升级覆盖 unit/脚本；Windows 走 `UpdateConfig` 保留 SCM 状态。
- [跨平台] 安装前创建工作/日志/PID 目录，并在安全路径上 chown 给 `UserName`（不 chown `/var/log` 等系统目录）。
- [跨平台] 系统级安装/卸载权限预检，失败返回可 `errors.Is` 的 `ErrPermission`。
- [Linux][Windows] `WithNotify` / `service.Ready()`：systemd `Type=notify` + `sd_notify READY=1`；Windows 在 notify 模式下等就绪再报 Running。
- [跨平台] StructuredDeps / EnvVars 一致性，新增 AllowSudoFallback 与 shellEscape，覆盖 Windows/systemd/OpenRC/Upstart/SysV 依赖渲染与校验。
- [Linux][Windows][macOS] TimeoutConfig（Start/Stop/Restart）与重启策略选项落地 systemd/Windows/launchd。
- [macOS] launchd 实验性依赖软等待脚本，包装 ProgramArguments 并在超时后仅告警继续启动。
- [跨平台] 日志样板函数（logrotate/journald/EventLog）与 LOGGING.md 示例。
- [Linux] systemd ExecStartPre/ExecStartPost/ExecStopPost、OnFailureUnit 及 upstart pre-start/post-stop 钩子。
- [Windows][Linux] Session/PreShutdown 事件处理，并保证日志目录存在。

### Changed

- [跨平台] 平台 `Run()` 抽到 `runService`：`ServiceRunner` 的 `RunFunc` 返回后进程随即 Stop 退出，不再空等 SIGTERM。
- [跨平台] `KeyValue` 的 int/string 读取接受整数、JSON `float64` 与 `time.Duration`，避免 `RestartSec: 3` 被静默忽略。
- [跨平台] `Execute` 只拦截合法控制动作或 `--service`/`--service=`，不再把 `--config` 等业务参数当成 Control。
- [Windows] 非法 `StartType` 回落到 Automatic，不再写入 `SERVICE_BOOT_START`。
- [Linux] systemd 检测更严格（校验 PID1 名称），SysV 用户服务即时校验以减少误判。
- [Windows] `Stop` 超时改由 `Config.Timeout.Stop` 控制，默认 20s；不再读取系统 `WaitToKillServiceTimeout`。长停机脚本需显式设置 `Timeout.Stop`。

### Fixed

- [跨平台] `Control` 对 nil Service 与未知动作返回可 `errors.Is` 的哨兵错误。
- [跨平台] 覆盖安装失败时不再删除已有 unit/脚本，仅回滚本次新建文件。
- [Linux] systemd/OpenRC/SysV/Upstart 模板用 `kv`/`oneline` 保证每条指令独占一行，并压扁字段内换行，避免 `Type=notifyExecStart=` 这类粘连。
- [Linux] e2e 在 ubuntu/debian SysV、alpine OpenRC 上真实 start/status/stop；systemd 路径按生成 unit 拉起进程并校验 `READY=1`。
- [跨平台] 修复 stopWait 死循环、runCommand 重复 Wait、signal.Notify 泄漏、Install 回滚等问题。
- [Linux] 恢复 procd 模板函数并纠正 systemv 名称，修复模板渲染错误。

### Known Issues

- [macOS] launchd 依赖软等待为实验特性：依赖未就绪仅告警且继续启动，脚本写入失败会回退到 /tmp，需关注清理。
- [Linux] 生命周期钩子需确保脚本可执行；systemd ExecStartPre 未使用 `-` 前缀时失败会阻止启动。

## [1.2.4] - 2025-07-14

上游 kardianos/service 对齐点（`go.mod: bump sys`）。这是本仓库在 v1.3.0 之前最后一次 Git 标签。
