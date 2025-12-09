//go:build windows
// +build windows

package service

import (
	"fmt"
	"strings"
	"testing"
)

type stubWindowsServiceHandle struct {
	closed *bool
}

func (h *stubWindowsServiceHandle) Close() error {
	if h.closed != nil {
		*h.closed = true
	}

	return nil
}

type stubWindowsServiceManager struct {
	services map[string]*bool
	err      error
}

func newStubWindowsServiceManager(names ...string) *stubWindowsServiceManager {
	services := make(map[string]*bool, len(names))
	for _, name := range names {
		closed := false
		services[name] = &closed
	}

	return &stubWindowsServiceManager{services: services}
}

func (m *stubWindowsServiceManager) OpenService(name string) (windowsServiceHandle, error) {
	if m.err != nil {
		return nil, m.err
	}

	flag, ok := m.services[name]
	if !ok {
		return nil, fmt.Errorf("service %s missing", name)
	}

	return &stubWindowsServiceHandle{closed: flag}, nil
}

func TestWindowsConvertStructuredDeps(t *testing.T) {
	ws := windowsService{
		Config: &Config{
			Dependencies: []string{"legacy"},
			StructuredDeps: []Dependency{
				{Name: "afterSvc", Type: DependencyAfter},
				{Name: "beforeSvc", Type: DependencyBefore},
				{Name: "requireSvc", Type: DependencyRequire},
				{Name: "implicitAfter"},
			},
		},
	}

	deps := ws.convertStructuredDeps()

	expected := []string{"afterSvc", "requireSvc", "implicitAfter"}
	if len(deps) != len(expected) {
		t.Fatalf("expected %d deps, got %d", len(expected), len(deps))
	}

	for i, name := range expected {
		if deps[i] != name {
			t.Fatalf("expected dep %q at index %d, got %q", name, i, deps[i])
		}
	}
}

func TestWindowsConvertStructuredDepsFallback(t *testing.T) {
	ws := windowsService{Config: &Config{Dependencies: []string{"legacy"}}}

	deps := ws.convertStructuredDeps()

	if len(deps) != 1 || deps[0] != "legacy" {
		t.Fatalf("expected legacy deps to be returned, got %v", deps)
	}
}

func TestWindowsValidateDependencies(t *testing.T) {
	manager := newStubWindowsServiceManager("svcA", "svcB")
	ws := windowsService{Config: &Config{}}

	if err := ws.validateDependencies(manager, []string{"svcA", "svcB"}); err != nil {
		t.Fatalf("validateDependencies() error = %v", err)
	}

	for name, closed := range manager.services {
		if !*closed {
			t.Fatalf("expected service %s handle to be closed", name)
		}
	}
}

func TestWindowsValidateDependenciesMissing(t *testing.T) {
	manager := newStubWindowsServiceManager("svcA")
	ws := windowsService{Config: &Config{}}

	err := ws.validateDependencies(manager, []string{"svcA", "missing"})
	if err == nil {
		t.Fatalf("expected error for missing dependency")
	}

	if !strings.Contains(err.Error(), "missing") {
		t.Fatalf("expected missing service in error, got %v", err)
	}
}
