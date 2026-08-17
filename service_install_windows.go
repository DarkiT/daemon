//go:build windows
// +build windows

// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"fmt"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

type windowsServiceHandle interface {
	Close() error
}

type windowsServiceManager interface {
	OpenService(name string) (windowsServiceHandle, error)
}

type mgrServiceManager struct {
	mgr *mgr.Mgr
}

func (m mgrServiceManager) OpenService(name string) (windowsServiceHandle, error) {
	srv, err := m.mgr.OpenService(name)
	if err != nil {
		return nil, err
	}

	return srv, nil
}

func (ws *windowsService) setEnvironmentVariablesInRegistry() error {
	if len(ws.EnvVars) == 0 {
		return nil
	}

	k, _, err := registry.CreateKey(
		registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+ws.Name,
		registry.QUERY_VALUE|registry.SET_VALUE|registry.CREATE_SUB_KEY)
	if err != nil {
		return fmt.Errorf("failed creating env var registry key, err = %v", err)
	}

	envStrings := make([]string, 0, len(ws.EnvVars))
	for k, v := range ws.EnvVars {
		envStrings = append(envStrings, k+"="+v)
	}

	if err := k.SetStringsValue("Environment", envStrings); err != nil {
		return fmt.Errorf("failed setting env var registry key, err = %v", err)
	}
	if err := k.Close(); err != nil {
		return fmt.Errorf("failed closing env var registry key, err = %v", err)
	}
	return nil
}

// 将 StructuredDeps 转换为 Windows SCM 支持的 Dependencies 列表。
// Windows 不区分依赖类型，DependencyBefore 会被跳过并输出警告。
func (ws *windowsService) convertStructuredDeps() []string {
	if len(ws.Config.StructuredDeps) == 0 {
		return ws.Config.Dependencies
	}

	ws.Config.warnLegacyDependencies(ConsoleLogger)

	deps := make([]string, 0, len(ws.Config.StructuredDeps))
	for _, dep := range ws.Config.StructuredDeps {
		depType := dep.Type
		if depType == "" {
			depType = DependencyAfter
		}

		if depType == DependencyBefore {
			_ = ConsoleLogger.Warning("Windows does not support before dependency type: " + dep.Name)
			continue
		}

		deps = append(deps, dep.Name)
	}

	return deps
}

// 校验依赖服务是否存在且可访问。
func (ws *windowsService) validateDependencies(manager windowsServiceManager, deps []string) error {
	for _, dep := range deps {
		srv, err := manager.OpenService(dep)
		if err != nil || srv == nil {
			return fmt.Errorf("dependency service %s does not exist or is unreachable: %w", dep, err)
		}

		if err := srv.Close(); err != nil {
			return fmt.Errorf("failed to stop dependency service %s: %w", dep, err)
		}
	}

	return nil
}

