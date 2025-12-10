package service

import (
	"fmt"
	"strings"
	"testing"
)

func TestDependencyValidateStructuredDepsDefaultAndValid(t *testing.T) {
	cfg := Config{
		StructuredDeps: []Dependency{
			{Name: "network.target"},
			{Name: "db", Type: DependencyRequire},
			{Name: "cache", Type: DependencyBefore},
		},
	}

	if err := cfg.validateStructuredDeps(); err != nil {
		t.Fatalf("validateStructuredDeps() error = %v", err)
	}

	if cfg.StructuredDeps[0].Type != DependencyAfter {
		t.Fatalf("expected default type %q, got %q", DependencyAfter, cfg.StructuredDeps[0].Type)
	}
}

func TestDependencyValidateStructuredDepsInvalidType(t *testing.T) {
	cfg := Config{
		StructuredDeps: []Dependency{{Name: "db", Type: "later"}},
	}

	err := cfg.validateStructuredDeps()
	if err == nil || !strings.Contains(err.Error(), "invalid dependency type") {
		t.Fatalf("expected invalid dependency type error, got %v", err)
	}
}

func TestDependencyValidateStructuredDepsEmptyName(t *testing.T) {
	cfg := Config{
		StructuredDeps: []Dependency{{Name: ""}},
	}

	err := cfg.validateStructuredDeps()
	if err == nil || !strings.Contains(err.Error(), "empty name") {
		t.Fatalf("expected empty name error, got %v", err)
	}
}

func TestDependencyHasLegacyDependencyFormat(t *testing.T) {
	legacy := Config{Dependencies: []string{"After=network.target", "syslog.target"}}
	if !legacy.hasLegacyDependencyFormat() {
		t.Fatalf("expected legacy format detection")
	}

	modern := Config{Dependencies: []string{"network.target", "syslog.target"}}
	if modern.hasLegacyDependencyFormat() {
		t.Fatalf("did not expect legacy format detection")
	}
}

func TestDependencyWarnLegacyDependencies(t *testing.T) {
	logger := &stubLogger{}
	cfg := Config{
		Dependencies:   []string{"After=network.target"},
		StructuredDeps: []Dependency{{Name: "db", Type: DependencyRequire}},
	}

	cfg.warnLegacyDependencies(logger)
	if len(logger.warnings) != 1 {
		t.Fatalf("expected 1 warning, got %d", len(logger.warnings))
	}

	noWarnCfg := Config{
		Dependencies:   []string{"network.target"},
		StructuredDeps: []Dependency{{Name: "db", Type: DependencyRequire}},
	}

	noWarnCfg.warnLegacyDependencies(logger)
	if len(logger.warnings) != 1 {
		t.Fatalf("expected warnings to remain unchanged, got %d", len(logger.warnings))
	}
}

func TestDependencyWarnUnsupportedStructuredDeps(t *testing.T) {
	logger := &stubLogger{}
	cfg := Config{
		StructuredDeps: []Dependency{
			{Name: "cache", Type: DependencyWant},
			{Name: "router", Type: DependencyBefore},
			{Name: "db", Type: DependencyRequire},
		},
	}

	supported := map[DependencyType]bool{
		DependencyAfter:   true,
		DependencyRequire: true,
	}

	cfg.warnUnsupportedStructuredDeps(logger, "upstart", supported)

	if len(logger.warnings) != 2 {
		t.Fatalf("expected 2 warnings, got %d", len(logger.warnings))
	}
	for _, w := range logger.warnings {
		if !strings.Contains(w, "upstart") {
			t.Fatalf("warning should mention platform: %s", w)
		}
	}
}

func TestDependencyGroupDependenciesByType(t *testing.T) {
	cfg := Config{
		StructuredDeps: []Dependency{
			{Name: "a", Type: DependencyAfter},
			{Name: "b", Type: DependencyAfter},
			{Name: "a", Type: DependencyAfter},
			{Name: "c", Type: DependencyRequire},
			{Name: "d", Type: DependencyWant},
		},
	}

	groups := cfg.groupDependenciesByType()

	if got := len(groups[DependencyAfter]); got != 2 {
		t.Fatalf("expected 2 'after' deps, got %d", got)
	}
	if groups[DependencyAfter][0] != "a" || groups[DependencyAfter][1] != "b" {
		t.Fatalf("expected deduped order [a b], got %v", groups[DependencyAfter])
	}
	if got := len(groups[DependencyRequire]); got != 1 {
		t.Fatalf("expected 1 'require' dep, got %d", got)
	}
	if got := groups[DependencyWant][0]; got != "d" {
		t.Fatalf("expected want dep 'd', got %q", got)
	}

	grouped := cfg.GroupDependenciesByType()
	if len(grouped["after"]) != len(groups[DependencyAfter]) {
		t.Fatalf("exported grouping should match private grouping")
	}
}

type stubLogger struct {
	warnings []string
}

func (l *stubLogger) Error(_ ...interface{}) error { return nil }
func (l *stubLogger) Warning(v ...interface{}) error {
	l.warnings = append(l.warnings, fmt.Sprint(v...))
	return nil
}
func (l *stubLogger) Info(_ ...interface{}) error { return nil }

func (l *stubLogger) Errorf(string, ...interface{}) error { return nil }
func (l *stubLogger) Warningf(format string, a ...interface{}) error {
	l.warnings = append(l.warnings, fmt.Sprintf(format, a...))
	return nil
}
func (l *stubLogger) Infof(string, ...interface{}) error { return nil }
