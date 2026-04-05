package main

import (
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	service "github.com/darkit/daemon"
)

func TestMain(m *testing.M) {
	service.ChooseSystem(stubSystem{})
	os.Exit(m.Run())
}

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
func (stubSystem) Interactive() bool { return false }
func (stubSystem) New(service.Interface, *service.Config) (service.Service, error) {
	return stubService{}, nil
}

func writeConfigAt(t *testing.T, path string) {
	conf := Config{
		Name:        "runner",
		DisplayName: "runner",
		Description: "test",
		Exec:        "/bin/true",
	}
	b, err := json.Marshal(conf)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func TestMainStub(t *testing.T) {
	logger = service.ConsoleLogger
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	configPath, err := getConfigPath()
	if err != nil {
		t.Fatalf("config path err: %v", err)
	}
	writeConfigAt(t, configPath)
	os.Args = []string{"cmd"}
	main()
}

func TestMainWithServiceFlag(t *testing.T) {
	logger = service.ConsoleLogger
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	configPath, err := getConfigPath()
	if err != nil {
		t.Fatalf("config path err: %v", err)
	}
	writeConfigAt(t, configPath)
	os.Args = []string{"cmd", "-service", "start"}
	main()
}

func TestProgramRunHandlesStdFiles(t *testing.T) {
	logger = service.ConsoleLogger
	tmp := t.TempDir()
	stdoutPath := filepath.Join(tmp, "out.log")
	stderrPath := filepath.Join(tmp, "err.log")
	p := &program{
		Config: &Config{
			Stdout: stdoutPath,
			Stderr: stderrPath,
			Exec:   "/bin/echo",
			Args:   []string{"hi"},
		},
		exit:    make(chan struct{}),
		service: stubService{},
	}
	p.cmd = exec.Command(p.Exec, p.Args...)
	p.run()
	if _, err := os.Stat(stdoutPath); err != nil {
		t.Fatalf("stdout file not created: %v", err)
	}
	if _, err := os.Stat(stderrPath); err != nil {
		t.Fatalf("stderr file not created: %v", err)
	}
}

func TestProgramStartCompletes(t *testing.T) {
	logger = service.ConsoleLogger
	done := make(chan struct{})
	runFinishedHook = func() { close(done) }
	defer func() { runFinishedHook = nil }()
	p := &program{Config: &Config{Exec: "/bin/true"}, exit: make(chan struct{}), service: stubService{}}
	if err := p.Start(stubService{}); err != nil {
		t.Fatalf("start err: %v", err)
	}
	<-done
}

func TestProgramStopAfterRun(t *testing.T) {
	logger = service.ConsoleLogger
	done := make(chan struct{})
	p := &program{Config: &Config{Exec: "/bin/true"}, exit: make(chan struct{}), service: stubService{}}
	runFinishedHook = func() {
		p.cmd.Process = nil
		close(done)
	}
	defer func() { runFinishedHook = nil }()
	if err := p.Start(stubService{}); err != nil {
		t.Fatalf("start err: %v", err)
	}
	<-done
	if err := p.Stop(stubService{}); err != nil {
		t.Fatalf("stop err: %v", err)
	}
}
