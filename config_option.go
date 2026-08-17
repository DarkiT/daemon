// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import "time"

// ConfigOption 以函数式选项构造或修改 Config。
type ConfigOption func(*Config) error

// NewConfig 使用函数式选项创建并校验 Config。
func NewConfig(opts ...ConfigOption) (*Config, error) {
	c := &Config{}
	if err := c.Apply(opts...); err != nil {
		return nil, err
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// Apply 按顺序应用选项，不触发完整校验。
func (c *Config) Apply(opts ...ConfigOption) error {
	if c == nil {
		return ErrNilConfig
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(c); err != nil {
			return err
		}
	}
	return nil
}

// WithName 设置服务标识，勿含空格或路径分隔符。
func WithName(name string) ConfigOption {
	return func(c *Config) error {
		c.Name = name
		return nil
	}
}

// WithDisplayName 设置展示名称。
func WithDisplayName(name string) ConfigOption {
	return func(c *Config) error {
		c.DisplayName = name
		return nil
	}
}

// WithDescription 设置服务描述。
func WithDescription(desc string) ConfigOption {
	return func(c *Config) error {
		c.Description = desc
		return nil
	}
}

// WithUser 设置降权运行的用户。
func WithUser(user string) ConfigOption {
	return func(c *Config) error {
		c.UserName = user
		return nil
	}
}

// WithArguments 设置启动参数，覆盖已有参数。
func WithArguments(args ...string) ConfigOption {
	return func(c *Config) error {
		c.Arguments = append([]string(nil), args...)
		return nil
	}
}

// WithExecutable 设置可执行文件路径；空值表示使用当前进程。
func WithExecutable(path string) ConfigOption {
	return func(c *Config) error {
		c.Executable = path
		return nil
	}
}

// WithWorkingDirectory 设置工作目录。
func WithWorkingDirectory(dir string) ConfigOption {
	return func(c *Config) error {
		c.WorkingDirectory = dir
		return nil
	}
}

// WithChRoot 设置 chroot 目录（非 Windows）。
func WithChRoot(dir string) ConfigOption {
	return func(c *Config) error {
		c.ChRoot = dir
		return nil
	}
}

// WithEnv 注入单个环境变量。
func WithEnv(key, value string) ConfigOption {
	return func(c *Config) error {
		if c.EnvVars == nil {
			c.EnvVars = make(map[string]string)
		}
		c.EnvVars[key] = value
		return nil
	}
}

// WithEnvMap 合并环境变量。
func WithEnvMap(vars map[string]string) ConfigOption {
	return func(c *Config) error {
		if len(vars) == 0 {
			return nil
		}
		if c.EnvVars == nil {
			c.EnvVars = make(map[string]string, len(vars))
		}
		for k, v := range vars {
			c.EnvVars[k] = v
		}
		return nil
	}
}

// WithTimeout 设置启动 / 停止 / 重启超时。
func WithTimeout(t TimeoutConfig) ConfigOption {
	return func(c *Config) error {
		c.Timeout = t
		return nil
	}
}

// WithAllowSudoFallback 允许 sysv 在缺少 start-stop-daemon 时回退到 su。
func WithAllowSudoFallback(allow bool) ConfigOption {
	return func(c *Config) error {
		c.AllowSudoFallback = allow
		return nil
	}
}

// WithDependencies 追加结构化依赖。
func WithDependencies(deps ...Dependency) ConfigOption {
	return func(c *Config) error {
		c.StructuredDeps = append(c.StructuredDeps, deps...)
		return nil
	}
}

// WithAfter 追加 after 依赖。
func WithAfter(names ...string) ConfigOption {
	return appendDeps(DependencyAfter, names...)
}

// WithBefore 追加 before 依赖。
func WithBefore(names ...string) ConfigOption {
	return appendDeps(DependencyBefore, names...)
}

// WithRequire 追加 require 依赖。
func WithRequire(names ...string) ConfigOption {
	return appendDeps(DependencyRequire, names...)
}

// WithWant 追加 want 依赖。
func WithWant(names ...string) ConfigOption {
	return appendDeps(DependencyWant, names...)
}

func appendDeps(depType DependencyType, names ...string) ConfigOption {
	return func(c *Config) error {
		for _, name := range names {
			if name == "" {
				continue
			}
			c.StructuredDeps = append(c.StructuredDeps, Dependency{Name: name, Type: depType})
		}
		return nil
	}
}

// WithOption 设置单个平台 Option。
func WithOption(key string, value any) ConfigOption {
	return func(c *Config) error {
		c.ensureOption()[key] = value
		return nil
	}
}

// WithOptions 合并一组平台 Option。
func WithOptions(kv KeyValue) ConfigOption {
	return func(c *Config) error {
		if len(kv) == 0 {
			return nil
		}
		opt := c.ensureOption()
		for k, v := range kv {
			opt[k] = v
		}
		return nil
	}
}

// WithUserService 设置用户级服务（systemd user / launchd agent）。
func WithUserService(enabled bool) ConfigOption {
	return WithOption(OptionUserService, enabled)
}

// WithKeepAlive 设置 launchd KeepAlive。
func WithKeepAlive(enabled bool) ConfigOption {
	return WithOption(OptionKeepAlive, enabled)
}

// WithRunAtLoad 设置 launchd RunAtLoad。
func WithRunAtLoad(enabled bool) ConfigOption {
	return WithOption(OptionRunAtLoad, enabled)
}

// WithRestart 设置 systemd Restart 策略，如 always / on-failure / no。
func WithRestart(policy string) ConfigOption {
	return WithOption(OptionRestart, policy)
}

// WithRestartSec 设置重启间隔。
func WithRestartSec(d time.Duration) ConfigOption {
	return WithOption(OptionRestartSec, d)
}

// WithStartLimit 设置 systemd 重启限流窗口。
func WithStartLimit(burst, intervalSec int) ConfigOption {
	return func(c *Config) error {
		opt := c.ensureOption()
		opt[OptionStartLimitBurst] = burst
		opt[OptionStartLimitIntervalSec] = intervalSec
		return nil
	}
}

// WithLogOutput 启用 stdout/stderr 日志文件。
func WithLogOutput(enabled bool) ConfigOption {
	return WithOption(OptionLogOutput, enabled)
}

// WithLogDirectory 设置日志目录。
func WithLogDirectory(dir string) ConfigOption {
	return WithOption(OptionLogDirectory, dir)
}

// WithPIDFile 设置 PID 文件路径。
func WithPIDFile(path string) ConfigOption {
	return WithOption(OptionPIDFile, path)
}

// WithLimitNOFILE 设置 systemd LimitNOFILE。
func WithLimitNOFILE(n int) ConfigOption {
	return WithOption(OptionLimitNOFILE, n)
}

// WithKillMode 设置 systemd KillMode。
func WithKillMode(mode string) ConfigOption {
	return WithOption(OptionKillMode, mode)
}

// WithExecStartPre 设置 systemd ExecStartPre 命令。
func WithExecStartPre(cmds ...string) ConfigOption {
	return WithOption(OptionExecStartPre, append([]string(nil), cmds...))
}

// WithExecStartPost 设置 systemd ExecStartPost 命令。
func WithExecStartPost(cmds ...string) ConfigOption {
	return WithOption(OptionExecStartPost, append([]string(nil), cmds...))
}

// WithExecStopPost 设置 systemd ExecStopPost 命令。
func WithExecStopPost(cmds ...string) ConfigOption {
	return WithOption(OptionExecStopPost, append([]string(nil), cmds...))
}

// WithOnFailureUnit 设置 systemd 失败时激活的 unit。
func WithOnFailureUnit(units ...string) ConfigOption {
	return WithOption(OptionOnFailureUnit, append([]string(nil), units...))
}

// WithOnFailure 设置 Windows 失败恢复动作。
func WithOnFailure(action string) ConfigOption {
	return WithOption(OptionOnFailure, action)
}

// WithOnFailureDelay 设置 Windows 失败后再次尝试的延迟。
func WithOnFailureDelay(d time.Duration) ConfigOption {
	return WithOption(OptionOnFailureDelay, d)
}

// WithForce 使 Install 覆盖已有配置，用于幂等升级。
func WithForce(enabled bool) ConfigOption {
	return func(c *Config) error {
		c.Force = enabled
		return nil
	}
}

// WithNotify 启用就绪通知（systemd Type=notify，Windows 延迟报 Running）。
func WithNotify(enabled bool) ConfigOption {
	return WithOption(OptionNotify, enabled)
}
