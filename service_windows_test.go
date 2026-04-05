// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

//go:build windows
// +build windows

package service

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/svc"
)

func TestTimeout(t *testing.T) {
	stopSpan := getStopTimeout()
	t.Log("Max Stop Duration", stopSpan)
}

type fakeWinService struct {
	statuses   []svc.Status
	idx        int
	startErr   error
	startCalls int
	controlErr error
	queryErr   error
}

func (s *fakeWinService) Control(cmd svc.Cmd) (svc.Status, error) {
	if s.controlErr != nil {
		return svc.Status{}, s.controlErr
	}
	if len(s.statuses) == 0 {
		return svc.Status{}, nil
	}
	return s.statuses[0], nil
}

func (s *fakeWinService) Query() (svc.Status, error) {
	if s.queryErr != nil {
		return svc.Status{}, s.queryErr
	}
	if len(s.statuses) == 0 {
		return svc.Status{}, nil
	}
	if s.idx >= len(s.statuses) {
		s.idx = len(s.statuses) - 1
	}
	st := s.statuses[s.idx]
	s.idx++
	return st, nil
}

func (s *fakeWinService) Start(...string) error {
	s.startCalls++
	return s.startErr
}

func TestWindowsStopTimeout(t *testing.T) {
	cases := []struct {
		name       string
		svc        *fakeWinService
		timeout    time.Duration
		wantErr    bool
		wantSubstr string
	}{
		{
			name: "stop completes before deadline",
			svc: &fakeWinService{statuses: []svc.Status{
				{State: svc.StopPending},
				{State: svc.StopPending},
				{State: svc.Stopped},
			}},
			timeout: 150 * time.Millisecond,
		},
		{
			name:       "stop exceeds timeout",
			svc:        &fakeWinService{statuses: []svc.Status{{State: svc.StopPending}}},
			timeout:    120 * time.Millisecond,
			wantErr:    true,
			wantSubstr: "stop timeout",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ws := &windowsService{Config: &Config{Timeout: TimeoutConfig{Stop: tc.timeout}}}
			start := time.Now()
			err := ws.stopWait(tc.svc)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error")
				}
				if tc.wantSubstr != "" && !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("expected error containing %q, got %v", tc.wantSubstr, err)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if time.Since(start) > 2*time.Second {
				t.Fatalf("stop wait took too long: %v", time.Since(start))
			}
		})
	}
}

func TestWindowsStartTimeout(t *testing.T) {
	cases := []struct {
		name       string
		svc        *fakeWinService
		timeout    time.Duration
		wantErr    bool
		wantSubstr string
	}{
		{
			name:    "start reaches running",
			svc:     &fakeWinService{statuses: []svc.Status{{State: svc.StartPending}, {State: svc.Running}}},
			timeout: 200 * time.Millisecond,
		},
		{
			name:       "start times out",
			svc:        &fakeWinService{statuses: []svc.Status{{State: svc.StartPending}, {State: svc.StartPending}}},
			timeout:    120 * time.Millisecond,
			wantErr:    true,
			wantSubstr: "start timeout",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ws := &windowsService{Config: &Config{Timeout: TimeoutConfig{Start: tc.timeout}}}
			err := ws.waitForStart(tc.svc, tc.timeout)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error")
				}
				if tc.wantSubstr != "" && !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("expected error containing %q, got %v", tc.wantSubstr, err)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestWindowsRestartWait(t *testing.T) {
	cases := []struct {
		name       string
		svc        *fakeWinService
		timeout    time.Duration
		wantErr    bool
		wantSubstr string
	}{
		{
			name: "restart waits until running",
			svc: &fakeWinService{statuses: []svc.Status{
				{State: svc.StopPending},
				{State: svc.Stopped},
				{State: svc.StartPending},
				{State: svc.Running},
			}},
			timeout: 200 * time.Millisecond,
		},
		{
			name: "restart surfaces start timeout",
			svc: &fakeWinService{statuses: []svc.Status{
				{State: svc.StopPending},
				{State: svc.Stopped},
				{State: svc.StartPending},
				{State: svc.StartPending},
			}},
			timeout:    120 * time.Millisecond,
			wantErr:    true,
			wantSubstr: "start timeout",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ws := &windowsService{Config: &Config{Timeout: TimeoutConfig{Start: tc.timeout, Stop: tc.timeout}}}
			err := ws.restartWait(tc.svc)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error")
				}
				if tc.wantSubstr != "" && !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("expected error containing %q, got %v", tc.wantSubstr, err)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tc.svc.startCalls != 1 {
				t.Fatalf("expected Start to be called once, got %d", tc.svc.startCalls)
			}
		})
	}
}
