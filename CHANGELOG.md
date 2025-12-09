# Changelog
本文件遵循 Keep a Changelog 规范，版本号遵循语义化版本。

## [2.0.0] - 2025-12-09
### Added
- [跨平台] Phase 1 核心：StructuredDeps / EnvVars 一致性，新增 AllowSudoFallback 与 shellEscape，覆盖 Windows/systemd/OpenRC/Upstart/SysV 依赖渲染与校验，补充模板测试。([fa932b79](https://github.com/kardianos/service/commit/fa932b79c6ce324e7ca50843bb7786941795cc9a))
- [Linux][Windows][macOS] Phase 2：TimeoutConfig（Start/Stop/Restart）与重启策略选项落地 systemd/Windows/launchd，默认停止超时固定 20s，补充超时与重启单测。([c2e9816a](https://github.com/kardianos/service/commit/c2e9816a789c54f6910019d87da68d058e28c506))
- [macOS] Phase 1.3：launchd 实验性依赖软等待脚本，包装 ProgramArguments 并在超时后仅告警继续启动。([49e4ee36](https://github.com/kardianos/service/commit/49e4ee367215c9dc536ecd4e2ebf591f8a0204bb))
- [跨平台] Phase 3：日志样板函数（logrotate/journald/EventLog）与 LOGGING.md 示例，logging 示例支持 `-emit-config` 生成配置。([49e4ee36](https://github.com/kardianos/service/commit/49e4ee367215c9dc536ecd4e2ebf591f8a0204bb))
- [Linux] Phase 4：systemd ExecStartPre/ExecStartPost/ExecStopPost、OnFailureUnit 及 upstart pre-start/post-stop 钩子，支持多命令与多行脚本。([0758db52](https://github.com/kardianos/service/commit/0758db520f1807aaec135ae0336036fb27f1d8d5))
- [Windows][Linux] 新增 Session/PreShutdown 事件处理并保证日志目录存在，提升服务关闭一致性。([461df197](https://github.com/kardianos/service/commit/461df197e2aee32e9d672a37f988b8eedd350172))
- [跨平台] 新增 Code Wiki 自动生成配置，打通文档发布流水线。([336c9c34](https://github.com/kardianos/service/commit/336c9c347c323c865a29d1cd65d4a57f803923b4))

### Changed
- [Linux] systemd 检测更严格（校验 PID1 名称），SysV 用户服务即时校验以减少误判。([71d60fa9](https://github.com/kardianos/service/commit/71d60fa99c277b9ffb0f74fbfbfc3b79f726e521))
- [跨平台] 新增 CI/Release 工作流与 Makefile 统一命令，覆盖 lint/test/release 管线。([c2e9816a](https://github.com/kardianos/service/commit/c2e9816a789c54f6910019d87da68d058e28c506))

### Fixed
- [跨平台] 修复 stopWait 死循环、runCommand 重复 Wait、signal.Notify 泄漏、Install 回滚等问题，整体覆盖率提升至约 80%。([71d60fa9](https://github.com/kardianos/service/commit/71d60fa99c277b9ffb0f74fbfbfc3b79f726e521))
- [Linux] 恢复 procd 模板函数并纠正 systemv 名称，修复模板渲染错误。([0e54803e](https://github.com/kardianos/service/commit/0e54803e7e15ac46154178fceef68f4f80f7d709))

### Deprecated
- 暂无。

### Removed
- 暂无。

### Security
- 暂无新增安全更新。

### Breaking Changes
- [Windows] stopWait 默认超时改为固定 20s（不再读取系统配置），长停机脚本需据此调整。([c2e9816a](https://github.com/kardianos/service/commit/c2e9816a789c54f6910019d87da68d058e28c506))

### Known Issues
- [macOS] launchd 依赖软等待为实验特性：依赖未就绪仅告警且继续启动，脚本写入失败会回退到 /tmp，需关注清理。([49e4ee36](https://github.com/kardianos/service/commit/49e4ee367215c9dc536ecd4e2ebf591f8a0204bb))
- [Linux] 生命周期钩子需确保脚本可执行；systemd ExecStartPre 未使用 `-` 前缀时失败会阻止启动。([0758db52](https://github.com/kardianos/service/commit/0758db520f1807aaec135ae0336036fb27f1d8d5))
