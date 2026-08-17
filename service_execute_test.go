package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestExecute(t *testing.T) {
	stub := &controlStub{}
	if err := Execute(stub); err != nil {
		t.Fatalf("Execute() run error = %v", err)
	}
	if err := Execute(stub, ControlActionInstall); err != nil {
		t.Fatalf("Execute() install error = %v", err)
	}
	if len(stub.calls) != 1 || stub.calls[0] != "install" {
		t.Fatalf("expected install call, got %v", stub.calls)
	}
	if err := Execute(nil); !errors.Is(err, ErrNilService) {
		t.Fatalf("expected ErrNilService, got %v", err)
	}
}

func TestControlNilAndUnknown(t *testing.T) {
	if err := Control(nil, ControlActionStart); !errors.Is(err, ErrNilService) {
		t.Fatalf("expected ErrNilService, got %v", err)
	}
	err := Control(&controlStub{}, "status")
	if !errors.Is(err, ErrUnknownControlAction) {
		t.Fatalf("expected ErrUnknownControlAction, got %v", err)
	}
}

func TestNewServiceAcceptsImplementations(t *testing.T) {
	savedSystem, savedRegistry := system, systemRegistry
	t.Cleanup(func() {
		system, systemRegistry = savedSystem, savedRegistry
	})
	ChooseSystem(&runnerSystem{svc: &stubService{}})

	cfg := &Config{Name: "unified"}

	svc, err := NewService(&stubInterface{}, cfg)
	if err != nil || svc == nil {
		t.Fatalf("Interface: %v", err)
	}

	svc, err = NewService(&customRunner{}, cfg)
	if err != nil || svc == nil {
		t.Fatalf("Runner: %v", err)
	}

	svc, err = NewService(func(ctx context.Context) error { return ctx.Err() }, cfg)
	if err != nil || svc == nil {
		t.Fatalf("func: %v", err)
	}

	if _, err := NewService(nil, cfg); !errors.Is(err, ErrNilServiceInterface) {
		t.Fatalf("nil: %v", err)
	}
	if _, err := NewService(42, cfg); !errors.Is(err, ErrUnsupportedImplementation) {
		t.Fatalf("unsupported: %v", err)
	}
}

func TestRunDispatchesArgs(t *testing.T) {
	savedSystem, savedRegistry := system, systemRegistry
	oldArgs := commandArgs
	t.Cleanup(func() {
		system, systemRegistry = savedSystem, savedRegistry
		commandArgs = oldArgs
	})

	stub := &controlStub{}
	ChooseSystem(&runnerSystem{svc: stub})
	commandArgs = func() []string { return []string{ControlActionStart} }

	if err := Run(func(context.Context) error { return nil }, WithName("run-dispatch")); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(stub.calls) != 1 || stub.calls[0] != "start" {
		t.Fatalf("expected start, got %v", stub.calls)
	}

	if err := Run(nil, WithName("x")); !errors.Is(err, ErrNilRunner) {
		t.Fatalf("nil fn: %v", err)
	}
}

func TestRunServiceCompletesWhenRunnerFinishes(t *testing.T) {
	runner := NewServiceRunner(func(context.Context) error {
		return nil
	})
	done := make(chan error, 1)
	go func() {
		done <- runService(runner, &stubService{}, nil)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runService() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("runService did not return after RunFunc completed")
	}
}

func TestNewRejectsInvalidName(t *testing.T) {
	savedSystem, savedRegistry := system, systemRegistry
	t.Cleanup(func() {
		system, systemRegistry = savedSystem, savedRegistry
	})
	ChooseSystem(&runnerSystem{svc: &stubService{}})

	_, err := New(&stubInterface{}, &Config{Name: "has space"})
	if !errors.Is(err, ErrInvalidName) {
		t.Fatalf("expected ErrInvalidName, got %v", err)
	}
}
