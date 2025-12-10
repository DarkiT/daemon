package main

import (
	"flag"
	"os"
	"sync"
	"testing"
	"time"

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

var (
	stubSystemOnce sync.Once
	loggerOnce     sync.Once
)

func setupStubSystem() {
	stubSystemOnce.Do(func() {
		service.ChooseSystem(stubSystem{})
	})
}

func setupLogger() {
	loggerOnce.Do(func() {
		setLogger(service.ConsoleLogger)
	})
}

func TestProgramStartStop(t *testing.T) {
	setupStubSystem()
	setupLogger()
	logTickerDuration = 10 * time.Millisecond
	p := &program{}
	if err := p.Start(stubService{}); err != nil {
		t.Fatalf("start err: %v", err)
	}
	if err := p.Stop(stubService{}); err != nil {
		t.Fatalf("stop err: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
}

func TestMainStub(t *testing.T) {
	setupStubSystem()
	setupLogger()
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	os.Args = []string{"cmd"}
	main()
}

func TestMainWithServiceFlag(t *testing.T) {
	setupStubSystem()
	setupLogger()
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	os.Args = []string{"cmd", "-service", "start"}
	main()
}
