// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"fmt"
	"strings"
	"time"
)

// Status 表示服务状态。
type Status byte

// 服务状态枚举。
const (
	StatusUnknown Status = iota
	StatusRunning
	StatusStopped
)

// String 返回稳定的英文状态名，便于 CLI 与日志输出。
func (s Status) String() string {
	switch s {
	case StatusRunning:
		return "running"
	case StatusStopped:
		return "stopped"
	default:
		return "unknown"
	}
}

// After 构造软顺序依赖：在 name 之后启动。
func After(name string) Dependency {
	return Dependency{Name: name, Type: DependencyAfter}
}

// Before 构造软顺序依赖：应在 name 之前启动。
func Before(name string) Dependency {
	return Dependency{Name: name, Type: DependencyBefore}
}

// Require 构造硬依赖：name 不可用时启动失败。
func Require(name string) Dependency {
	return Dependency{Name: name, Type: DependencyRequire}
}

// Want 构造推荐依赖：name 缺失时继续启动。
func Want(name string) Dependency {
	return Dependency{Name: name, Type: DependencyWant}
}

// DependencyType 描述依赖关系在不同平台上的语义映射。
type DependencyType string

const (
	// DependencyAfter 表示软顺序依赖。
	DependencyAfter DependencyType = "after"
	// DependencyBefore 表示当前服务需在目标服务之前启动。
	DependencyBefore DependencyType = "before"
	// DependencyRequire 表示硬依赖，目标不可用时当前服务启动失败。
	DependencyRequire DependencyType = "require"
	// DependencyWant 表示推荐依赖，目标缺失时继续启动。
	DependencyWant DependencyType = "want"
)

// Dependency 定义结构化依赖项。
type Dependency struct {
	Name string         // 依赖服务名称。
	Type DependencyType // 依赖类型。
}

// TimeoutConfig 定义启动、停止和重启的超时配置。
// 0 值表示使用平台默认。
type TimeoutConfig struct {
	Start   time.Duration // 启动超时时间。
	Stop    time.Duration // 停止超时时间。
	Restart time.Duration // 重启间隔时间，仅部分平台使用。
}

// Config 定义服务的基础配置。
type Config struct {
	Name        string   // 服务名，必填，建议不含空格。
	DisplayName string   // 展示名称。
	Description string   // 服务描述。
	UserName    string   // 运行用户。
	Arguments   []string // 启动参数。

	// Executable 指定服务可执行文件；为空时使用当前进程。
	Executable string

	// Dependencies 为历史字符串依赖格式。
	Dependencies []string

	// StructuredDeps 使用结构化依赖定义跨平台依赖关系，优先于 Dependencies。
	StructuredDeps []Dependency

	// 以下字段通常不在 Windows 上生效。
	WorkingDirectory string
	ChRoot           string

	// Option 保存平台特定配置。
	Option KeyValue

	// EnvVars 为服务进程注入环境变量。
	EnvVars map[string]string

	// Timeout 定义启动、停止与重启超时。
	Timeout TimeoutConfig

	// AllowSudoFallback 允许在缺少降权能力时回退到 su。
	AllowSudoFallback bool

	// Force 为 true 时 Install 覆盖已有服务配置，用于幂等升级。
	Force bool
}

// Validate 校验跨平台服务配置。
// 检查名称、超时与 StructuredDeps；合法的空 Type 会被规范为 after。
func (c *Config) Validate() error {
	if c == nil {
		return ErrNilConfig
	}
	if err := validateServiceName(c.Name); err != nil {
		return err
	}
	if err := validateTimeout(c.Timeout); err != nil {
		return err
	}
	return c.validateStructuredDeps()
}

func validateServiceName(name string) error {
	if name == "" {
		return ErrNameFieldRequired
	}
	if strings.TrimSpace(name) != name {
		return fmt.Errorf("%w: leading or trailing whitespace", ErrInvalidName)
	}
	if strings.ContainsAny(name, "/\\\x00\t\n\r ") {
		return fmt.Errorf("%w: must not contain spaces or path separators", ErrInvalidName)
	}
	if len(name) > 256 {
		return fmt.Errorf("%w: exceeds 256 characters", ErrInvalidName)
	}
	return nil
}

