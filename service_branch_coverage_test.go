//go:build linux
// +build linux

package service

import (
	"errors"
	"testing"
)

func TestPlatformInteractiveNilSystem(t *testing.T) {
	saved := system
	defer func() { system = saved }()
	system = nil
	if Platform() != "" {
		t.Fatalf("expected empty platform when system nil")
	}
	if !Interactive() {
		t.Fatalf("expected interactive true when system nil")
	}
}

func TestOpenRCBranches(t *testing.T) {
	s := &openrc{Config: &Config{Name: "svc", DisplayName: "Disp", Option: KeyValue{optionUserService: true}}}
	if s.String() != "Disp" {
		t.Fatalf("string should use display name")
	}
	if _, err := s.configPath(); !errors.Is(err, errNoUserServiceOpenRC) {
		t.Fatalf("expected user service error, got %v", err)
	}
}

func TestSysVBranches(t *testing.T) {
	s := &sysv{Config: &Config{Name: "svc", DisplayName: ""}}
	if s.String() != "svc" {
		t.Fatalf("string should fall back to name")
	}
	if _, err := s.configPath(); err != nil {
		t.Fatalf("configPath err: %v", err)
	}
	us := &sysv{Config: &Config{Name: "svc", Option: KeyValue{optionUserService: true}}}
	if _, err := us.configPath(); !errors.Is(err, errNoUserServiceSystemV) {
		t.Fatalf("expected user service error, got %v", err)
	}
}

func TestSystemdStringFallback(t *testing.T) {
	s := &systemd{Config: &Config{Name: "svc", DisplayName: ""}}
	if s.String() != "svc" {
		t.Fatalf("string should fall back to name")
	}
}