func (ws *windowsService) Install() error {
	exepath, err := ws.execPath()
	if err != nil {
		return err
	}

	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	s, err := m.OpenService(ws.Name)
	if err == nil {
		s.Close()
		return fmt.Errorf("service %s already exists", ws.Name)
	}

	dependencies := ws.convertStructuredDeps()

	startType := int32(mgr.StartAutomatic)
	switch ws.Option.string(StartType, ServiceStartAutomatic) {
	case ServiceStartAutomatic:
		startType = mgr.StartAutomatic
	case ServiceStartManual:
		startType = mgr.StartManual
	case ServiceStartDisabled:
		startType = mgr.StartDisabled
	default:
		startType = mgr.StartAutomatic
	}

	serviceType := windows.SERVICE_WIN32_OWN_PROCESS
	if ws.Option.bool(OptionInteractive, false) {
		serviceType |= windows.SERVICE_INTERACTIVE_PROCESS
	}

	if err := ws.validateDependencies(mgrServiceManager{mgr: m}, dependencies); err != nil {
		return err
	}

	s, err = m.CreateService(ws.Name, exepath, mgr.Config{
		DisplayName:      ws.DisplayName,
		Description:      ws.Description,
		StartType:        uint32(startType),
		ServiceStartName: ws.UserName,
		Password:         ws.Option.string(OptionPassword, ""),
		Dependencies:     dependencies,
		DelayedAutoStart: ws.Option.bool(OptionDelayedAutoStart, false),
		ServiceType:      uint32(serviceType),
	}, ws.Arguments...)
	if err != nil {
		return err
	}
	defer s.Close()

	if err := ws.setEnvironmentVariablesInRegistry(); err != nil {
		if deleteErr := s.Delete(); deleteErr != nil {
			return fmt.Errorf("failed setting environment variables: %v; rollback delete failed: %v", err, deleteErr)
		}
		return err
	}

	if onFailure := ws.Option.string(OnFailure, ""); onFailure != "" {
		delay, err := ws.parseFailureDelay()
		if err != nil {
			// 解析失败延迟出错时，回滚已创建的服务，避免残留孤儿服务导致重试撞 already exists。
			if deleteErr := s.Delete(); deleteErr != nil {
				return fmt.Errorf("failed parsing OnFailureDelay: %v; rollback delete failed: %v", err, deleteErr)
			}
			return err
		}

		var actionType int
		switch onFailure {
		case OnFailureReboot:
			actionType = mgr.ComputerReboot
		case OnFailureRestart:
			actionType = mgr.ServiceRestart
		case OnFailureNoAction:
			actionType = mgr.NoAction
		default:
			actionType = mgr.ServiceRestart
		}

		if err := s.SetRecoveryActions([]mgr.RecoveryAction{
			{
				Type:  actionType,
				Delay: delay,
			},
		}, uint32(ws.Option.int(OnFailureResetPeriod, 10))); err != nil {
			// 设置恢复动作失败时同样回滚已创建的服务，与函数其它失败分支保持一致。
			if deleteErr := s.Delete(); deleteErr != nil {
				return fmt.Errorf("failed setting recovery actions: %v; rollback delete failed: %v", err, deleteErr)
			}
			return err
		}
	}

	err = eventlog.InstallAsEventCreate(ws.Name, eventlog.Error|eventlog.Warning|eventlog.Info)
	if err != nil && !strings.Contains(err.Error(), "exists") {
		var rollbackErrs []string
		if removeErr := eventlog.Remove(ws.Name); removeErr != nil {
			rollbackErrs = append(rollbackErrs, fmt.Sprintf("RemoveEventLogSource failed: %v", removeErr))
		}
		if deleteErr := s.Delete(); deleteErr != nil {
			rollbackErrs = append(rollbackErrs, fmt.Sprintf("service delete failed: %v", deleteErr))
		}
		if len(rollbackErrs) > 0 {
			return fmt.Errorf("SetupEventLogSource() failed: %v; rollback issues: %s", err, strings.Join(rollbackErrs, "; "))
		}
		return fmt.Errorf("SetupEventLogSource() failed: %v", err)
	}

	return nil
}

func (ws *windowsService) parseFailureDelay() (time.Duration, error) {
	if raw, ok := ws.Option[OptionOnFailureDelay]; ok {
		switch v := raw.(type) {
		case time.Duration:
			if v < 0 {
				return 0, fmt.Errorf("OnFailureDelay must not be negative: %v", v)
			}
			return v, nil
		case int:
			if v < 0 {
				return 0, fmt.Errorf("OnFailureDelay must not be negative: %d", v)
			}
			return time.Duration(v) * time.Second, nil
		case string:
			d, err := time.ParseDuration(v)
			if err != nil {
				return 0, fmt.Errorf("failed to parse OnFailureDelay, expect time.Duration string: %w", err)
			}
			if d < 0 {
				return 0, fmt.Errorf("OnFailureDelay must not be negative: %v", d)
			}
			return d, nil
		default:
			return 0, fmt.Errorf("OnFailureDelay unsupported type: %T", v)
		}
	}

	delay := time.Second
	if d, err := time.ParseDuration(ws.Option.string(OnFailureDelayDuration, "1s")); err == nil {
		if d < 0 {
			return 0, fmt.Errorf("OnFailureDelayDuration must not be negative: %v", d)
		}
		delay = d
	}

	return delay, nil
}

func (ws *windowsService) Uninstall() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	s, err := m.OpenService(ws.Name)
	if err != nil {
		return fmt.Errorf("service %s is not installed", ws.Name)
	}
	defer s.Close()

	if err := s.Delete(); err != nil {
		return err
	}
	if err := eventlog.Remove(ws.Name); err != nil {
		return fmt.Errorf("RemoveEventLogSource() failed: %s", err)
	}
	return nil
}
