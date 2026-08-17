// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"sync"
	"time"
)

//nolint:gochecknoglobals
var (
	systemMu       sync.RWMutex
	system         System
	systemRegistry []System
)

var (
	// ErrNameFieldRequired 表示 Config.Name 为空。
	ErrNameFieldRequired = errors.New("Config.Name field is required.") //nolint:revive
	// ErrNilConfig 表示 Config 为 nil。
	ErrNilConfig = errors.New("Config is nil") //nolint:revive
	// ErrNilServiceInterface 表示 Interface 为 nil。
	ErrNilServiceInterface = errors.New("service Interface is nil") //nolint:revive
	// ErrNilRunner 表示 Runner 为 nil。
	ErrNilRunner = errors.New("service: Runner is nil") //nolint:revive
	// ErrNoServiceSystemDetected 表示当前环境未检测到可用的服务管理器。
	ErrNoServiceSystemDetected = errors.New("No service system detected.") //nolint:revive
	// ErrNotInstalled 表示服务尚未安装。
	ErrNotInstalled = errors.New("the service is not installed")
	// ErrNilService 表示传入的 Service 为 nil。
	ErrNilService = errors.New("service is nil")
	// ErrInvalidName 表示 Config.Name 含有空格、路径分隔符等非法字符。
	ErrInvalidName = errors.New("invalid service name")
	// ErrInvalidTimeout 表示 Timeout 含有负值。
	ErrInvalidTimeout = errors.New("invalid timeout")
	// ErrUnknownControlAction 表示 Control 收到了不支持的动作。
	ErrUnknownControlAction = errors.New("unknown control action")
	// ErrUnsupportedImplementation 表示 NewService 收到了既非 Interface 也非 Runner 的实现。
	ErrUnsupportedImplementation = errors.New("service: implementation must be Interface, Runner, or func(context.Context) error")
	// ErrAlreadyInstalled 表示服务已安装且未开启 Force 覆盖。
	ErrAlreadyInstalled = errors.New("service already installed")
	// ErrPermission 表示当前权限不足以执行系统级安装/卸载。
	ErrPermission = errors.New("insufficient privileges")
)

func isNilValue(v interface{}) bool {
	if v == nil {
		return true
	}

	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

// NewFromRunner 接收 Runner，并自动包装为 ServiceRunner 创建 Service。
func NewFromRunner(r Runner, c *Config) (Service, error) {
	if isNilValue(r) {
		return nil, ErrNilRunner
	}

	sr := NewServiceRunner(r.Run)
	return newWithInterface(sr, c)
}

// New 根据 Interface 与 Config 创建服务实例。
func New(i Interface, c *Config) (Service, error) {
	return newWithInterface(i, c)
}

func newWithInterface(si Interface, c *Config) (Service, error) {
	if c == nil {
		return nil, ErrNilConfig
	}
	if isNilValue(si) {
		return nil, ErrNilServiceInterface
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}

	currentSystem := ChosenSystem()
	if currentSystem == nil {
		return nil, ErrNoServiceSystemDetected
	}

	return currentSystem.New(si, c)
}

// KeyValue 保存平台特定 Option。
// 常见键包括 LaunchdConfig、SystemdScript、RunWait、StartType、OnFailure 等。
type KeyValue map[string]interface{}

// bool 返回布尔值 Option，不存在或类型不匹配时返回默认值。
func (kv KeyValue) bool(name string, defaultValue bool) bool {
	if v, found := kv[name]; found {
		if castValue, is := v.(bool); is {
			return castValue
		}
	}
	return defaultValue
}

// int 返回整型 Option。
// 接受常见整数类型以及整数值的 float64（JSON 数字），避免静默回落到默认值。
func (kv KeyValue) int(name string, defaultValue int) int {
	v, found := kv[name]
	if !found {
		return defaultValue
	}
	if n, ok := coerceInt(v); ok {
		return n
	}
	return defaultValue
}

// string 返回字符串 Option。
// 除 string 外，也接受整数、整数值 float64 与 time.Duration，避免 RestartSec 等键因类型被忽略。
func (kv KeyValue) string(name string, defaultValue string) string {
	v, found := kv[name]
	if !found || v == nil {
		return defaultValue
	}
	if s, ok := coerceString(v); ok {
		return s
	}
	return defaultValue
}

func coerceInt(v interface{}) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int8:
		return int(n), true
	case int16:
		return int(n), true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	case uint:
		return int(n), true
	case uint8:
		return int(n), true
	case uint16:
		return int(n), true
	case uint32:
		return int(n), true
	case uint64:
		if n > uint64(^uint(0)>>1) {
			return 0, false
		}
		return int(n), true
	case float64:
		if n != n {
			return 0, false
		}
		i := int(n)
		if float64(i) != n {
			return 0, false
		}
		return i, true
	default:
		return 0, false
	}
}

func coerceString(v interface{}) (string, bool) {
	switch n := v.(type) {
	case string:
		return n, true
	case time.Duration:
		if n%time.Second == 0 {
			return strconv.FormatInt(int64(n/time.Second), 10), true
		}
		return n.String(), true
	case fmt.Stringer:
		return n.String(), true
	default:
		if i, ok := coerceInt(v); ok {
			return strconv.Itoa(i), true
		}
		return "", false
	}
}

// float64 返回浮点型 Option，不存在或类型不匹配时返回默认值。
func (kv KeyValue) float64(name string, defaultValue float64) float64 { //nolint:unused
	if v, found := kv[name]; found {
		if castValue, is := v.(float64); is {
			return castValue
		}
	}
	return defaultValue
}

// funcSingle 返回无参函数 Option，不存在或类型不匹配时返回默认值。
func (kv KeyValue) funcSingle(name string, defaultValue func()) func() {
	if v, found := kv[name]; found {
		if castValue, is := v.(func()); is {
			return castValue
		}
	}
	return defaultValue
}

// Platform 返回当前选择的服务管理器名称。
func Platform() string {
	currentSystem := ChosenSystem()
	if currentSystem == nil {
		return ""
	}
	return currentSystem.String()
}

// Interactive 返回当前进程是否以交互模式运行。
func Interactive() bool {
	currentSystem := ChosenSystem()
	if currentSystem == nil {
		return true
	}
	return currentSystem.Interactive()
}

func newSystem(choices []System) System {
	for _, choice := range choices {
		if !choice.Detect() {
			continue
		}
		return choice
	}
	return nil
}

// ChooseSystem 按顺序注册并选择服务管理器。
func ChooseSystem(a ...System) {
	systemMu.Lock()
	defer systemMu.Unlock()

	systemRegistry = append([]System(nil), a...)
	system = newSystem(systemRegistry)
}

// ChosenSystem 返回当前选中的服务管理器。
func ChosenSystem() System {
	systemMu.RLock()
	defer systemMu.RUnlock()

	return system
}

// AvailableSystems 返回当前登记的服务管理器列表副本。
func AvailableSystems() []System {
	systemMu.RLock()
	defer systemMu.RUnlock()

	return append([]System(nil), systemRegistry...)
}

// System 表示一个可用的服务管理器实现。
type System interface {
	// String 返回服务管理器名称。
	String() string

	// Detect 返回当前环境是否支持该管理器。
	Detect() bool

	// Interactive 返回当前进程是否处于交互模式。
	Interactive() bool

	// New 基于 Interface 与 Config 创建平台服务实例。
	New(i Interface, c *Config) (Service, error)
}
