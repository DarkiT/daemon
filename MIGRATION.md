# 迁移指南：v1.2.x → v1.3.0

本指南列出从 **v1.2.x**（含 v1.2.4 标签）升级到 **v1.3.0** 时的行为变化、迁移步骤与故障排查。

模块路径仍是 `github.com/darkit/daemon`，没有 `/v2` 后缀，也不存在已发布的 `v2.x` 标签。此前文档把未打标签的改动写成了 v2.x，以本文件为准。

`New` / `Control` / 结构体字面量仍然可用。v1.3.0 增加推荐入口与若干默认行为收紧。

## 1. 从 v1.2.x 升级到 v1.3.0

- 依赖声明改进：`Config.StructuredDeps` 成为首选，存在时会覆盖旧的 `Dependencies`。含 `"After="` 等整行 systemd 语法的旧写法在启用 `StructuredDeps` 时会被忽略并打印警告，需要手动迁移。
- 依赖语义差异：`StructuredDeps` 将依赖拆分为 `Name`+`Type(after/before/require/want)`，跨平台映射到 systemd/OpenRC/Windows，避免平台特定语法泄漏。
- Windows 停止超时：`Stop` 超时统一由 `Config.Timeout.Stop` 控制，默认 20s；超时将立即报错（`service stop timeout after ...`），不再静默等待注册表的 `WaitToKillServiceTimeout`。若旧版本依赖更长的关闭时间，需要显式设置。
- 服务名校验：`Config.Name` 不能含空格、`/`、`\` 或控制字符；负的 `Timeout` 会在 `New` / `NewConfig` 时报错。展示名请用 `DisplayName`。
- 推荐入口：新代码可用 `service.Run(fn, WithName(...))` 或 `NewService` + `Execute`，旧的 `New` / `Control` / 结构体字面量仍然有效。
- `Execute` / `Run` 不再把任意 `os.Args[1]` 当成控制动作：`--config` 等业务参数会进入 `Run`。需要显式控制时用 `install/status/reinstall` 或 `--service=start`。
- 默认 `Install` 仍拒绝覆盖。升级请用 `reinstall`、`WithForce(true)` 或 `Config.Force`，不要先 `uninstall`（会丢掉 enable 状态）。
- systemd 就绪：`WithNotify(true)` 后在业务就绪处调用 `service.Ready()`，unit 会带 `Type=notify`。

### Dependencies → StructuredDeps 迁移示例

**旧版（v1.2.x）**

```go
cfg := &service.Config{
    Name: "demo",
    Dependencies: []string{
        "After=network.target",
        "postgres.service",
    },
}
```

**新版（v1.3.0）**

```go
cfg := &service.Config{
    Name: "demo",
    StructuredDeps: []service.Dependency{
        {Name: "network.target", Type: service.DependencyAfter},
        {Name: "postgres.service", Type: service.DependencyRequire},
    },
}
// 如需兼容未迁移代码，可保留 Dependencies，但同名条目不会再覆盖 StructuredDeps。
```

### Windows stopWait 超时调整示例

```go
cfg := &service.Config{
    Name: "win-demo",
    Timeout: service.TimeoutConfig{
        Stop: 45 * time.Second, // 需要超过默认 20s 时显式设置
    },
}
```

## 2. 迁移检查清单

- 代码：检查所有 `Config{Dependencies: ...}`，用 `StructuredDeps` 替换含 `=` 的条目；确认钩子与超时配置使用了新的字段/常量。
- 配置：systemd/Upstart/OpenRC 模板自定义脚本如依赖旧语法，更新为结构化依赖或保持单独模板；Windows 如需长时间停止，设置 `Timeout.Stop`。
- 测试：
  - 运行 `go test ./...` 验证模板与超时逻辑。
  - Windows 上手动验证长时间停止服务可按期望超时或完成。
  - Linux 上生成 unit/service 文件，确认依赖行变为 `After/Before/Requires/Wants`。

## 3. 常见迁移场景

- 简单依赖迁移

```go
// v1.2.x
Dependencies: []string{"After=network-online.target", "syslog.target"}

// v1.3.0
StructuredDeps: []service.Dependency{
    {Name: "network-online.target", Type: service.DependencyAfter},
    {Name: "syslog.target", Type: service.DependencyRequire},
}
```

- 超时配置添加

```go
Timeout: service.TimeoutConfig{
    Start:   30 * time.Second, // 防止启动卡死
    Stop:    45 * time.Second, // Windows/systemd 停止等待上限
    Restart: 10 * time.Second, // systemd/Upstart 重启间隔
}
```

- 钩子配置（保持平台语义清晰）

```go
Option: service.KeyValue{
    service.OptionExecStartPre:  []string{"/usr/bin/env precheck"},
    service.OptionExecStartPost: []string{"/usr/bin/env ready"},
    service.OptionExecStopPost:  []string{"/usr/bin/env cleanup"},
    service.OptionOnFailureUnit: "notify-admin.service", // systemd 专用
}
```

## 4. 故障排查

- 提示 “使用了旧的 Dependencies 格式（含 '='）”：移除 `After=`/`Requires=` 等整行字符串，改用 `StructuredDeps`，或删除重复的旧条目。
- 停止时报错 “service stop timeout after 20s”：将 `Timeout.Stop` 调大，或检查服务关闭钩子/长连接释放；必要时在业务代码中缩短关停路径。
- 依赖未生效：确认每个 `Dependency` 指定了 `Name` 且 `Type` 合法；重复依赖会被去重，需检查大小写与服务名拼写。
- 钩子未执行：systemd 场景下确保钩子命令可执行；Windows 需使用 `OptionOnFailure` 系列而非 `OptionOnFailureUnit`。

> 风险提示：迁移后，结构化依赖是跨平台映射的单一来源，误填类型可能导致启动顺序变化；Windows 停止超时严格化可能暴露此前被忽略的清理问题，建议先在测试环境调大 `Timeout.Stop` 并观察日志。
