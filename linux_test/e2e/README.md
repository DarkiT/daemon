# 跨发行版真实安装与启停

在发行版容器里对 `example/run` 做：

1. 安装并检查生成的配置文件（换行、依赖、`Type=notify`）
2. 二次 `install` 失败、`reinstall` 覆盖
3. `start` → `status=running` → 进程与运行日志 → `stop` → `status=stopped`

| 路径 | 镜像 | 控制面 |
| :--- | :--- | :--- |
| SysV | `ubuntu:22.04`、`debian:12` | 真实 `/etc/init.d` + `service` |
| OpenRC | `alpine:3.20` | 真实 `rc-service` / `supervise-daemon` |
| systemd | `ubuntu:22.04`（PID1 名为 systemd） | 按生成 unit 拉起进程，并收 `READY=1` |

本环境嵌套 Docker 无法挂载 sysfs，不能跑完整 systemd PID1；systemd 路径仍走真实 Detect+Install，启停由会执行 `ExecStart` 的 `systemctl` 桩完成。

```bash
./linux_test/e2e/run.sh
```
