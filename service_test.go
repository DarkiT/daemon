// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service_test

import (
	"context"
	"log"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kardianos/service" //nolint:depguard
	"github.com/stretchr/testify/require"
)

func TestRunInterrupt(t *testing.T) {
	p := &program{}
	sc := &service.Config{
		Name: "go_service_test",
	}
	s, err := service.New(p, sc)
	if err != nil {
		t.Fatalf("New err: %s", err)
	}

	go func() {
		<-time.After(1 * time.Second)
		interruptProcess()
	}()

	go func() {
		for i := 0; i < 25 && p.numStopped.Load() == 0; i++ {
			<-time.After(200 * time.Millisecond)
		}
		if p.numStopped.Load() == 0 {
			log.Fatal("Run() hasn't been stopped")
		}
	}()

	if err = s.Run(); err != nil {
		t.Fatalf("Run() err: %s", err)
	}
}

const testInstallEnv = "TEST_USER_INSTALL"

// Should always run, without asking for any permission.
func TestUserRunInterrupt(t *testing.T) {
	if os.Getenv(testInstallEnv) != "1" {
		t.Skipf("env %q is not set to 1", testInstallEnv)
	}
	p := &program{}
	options := make(service.KeyValue)
	options["UserService"] = true
	sc := &service.Config{
		Name:   "go_user_service_test",
		Option: options,
	}
	s, err := service.New(p, sc)
	if err != nil {
		t.Fatalf("New err: %s", err)
	}
	err = s.Install()
	if err != nil {
		t.Errorf("Install err: %s", err)
	}
	err = s.Uninstall()
	if err != nil {
		t.Fatalf("Uninstall err: %s", err)
	}
}

type program struct {
	numStopped atomic.Int64
}

func (p *program) Start(_ service.Service) error {
	go p.run()
	return nil
}

func (p *program) run() {
	// Do work here
}

func (p *program) Stop(_ service.Service) error {
	p.numStopped.Add(1)
	return nil
}

type testRunner struct{}

func (tr *testRunner) Run(ctx context.Context) error {
	<-ctx.Done()
	return nil
}

func TestNewWithRunnerInterface(t *testing.T) {
	sys := &testSystem{svc: &noopService{}}

	origRegistry := append([]service.System(nil), service.AvailableSystems()...)
	origChosen := service.ChosenSystem()
	service.ChooseSystem(sys)
	t.Cleanup(func() {
		if len(origRegistry) > 0 {
			service.ChooseSystem(origRegistry...)
		} else if origChosen != nil {
			service.ChooseSystem(origChosen)
		} else {
			service.ChooseSystem()
		}
	})

	cfg := &service.Config{Name: "test-integration"}

	svc, err := service.NewFromRunner(&testRunner{}, cfg)
	require.NoError(t, err)
	require.NotNil(t, svc)
	require.IsType(t, &noopService{}, svc)
}

func TestNewFromRunner(t *testing.T) {
	origRegistry := append([]service.System(nil), service.AvailableSystems()...)
	origChosen := service.ChosenSystem()

	reset := func() {
		if len(origRegistry) > 0 {
			service.ChooseSystem(origRegistry...)
		} else if origChosen != nil {
			service.ChooseSystem(origChosen)
		} else {
			service.ChooseSystem()
		}
	}

	t.Run("success", func(t *testing.T) {
		t.Cleanup(reset)
		sys := &testSystem{svc: &noopService{}}
		service.ChooseSystem(sys)

		cfg := &service.Config{Name: "runner-success"}
		svc, err := service.NewFromRunner(&testRunner{}, cfg)
		require.NoError(t, err)
		require.NotNil(t, svc)
		require.IsType(t, &noopService{}, svc)
	})

	t.Run("nil runner", func(t *testing.T) {
		t.Cleanup(reset)
		cfg := &service.Config{Name: "runner-nil"}
		_, err := service.NewFromRunner(nil, cfg)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Runner is nil")
	})

	t.Run("empty name", func(t *testing.T) {
		t.Cleanup(reset)
		sys := &testSystem{svc: &noopService{}}
		service.ChooseSystem(sys)

		cfg := &service.Config{}
		_, err := service.NewFromRunner(&testRunner{}, cfg)
		require.ErrorIs(t, err, service.ErrNameFieldRequired)
	})

	t.Run("structured deps error", func(t *testing.T) {
		t.Cleanup(reset)
		sys := &testSystem{svc: &noopService{}}
		service.ChooseSystem(sys)

		cfg := &service.Config{
			Name:           "runner-deps",
			StructuredDeps: []service.Dependency{{Name: "", Type: service.DependencyAfter}},
		}
		_, err := service.NewFromRunner(&testRunner{}, cfg)
		require.Error(t, err)
		require.Contains(t, err.Error(), "dependency at index 0 has empty name")
	})

	t.Run("no system detected", func(t *testing.T) {
		t.Cleanup(reset)
		service.ChooseSystem()

		cfg := &service.Config{Name: "runner-nosys"}
		_, err := service.NewFromRunner(&testRunner{}, cfg)
		require.ErrorIs(t, err, service.ErrNoServiceSystemDetected)
	})
}

type testSystem struct {
	svc service.Service
}

func (t *testSystem) String() string    { return "test" }
func (t *testSystem) Detect() bool      { return true }
func (t *testSystem) Interactive() bool { return true }
func (t *testSystem) New(service.Interface, *service.Config) (service.Service, error) {
	if t.svc != nil {
		return t.svc, nil
	}
	return &noopService{}, nil
}

type noopService struct{}

func (n *noopService) Run() error                                  { return nil }
func (n *noopService) Start() error                                { return nil }
func (n *noopService) Stop() error                                 { return nil }
func (n *noopService) Restart() error                              { return nil }
func (n *noopService) Install() error                              { return nil }
func (n *noopService) Uninstall() error                            { return nil }
func (n *noopService) Logger(chan<- error) (service.Logger, error) { return nil, nil }
func (n *noopService) SystemLogger(chan<- error) (service.Logger, error) {
	return nil, nil
}
func (n *noopService) String() string                  { return "noop" }
func (n *noopService) Platform() string                { return "noop" }
func (n *noopService) Status() (service.Status, error) { return service.StatusUnknown, nil }
