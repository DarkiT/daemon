// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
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
)

type windowsService struct {
	i Interface
	*Config

	errSync      sync.Mutex
	stopStartErr error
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
	return &windowsService{
		i:      i,
		Config: c,
	}, nil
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
	return &changesWrapper{change: ch}
}

func (ws *windowsService) Execute(
	args []string, r <-chan svc.ChangeRequest, changesCh chan<- svc.Status,
) (bool, uint32) {
	controls := ws.Config.Option.winControls()

	changes := wrapChanges(changesCh)
	changes.set(svc.Status{State: svc.StartPending})

	if err := ws.i.Start(ws); err != nil {
		ws.setError(err)
		return true, 1
	}

	cmdsAccepted := svc.AcceptStop | svc.AcceptShutdown | svc.AcceptSessionChange | svc.AcceptPreShutdown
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
				st = &svc.Status{State: svc.Stopped}
			}
			st.Accepts = accepts
			changes.set(*st)
		}
	}
}

func (ws *windowsService) Run() error {
	ws.setError(nil)
	if !interactive {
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

	if err := ws.i.Start(ws); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	<-ctx.Done()

	return ws.i.Stop(ws)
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
	return WindowsLogger{ev: el, errs: errs}, nil
}
