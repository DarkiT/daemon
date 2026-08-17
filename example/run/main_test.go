package main

import (
	"testing"

	service "github.com/darkit/daemon"
)

type stubService struct{}

func (stubService) Run() error                                  { return nil }
func (stubService) Start() error                                { return nil }
func (stubService) Stop() error                                 { return nil }
func (stubService) Restart() error                              { return nil }
func (stubService) Install() error                              { return nil }
func (stubService) Uninstall() error                            { return nil }
func (stubService) Logger(chan<- error) (service.Logger, error) { return service.ConsoleLogger, nil }
func (stubService) SystemLogger(chan<- error) (service.Logger, error) {
	return service.ConsoleLogger, nil
}
func (stubService) String() string                  { return "stub" }
func (stubService) Platform() string                { return "stub" }
func (stubService) Status() (service.Status, error) { return service.StatusRunning, nil }

type stubSystem struct{}

func (stubSystem) String() string    { return "stub" }
func (stubSystem) Detect() bool      { return true }
func (stubSystem) Interactive() bool { return true }
func (stubSystem) New(service.Interface, *service.Config) (service.Service, error) {
	return stubService{}, nil
}

func TestRunExampleCompiles(t *testing.T) {
	orig := service.AvailableSystems()
	service.ChooseSystem(stubSystem{})
	t.Cleanup(func() { service.ChooseSystem(orig...) })

	cfg, err := service.NewConfig(
		service.WithName("GoServiceExampleRun"),
		service.WithAfter("network.target"),
		service.WithRestart("on-failure"),
		service.WithNotify(true),
	)
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	if cfg.Name != "GoServiceExampleRun" {
		t.Fatalf("unexpected name %q", cfg.Name)
	}
}