func validateTimeout(t TimeoutConfig) error {
	if t.Start < 0 || t.Stop < 0 || t.Restart < 0 {
		return ErrInvalidTimeout
	}
	return nil
}

func (c *Config) forceInstall() bool {
	if c == nil {
		return false
	}
	return c.Force || c.Option.bool(OptionForceInstall, false)
}

func (c *Config) setInstallForce(v bool) {
	if c != nil {
		c.Force = v
	}
}

func (c *Config) isUserService() bool {
	if c == nil {
		return false
	}
	return c.Option.bool(optionUserService, optionUserServiceDefault)
}

func (c *Config) notifyEnabled() bool {
	if c == nil {
		return false
	}
	if c.Option.bool(OptionNotify, false) {
		return true
	}
	return strings.EqualFold(c.Option.string(OptionType, ""), "notify")
}

func (c *Config) systemdType() string {
	if c.notifyEnabled() {
		return "notify"
	}
	if c == nil {
		return ""
	}
	return c.Option.string(OptionType, "")
}

func (c *Config) ensureOption() KeyValue {
	if c.Option == nil {
		c.Option = make(KeyValue)
	}
	return c.Option
}

// validateStructuredDeps 校验 StructuredDeps 配置。
func (c *Config) validateStructuredDeps() error {
	for i, dep := range c.StructuredDeps {
		if dep.Name == "" {
			return fmt.Errorf("dependency at index %d has empty name", i)
		}

		switch dep.Type {
		case DependencyAfter, DependencyBefore, DependencyRequire, DependencyWant:
		case "":
			c.StructuredDeps[i].Type = DependencyAfter
		default:
			return fmt.Errorf("invalid dependency type %q for %s", dep.Type, dep.Name)
		}
	}

	return nil
}

// hasLegacyDependencyFormat 检测是否使用了旧的 systemd 完整行依赖格式。
func (c *Config) hasLegacyDependencyFormat() bool {
	for _, dep := range c.Dependencies {
		if strings.Contains(dep, "=") {
			return true
		}
	}

	return false
}

// warnLegacyDependencies 在混用依赖格式时给出迁移提示。
func (c *Config) warnLegacyDependencies(logger Logger) {
	if logger == nil {
		return
	}

	if c.hasLegacyDependencyFormat() && len(c.StructuredDeps) > 0 {
		_ = logger.Warning("使用了旧的 Dependencies 格式（含 '='），建议迁移到 StructuredDeps")
	}
}

// groupDependenciesByType 按依赖类型分组。
func (c *Config) groupDependenciesByType() map[DependencyType][]string {
	groups := make(map[DependencyType][]string)
	seen := make(map[DependencyType]map[string]struct{})

	for _, dep := range c.StructuredDeps {
		depType := dep.Type
		if depType == "" {
			depType = DependencyAfter
		}

		if dep.Name == "" {
			continue
		}

		if _, ok := seen[depType]; !ok {
			seen[depType] = make(map[string]struct{})
		}
		if _, exists := seen[depType][dep.Name]; exists {
			continue
		}

		seen[depType][dep.Name] = struct{}{}
		groups[depType] = append(groups[depType], dep.Name)
	}

	return groups
}

// GroupDependenciesByType 以字符串键返回按类型分组的依赖，便于模板使用。
func (c *Config) GroupDependenciesByType() map[string][]string {
	grouped := make(map[string][]string)

	for depType, names := range c.groupDependenciesByType() {
		grouped[string(depType)] = append([]string(nil), names...)
	}

	return grouped
}

// warnUnsupportedStructuredDeps 记录当前平台不支持的依赖类型。
func (c *Config) warnUnsupportedStructuredDeps(
	logger Logger, platform string, supported map[DependencyType]bool,
) {
	if logger == nil || len(c.StructuredDeps) == 0 || len(supported) == 0 {
		return
	}

	for _, dep := range c.StructuredDeps {
		depType := dep.Type
		if depType == "" {
			depType = DependencyAfter
		}

		if !supported[depType] {
			_ = logger.Warningf(
				"%s: dependency type %q for %s is not supported and will be ignored",
				platform, depType, dep.Name,
			)
		}
	}
}
