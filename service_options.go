// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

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
	optionLimitNOFILEDefault = -1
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
	// OptionOnFailureUnit systemd：失败时要激活的 unit（Unit.OnFailure）。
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
