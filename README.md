# service [![GoDoc](https://godoc.org/github.com/kardianos/service?status.svg)](https://godoc.org/github.com/kardianos/service) ![Coverage](https://img.shields.io/badge/coverage-81%25-brightgreen)

跨平台 Go 服务（守护进程）框架，统一 Windows、Linux（systemd/Upstart/SysV/OpenRC）、macOS launchd 的安装、启动、停止和运行接口，可自动识别交互/服务模式。

## 特性
- StructuredDeps 跨平台依赖管理（after/before/require/want 自动映射，各平台自动降级或告警）。
- TimeoutConfig 启动 / 停止 / 重启超时统一配置，未设置时采用平台默认值。
- 重启策略配置：systemd Restart/StartLimit，Windows OnFailure/Delay，保留历史 Restart 选项兼容旧版模板。
- 生命周期钩子：systemd ExecStartPre/ExecStartPost/ExecStopPost，upstart pre-start/post-stop。
- 日志配置样板：一行生成 logrotate、systemd journald、Windows EventLog 配置，详见 LOGGING.md。
- 支持安装/卸载/启动/停止/状态查询，保持 API 一致性，避免平台分支。

## 安装
- Go 模块（需要 Go 1.23+）：`go get github.com/kardianos/service@latest`
- 运行内置示例：`go run ./example/simple`

## 快速开始
```go
package main

import (
    "log"
    "time"

    "github.com/kardianos/service"
)

type program struct{ quit chan struct{} }

func (p *program) Start(s service.Service) error {
    p.quit = make(chan struct{})
    go func() {
        for {
            select {
            case <-p.quit:
                return
            default:
                time.Sleep(time.Second)
            }
        }
    }()
    return nil
}

func (p *program) Stop(service.Service) error {
    close(p.quit)
    return nil
}

func main() {
    cfg := &service.Config{
        Name:        "demo",
        DisplayName: "Demo Service",
        Description: "跨平台 demo 服务",
    }

    svc, err := service.New(&program{}, cfg)
    if err != nil {
        log.Fatal(err)
    }

    if err := svc.Run(); err != nil {
        log.Fatal(err)
    }
}
```

## 平台能力矩阵
说明：✅ 完整支持；◑ 部分支持；⏳ 实验性；— 暂不支持。

| 能力/平台 | Windows | Linux systemd | Linux Upstart | Linux SysV | Linux OpenRC | macOS launchd |
| --- | --- | --- | --- | --- | --- | --- |
| StructuredDeps | ◑（after/require/want，before 忽略并告警） | ✅ | ◑（after/require） | ✅ | ✅ | ⏳（after/require 软等待脚本） |
| TimeoutConfig | ✅（Start/Stop） | ✅（Start/Stop/RestartSec） | ◑（Restart 间隔） | — | — | — |
| 重启策略配置 | ✅（OnFailure/Delay） | ✅（Restart/StartLimit） | ◑（respawn 策略） | ◑（LSB retry） | ◑（respawn/rc-service） | — |
| 生命周期钩子 | — | ✅（ExecStartPre/Post、ExecStopPost） | ✅（pre-start/post-stop） | — | — | — |
| 日志配置样板 | ✅（EventLog 脚本） | ✅（journald + logrotate） | ✅（logrotate） | ✅ | ✅ | ✅（logrotate） |

## 新 API 示例
以下示例均复用最小实现：

```go
package main

import "github.com/kardianos/service"

type program struct{}

func (p *program) Start(service.Service) error { return nil }
func (p *program) Stop(service.Service) error  { return nil }
```

### StructuredDeps 结构化依赖
```go
package main

import "github.com/kardianos/service"

func main() {
    cfg := &service.Config{
        Name: "myapp",
        StructuredDeps: []service.Dependency{
            {Name: "network.target", Type: service.DependencyAfter},
            {Name: "postgresql", Type: service.DependencyRequire},
            {Name: "logger", Type: service.DependencyBefore},
        },
    }
    svc, _ := service.New(&program{}, cfg)
    _ = svc.Run()
}
```

### TimeoutConfig 超时配置
```go
package main

import (
    "time"

    "github.com/kardianos/service"
)

func main() {
    cfg := &service.Config{
        Name: "myapp",
        Timeout: service.TimeoutConfig{
            Start:   10 * time.Second,
            Stop:    20 * time.Second,
            Restart: 5 * time.Second,
        },
    }
    svc, _ := service.New(&program{}, cfg)
    _ = svc.Run()
}
```

### 生命周期钩子（systemd 示例）
```go
package main

import "github.com/kardianos/service"

func main() {
    cfg := &service.Config{
        Name: "myapp",
        Option: service.KeyValue{
            service.OptionExecStartPre:  []string{"/usr/local/bin/prepare.sh"},
            service.OptionExecStartPost: "echo started",
            service.OptionExecStopPost:  "rm -f /var/run/myapp.pid",
            service.OptionOnFailureUnit: []string{"alert@%n.service"},
        },
    }
    svc, _ := service.New(&program{}, cfg)
    _ = svc.Run()
}
```

### 日志配置样板
```go
// 生成 logrotate、journald、Windows EventLog 配置文件内容
files := map[string]string{
    "logrotate.conf":       service.GenerateLogrotateConfig("myapp", "/var/log/myapp.log"),
    "journald.conf":        service.GenerateSystemdJournalConfig("myapp"),
    "windows-eventlog.ps1": service.GenerateWindowsEventLogConfig("Application", "MyApp"),
}
```
更多细节见 [LOGGING.md](LOGGING.md)。

## BUGS
- Dependencies 字段在 Linux 系统与 launchd 上未完整实现（建议改用 StructuredDeps）。
- OS X 以 UserService Interactive 运行时状态检测仍不准确。
