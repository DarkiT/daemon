//go:build windows
// +build windows

// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"fmt"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const errnoServiceDoesNotExist syscall.Errno = 1060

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
	case svc.StartPending, svc.Running:
		return StatusRunning, nil
	case svc.PausePending, svc.Paused, svc.ContinuePending, svc.StopPending, svc.Stopped:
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
			return fmt.Errorf("service stop timeout after %v", stopTimeout)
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
	defaultTimeout := 20 * time.Second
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
