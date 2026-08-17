package service

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNewConfigAndOptions(t *testing.T) {
	cfg, err := NewConfig(
		WithName("myservice"),
		WithDisplayName("My Service"),
		WithDescription("demo"),
		WithUser("svc"),
		WithArguments("-f", "/etc/app.conf"),
		WithExecutable("/usr/bin/app"),
		WithWorkingDirectory("/var/lib/app"),
		WithChRoot("/"),
		WithEnv("ENV", "prod"),
		WithEnvMap(map[string]string{"REGION": "cn"}),
		WithTimeout(TimeoutConfig{Start: time.Second, Stop: 2 * time.Second}),
		WithAllowSudoFallback(true),
		WithAfter("network.target"),
		WithRequire("postgresql"),
		WithWant("redis"),
		WithBefore("audit"),
		WithDependencies(After("remote-fs.target")),
		WithUserService(true),
		WithKeepAlive(true),
		WithRunAtLoad(true),
		WithRestart("on-failure"),
		WithRestartSec(3*time.Second),
		WithStartLimit(3, 60),
		WithLogOutput(true),
		WithLogDirectory("/var/log/app"),
		WithPIDFile("/run/app.pid"),
		WithLimitNOFILE(65536),
		WithKillMode("mixed"),
		WithExecStartPre("/opt/pre.sh"),
		WithExecStartPost("/opt/post.sh"),
		WithExecStopPost("/opt/cleanup.sh"),
		WithOnFailureUnit("alert@%n.service"),
		WithOnFailure("restart"),
		WithOnFailureDelay(5*time.Second),
		WithForce(true),
		WithNotify(true),
		WithOptions(KeyValue{OptionPrefix: "app"}),
		nil,
	)
	if err != nil {
		t.Fatalf("NewConfig() error = %v", err)
	}

	if cfg.Name != "myservice" || cfg.UserName != "svc" || cfg.EnvVars["REGION"] != "cn" {
		t.Fatalf("basic fields not applied: %+v", cfg)
	}
	if got := cfg.GroupDependenciesByType(); len(got["after"]) != 2 || len(got["require"]) != 1 {
		t.Fatalf("dependencies not grouped: %#v", got)
	}
	if !cfg.Option.bool(OptionUserService, false) {
		t.Fatal("UserService option not set")
	}
	if cfg.Option.string(OptionRestartSec, "") != "3" {
		t.Fatalf("RestartSec coercion failed: %q", cfg.Option.string(OptionRestartSec, ""))
	}
	if cfg.Option.int(OptionStartLimitBurst, 0) != 3 {
		t.Fatalf("StartLimitBurst not set")
	}
	if !cfg.Force || !cfg.notifyEnabled() || cfg.systemdType() != "notify" {
		t.Fatalf("Force/Notify not applied: force=%v type=%q", cfg.Force, cfg.systemdType())
	}
}

func TestNewConfigValidation(t *testing.T) {
	if _, err := NewConfig(); !errors.Is(err, ErrNameFieldRequired) {
		t.Fatalf("expected ErrNameFieldRequired, got %v", err)
	}
	if _, err := NewConfig(WithName("bad name")); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("expected ErrInvalidName, got %v", err)
	}
	if _, err := NewConfig(WithName("bad/name")); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("expected ErrInvalidName for slash, got %v", err)
	}
	if _, err := NewConfig(WithName("ok"), WithTimeout(TimeoutConfig{Stop: -time.Second})); !errors.Is(err, ErrInvalidTimeout) {
		t.Fatalf("expected ErrInvalidTimeout, got %v", err)
	}
}

func TestConfigApplyNil(t *testing.T) {
	var cfg *Config
	if err := cfg.Apply(WithName("x")); !errors.Is(err, ErrNilConfig) {
		t.Fatalf("expected ErrNilConfig, got %v", err)
	}
}

func TestValidateServiceName(t *testing.T) {
	if err := validateServiceName(""); !errors.Is(err, ErrNameFieldRequired) {
		t.Fatalf("empty: %v", err)
	}
	if err := validateServiceName(" padded"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("padded: %v", err)
	}
	if err := validateServiceName(strings.Repeat("a", 257)); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("too long: %v", err)
	}
	if err := validateServiceName("go_service.test-01"); err != nil {
		t.Fatalf("valid name rejected: %v", err)
	}
}

func TestDependencyConstructors(t *testing.T) {
	if After("n").Type != DependencyAfter || Require("n").Type != DependencyRequire {
		t.Fatal("constructor types mismatch")
	}
	if Before("n").Type != DependencyBefore || Want("n").Type != DependencyWant {
		t.Fatal("constructor types mismatch")
	}
}

func TestStatusString(t *testing.T) {
	if StatusRunning.String() != "running" || StatusStopped.String() != "stopped" || StatusUnknown.String() != "unknown" {
		t.Fatalf("unexpected status strings")
	}
	if Status(99).String() != "unknown" {
		t.Fatal("invalid status should be unknown")
	}
}
