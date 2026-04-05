// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	version = "windows-service"

	StartType             = "StartType"
	ServiceStartManual    = "manual"
	ServiceStartDisabled  = "disabled"
	ServiceStartAutomatic = "automatic"

	OnFailure              = "OnFailure"
	OnFailureRestart       = "restart"
	OnFailureReboot        = "reboot"
	OnFailureNoAction      = "noaction"
	OnFailureDelayDuration = "OnFailureDelayDuration"
	OnFailureResetPeriod   = "OnFailureResetPeriod"

	errnoServiceDoesNotExist syscall.Errno = 1060
)

type windowsService struct {
	i Interface
	*Config

	errSync      sync.Mutex
	stopStartErr error
}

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

// WindowsLogger allows using windows specific logging methods.
type WindowsLogger struct {
	ev   *eventlog.Log
	errs chan<- error
}

// ControlsHandler provides a way to set allowed controls and handle them.
// Note that Stop and Shutdown will not be passed throw this handler, also there are no
// Start control. User must handle Star, Stop and Shutdown with base service Interface.
type ControlsHandler struct {
	Changes <-chan svc.Accepted
	Handler func(request svc.ChangeRequest) svc.Status
}

// winControls is a helper function to extract ControlsHandler from Config
func (kv KeyValue) winControls() ControlsHandler {
	const extraControlsName = "ExtraControls"
	if v, found := kv[extraControlsName]; found {
		if castValue, is := v.(ControlsHandler); is {
			return castValue
		}
	}
	return ControlsHandler{
		Changes: nil,
		Handler: func(req svc.ChangeRequest) svc.Status {
			return req.CurrentStatus
		},
	}
}

type windowsSystem struct{}

func (windowsSystem) String() string {
	return version
}

func (windowsSystem) Detect() bool {
	return true
}

func (windowsSystem) Interactive() bool {
	return interactive
}

func (windowsSystem) New(i Interface, c *Config) (Service, error) {
	ws := &windowsService{
		i:      i,
		Config: c,
	}
	return ws, nil
}

func init() {
	ChooseSystem(windowsSystem{})
}

func (l WindowsLogger) send(err error) error {
	if err == nil {
		return nil
	}
	if l.errs != nil {
		l.errs <- err
	}
	return err
}

// Error logs an error message.
func (l WindowsLogger) Error(v ...interface{}) error {
	return l.send(l.ev.Error(3, fmt.Sprint(v...)))
}

// Warning logs an warning message.
func (l WindowsLogger) Warning(v ...interface{}) error {
	return l.send(l.ev.Warning(2, fmt.Sprint(v...)))
}

// Info logs an info message.
func (l WindowsLogger) Info(v ...interface{}) error {
	return l.send(l.ev.Info(1, fmt.Sprint(v...)))
}

// Errorf logs an error message.
func (l WindowsLogger) Errorf(format string, a ...interface{}) error {
	return l.send(l.ev.Error(3, fmt.Sprintf(format, a...)))
}

// Warningf logs an warning message.
func (l WindowsLogger) Warningf(format string, a ...interface{}) error {
	return l.send(l.ev.Warning(2, fmt.Sprintf(format, a...)))
}

// Infof logs an info message.
func (l WindowsLogger) Infof(format string, a ...interface{}) error {
	return l.send(l.ev.Info(1, fmt.Sprintf(format, a...)))
}

// NError logs an error message and an event ID.
func (l WindowsLogger) NError(eventID uint32, v ...interface{}) error {
	return l.send(l.ev.Error(eventID, fmt.Sprint(v...)))
}

// NWarning logs an warning message and an event ID.
func (l WindowsLogger) NWarning(eventID uint32, v ...interface{}) error {
	return l.send(l.ev.Warning(eventID, fmt.Sprint(v...)))
}

// NInfo logs an info message and an event ID.
func (l WindowsLogger) NInfo(eventID uint32, v ...interface{}) error {
	return l.send(l.ev.Info(eventID, fmt.Sprint(v...)))
}

