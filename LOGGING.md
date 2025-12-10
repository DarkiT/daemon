# 日志配置指南

## logrotate 配置示例
- 使用辅助函数生成配置：
  ```go
  cfg := service.GenerateLogrotateConfig("myapp", "/var/log/myapp.log")
  os.WriteFile("/etc/logrotate.d/myapp", []byte(cfg), 0o644)
  ```
- 模板内容包含 `daily`、`rotate 7`、`compress`、`copytruncate` 等常用选项，可直接放入 `/etc/logrotate.d/`。
- 建议在服务安装阶段写入配置并执行 `logrotate -f /etc/logrotate.d/myapp` 做一次预热。

## systemd journald 最佳实践
- 生成 drop-in 片段：
  ```go
  cfg := service.GenerateSystemdJournalConfig("myapp")
  os.WriteFile("/etc/systemd/journald.conf.d/myapp.conf", []byte(cfg), 0o644)
  ```
- 运行 `systemctl restart systemd-journald` 使配置生效；查看日志 `journalctl -u myapp -f`。
- 保持 `Storage=persistent` 以启用 `/var/log/journal/`，结合 `SystemMaxUse`/`MaxRetentionSec` 控制容量。

## Windows EventLog 配置指南
- 生成 PowerShell 注册命令：
  ```go
  script := service.GenerateWindowsEventLogConfig("Application", "MyApp")
  os.WriteFile("C:/Temp/register-eventlog.ps1", []byte(script), 0o644)
  ```
- 以管理员 PowerShell 执行脚本，随后可在事件查看器的 “Application” 日志中看到源为 `MyApp` 的记录。

## 日志级别控制建议
- 服务自身 logger 仅提供 Info/Warning/Error，推荐在业务侧再包装可调整的级别（环境变量或配置文件）。
- 在 systemd 下可通过 `SYSTEMD_LOG_LEVEL`、`journalctl -p` 过滤；在 Windows 事件查看器中使用自定义视图按级别过滤。

## 常见平台日志位置
- Linux systemd：`journalctl -u <service>`；如需文件落地，可配合 logrotate 写入 `/var/log/<service>.log`。
- Linux 其他 init：通常在 `/var/log/<service>.log`，轮转交由 logrotate。
- Windows：事件查看器 → Windows 日志 → Application（或自定义 LogName）。
- macOS launchd：默认写到 `~/Library/Logs/<service>.log` 或 `system.log`，可单独指定路径后用 logrotate 处理。

## 可运行示例
- 运行 `go run ./example/logging -emit-config ./logging-config` 将生成以下文件：
  - `./logging-config/logrotate.conf`
  - `./logging-config/journald.conf`
  - `./logging-config/windows-eventlog.ps1`
- 内容即为上述辅助函数产出的配置，可直接写入对应平台位置。