// NErrorf logs an error message and an event ID.
func (l WindowsLogger) NErrorf(eventID uint32, format string, a ...interface{}) error {
	return l.send(l.ev.Error(eventID, fmt.Sprintf(format, a...)))
}

// NWarningf logs an warning message and an event ID.
func (l WindowsLogger) NWarningf(eventID uint32, format string, a ...interface{}) error {
	return l.send(l.ev.Warning(eventID, fmt.Sprintf(format, a...)))
}

// NInfof logs an info message and an event ID.
func (l WindowsLogger) NInfof(eventID uint32, format string, a ...interface{}) error {
	return l.send(l.ev.Info(eventID, fmt.Sprintf(format, a...)))
}

var interactive = false

func init() {
	isService, err := svc.IsWindowsService()
	if err != nil {
		panic(err)
	}
	interactive = !isService
}

func (ws *windowsService) String() string {
	if len(ws.DisplayName) > 0 {
		return ws.DisplayName
	}
	return ws.Name
}

func (ws *windowsService) Platform() string {
	return version
}

func (ws *windowsService) setError(err error) {
	ws.errSync.Lock()
	defer ws.errSync.Unlock()
	ws.stopStartErr = err
}

func (ws *windowsService) getError() error {
	ws.errSync.Lock()
	defer ws.errSync.Unlock()
	return ws.stopStartErr
}

type changesWrapper struct {
	change chan<- svc.Status
	last   *svc.Status
}

func (w *changesWrapper) set(st svc.Status) {
	w.last = &st
	w.change <- st
}

func (w *changesWrapper) get() *svc.Status {
	return w.last
}

func wrapChanges(ch chan<- svc.Status) *changesWrapper {
	return &changesWrapper{
		change: ch,
	}
}

func (ws *windowsService) Execute(args []string, r <-chan svc.ChangeRequest, changesCh chan<- svc.Status) (bool, uint32) {
	controls := ws.Config.Option.winControls()

	changes := wrapChanges(changesCh)
	changes.set(svc.Status{State: svc.StartPending})

	if err := ws.i.Start(ws); err != nil {
		ws.setError(err)
		return true, 1
	}

	cmdsAccepted := svc.AcceptStop | svc.AcceptShutdown | svc.AcceptSessionChange | svc.AcceptPreShutdown
	// give service a chance to init with proper accepts
	// if it has nothing to init (or had no time to decide) we use defaults
	select {
	case cmdsAccepted = <-controls.Changes:
	default:
	}

	changes.set(svc.Status{State: svc.Running, Accepts: cmdsAccepted})
	err := ws.run(r, changes, controls)
	if err != nil {
		ws.setError(err)
		return true, 2
	}

	return false, 0
}

func (ws *windowsService) run(r <-chan svc.ChangeRequest, changes *changesWrapper, controls ControlsHandler) error {
	for {
		select {
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				changes.set(c.CurrentStatus)
			case svc.PreShutdown:
				changes.set(svc.Status{State: svc.StopPending})
				if err := ws.i.Stop(ws); err != nil {
					return err
				}
				return nil
			case svc.Stop:
				changes.set(svc.Status{State: svc.StopPending})
				if err := ws.i.Stop(ws); err != nil {
					return err
				}
				return nil
			case svc.Shutdown:
				changes.set(svc.Status{State: svc.StopPending})
				var err error
				if wsShutdown, ok := ws.i.(Shutdowner); ok {
					err = wsShutdown.Shutdown(ws)
				} else {
					err = ws.i.Stop(ws)
				}
				if err != nil {
					return err
				}
				return nil
			default:
				res := c.CurrentStatus
				if controls.Handler != nil {
					res = controls.Handler(c)
				}
				changes.set(res)
			}

		case accepts := <-controls.Changes:
			st := changes.get()
			if st == nil {
				st = &svc.Status{
					State: svc.Stopped,
				}
			}
			st.Accepts = accepts
			changes.set(*st)
		}
	}
}

func lowPrivMgr() (*mgr.Mgr, error) {
	h, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return nil, err
	}
	return &mgr.Mgr{Handle: h}, nil
}

func lowPrivSvc(m *mgr.Mgr, name string) (*mgr.Service, error) {
	serviceName, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}

	h, err := windows.OpenService(
		m.Handle, serviceName,
		windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS|windows.SERVICE_START|windows.SERVICE_STOP)
	if err != nil {
		return nil, err
	}
	return &mgr.Service{Handle: h, Name: name}, nil
}

func lowPrivSvcForQuery(m *mgr.Mgr, name string) (*mgr.Service, error) {
	h, err := windows.OpenService(
		m.Handle, syscall.StringToUTF16Ptr(name),
		windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return nil, err
	}
	return &mgr.Service{Handle: h, Name: name}, nil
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

	var startType int32
	switch ws.Option.string(StartType, ServiceStartAutomatic) {
	case ServiceStartAutomatic:
		startType = mgr.StartAutomatic
	case ServiceStartManual:
		startType = mgr.StartManual
	case ServiceStartDisabled:
		startType = mgr.StartDisabled
	}

	serviceType := windows.SERVICE_WIN32_OWN_PROCESS
	if ws.Option.bool("Interactive", false) {
		serviceType = serviceType | windows.SERVICE_INTERACTIVE_PROCESS
	}

	if err := ws.validateDependencies(mgrServiceManager{mgr: m}, dependencies); err != nil {
		return err
	}

	s, err = m.CreateService(ws.Name, exepath, mgr.Config{
		DisplayName:      ws.DisplayName,
		Description:      ws.Description,
		StartType:        uint32(startType),
		ServiceStartName: ws.UserName,
		Password:         ws.Option.string("Password", ""),
		Dependencies:     dependencies,
		DelayedAutoStart: ws.Option.bool("DelayedAutoStart", false),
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
			return err
		}
	}
	err = eventlog.InstallAsEventCreate(ws.Name, eventlog.Error|eventlog.Warning|eventlog.Info)
	if err != nil {
		if !strings.Contains(err.Error(), "exists") {
			// 安装事件日志失败需回滚已创建的资源，避免脏服务与日志源残留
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
	err = s.Delete()
	if err != nil {
		return err
	}
	err = eventlog.Remove(ws.Name)
	if err != nil {
		return fmt.Errorf("RemoveEventLogSource() failed: %s", err)
	}
	return nil
}

func (ws *windowsService) Run() error {
	ws.setError(nil)
	if !interactive {
		// Return error messages from start and stop routines
		// that get executed in the Execute method.
		// Guarded with a mutex as it may run a different thread
		// (callback from windows).
		runErr := svc.Run(ws.Name, ws)
		startStopErr := ws.getError()
		if startStopErr != nil {
			return startStopErr
		}
		if runErr != nil {
			return runErr
		}
		return nil
	}
	err := ws.i.Start(ws)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop() // 避免交互模式退出后遗留订阅，防止通道泄漏

	<-ctx.Done()

	return ws.i.Stop(ws)
}

func (ws *windowsService) Status() (Status, error) {
	m, err := lowPrivMgr()
	if err != nil {
		return StatusUnknown, err
	}
	defer m.Disconnect()

	s, err := lowPrivSvcForQuery(m, ws.Name)
	if err != nil {
		if errno, ok := err.(syscall.Errno); ok && errno == errnoServiceDoesNotExist {
			return StatusUnknown, ErrNotInstalled
		}
		return StatusUnknown, err
	}
	defer s.Close()

	status, err := s.Query()
	if err != nil {
		return StatusUnknown, err
	}

	switch status.State {
	case svc.StartPending:
		fallthrough
	case svc.Running:
		return StatusRunning, nil
	case svc.PausePending:
		fallthrough
	case svc.Paused:
		fallthrough
	case svc.ContinuePending:
		fallthrough
	case svc.StopPending:
		fallthrough
	case svc.Stopped:
		return StatusStopped, nil
	default:
		return StatusUnknown, fmt.Errorf("unknown status %v", status)
	}
}

func (ws *windowsService) Start() error {
	m, err := lowPrivMgr()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	s, err := lowPrivSvc(m, ws.Name)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Start(); err != nil {
		return err
	}

	if ws.Timeout.Start > 0 {
		if err := ws.waitForStart(s, ws.Timeout.Start); err != nil {
			return err
		}
	}

	return nil
}

func (ws *windowsService) Stop() error {
	m, err := lowPrivMgr()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	s, err := lowPrivSvc(m, ws.Name)
	if err != nil {
		return err
	}
	defer s.Close()

	return ws.stopWait(s)
}

func (ws *windowsService) Restart() error {
	m, err := lowPrivMgr()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	s, err := lowPrivSvc(m, ws.Name)
	if err != nil {
		return err
	}
	defer s.Close()

	return ws.restartWait(s)
}

type winServiceController interface {
	Control(svc.Cmd) (svc.Status, error)
	Query() (svc.Status, error)
}

type winStatusQuerier interface {
	Query() (svc.Status, error)
}

type winStarter interface {
	Start(...string) error
}

type winRestartController interface {
	winServiceController
	winStatusQuerier
	winStarter
}

func (ws *windowsService) stopWait(s winServiceController) error {
	// First stop the service. Then wait for the service to
	// actually stop before starting it.
	status, err := s.Control(svc.Stop)
	if err != nil {
		return err
	}

	pollInterval := 50 * time.Millisecond
	stopTimeout := ws.Timeout.Stop
	if stopTimeout <= 0 {
		stopTimeout = 20 * time.Second
	}

	timeout := time.After(stopTimeout + (pollInterval * 2))
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()

	for status.State != svc.Stopped {
		select {
		case <-tick.C:
			status, err = s.Query()
			if err != nil {
				return fmt.Errorf("query service status failed during stop wait: %w", err)
			}
		case <-timeout:
			return fmt.Errorf("service stop timeout after %v", stopTimeout) // 超时立即返回，避免死循环
		}
	}
	return nil
}

func (ws *windowsService) restartWait(s winRestartController) error {
	if err := ws.stopWait(s); err != nil {
		return err
	}

	if err := s.Start(); err != nil {
		return err
	}

	if ws.Timeout.Start > 0 {
		if err := ws.waitForStart(s, ws.Timeout.Start); err != nil {
			return err
		}
	}

	return nil
}

func (ws *windowsService) waitForStart(s winStatusQuerier, timeout time.Duration) error {
	pollInterval := 50 * time.Millisecond
	timeoutCh := time.After(timeout + (pollInterval * 2))
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()

	for {
		select {
		case <-tick.C:
			status, err := s.Query()
			if err != nil {
				return fmt.Errorf("query service status failed during start wait: %w", err)
			}
			switch status.State {
			case svc.Running:
				return nil
			case svc.Stopped:
				return fmt.Errorf("service stopped while waiting to reach running state")
			}
		case <-timeoutCh:
			return fmt.Errorf("service start timeout after %v", timeout)
		}
	}
}

// getStopTimeout fetches the time before windows will kill the service.
func getStopTimeout() time.Duration {
	// For default and paths see https://support.microsoft.com/en-us/kb/146092
	defaultTimeout := time.Millisecond * 20000
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control`, registry.READ)
	if err != nil {
		return defaultTimeout
	}
	sv, _, err := key.GetStringValue("WaitToKillServiceTimeout")
	if err != nil {
		return defaultTimeout
	}
	v, err := strconv.Atoi(sv)
	if err != nil {
		return defaultTimeout
	}
	return time.Millisecond * time.Duration(v)
}

func (ws *windowsService) Logger(errs chan<- error) (Logger, error) {
	if interactive {
		return ConsoleLogger, nil
	}
	return ws.SystemLogger(errs)
}

func (ws *windowsService) SystemLogger(errs chan<- error) (Logger, error) {
	el, err := eventlog.Open(ws.Name)
	if err != nil {
		return nil, err
	}
	return WindowsLogger{el, errs}, nil
}
