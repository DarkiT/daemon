package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type runnerSystem struct {
	mu    sync.Mutex
	lastI Interface
	svc   Service
}

func (r *runnerSystem) String() string    { return "runner" }
func (r *runnerSystem) Detect() bool      { return true }
func (r *runnerSystem) Interactive() bool { return true }
func (r *runnerSystem) New(i Interface, _ *Config) (Service, error) {
	r.mu.Lock()
	r.lastI = i
	r.mu.Unlock()

	if r.svc != nil {
		return r.svc, nil
	}
	return &stubService{}, nil
}

type stubService struct{}

func (s *stubService) Run() error                                { return nil }
func (s *stubService) Start() error                              { return nil }
func (s *stubService) Stop() error                               { return nil }
func (s *stubService) Restart() error                            { return nil }
func (s *stubService) Install() error                            { return nil }
func (s *stubService) Uninstall() error                          { return nil }
func (s *stubService) Logger(chan<- error) (Logger, error)       { return nil, nil }
func (s *stubService) SystemLogger(chan<- error) (Logger, error) { return nil, nil }
func (s *stubService) String() string                            { return "stub" }
func (s *stubService) Platform() string                          { return "stub" }
func (s *stubService) Status() (Status, error)                   { return StatusUnknown, nil }

func withRunnerSystem(t *testing.T, rs *runnerSystem) {
	t.Helper()
	savedSystem, savedRegistry := system, systemRegistry
	system = rs
	systemRegistry = []System{rs}
	t.Cleanup(func() {
		system = savedSystem
		systemRegistry = savedRegistry
	})
}

func TestRunnerLifecycle(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	var executed atomic.Bool
	runner := NewServiceRunner(func(ctx context.Context) error {
		executed.Store(true)
		<-ctx.Done()
		return nil
	})

	cfg := &Config{Name: "test-runner"}
	svc, err := New(runner, cfg)
	require.NoError(t, err)
	require.NotNil(t, svc)

	err = runner.Start(svc)
	require.NoError(t, err)
	time.Sleep(10 * time.Millisecond)
	require.True(t, executed.Load())

	err = runner.Stop(svc)
	require.NoError(t, err)
}

func TestRunnerStartTimeout(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	runner := &ServiceRunner{
		StartFunc: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
		StartTimeout: 10 * time.Millisecond,
	}

	cfg := &Config{Name: "test-start-timeout"}
	svc, err := New(runner, cfg)
	require.NoError(t, err)
	require.NotNil(t, svc)

	start := time.Now()
	err = runner.Start(svc)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.GreaterOrEqual(t, time.Since(start), 10*time.Millisecond)
}

func TestRunnerStopTimeout(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	block := make(chan struct{})
	t.Cleanup(func() { close(block) })

	runner := &ServiceRunner{
		RunFunc: func(context.Context) error {
			<-block
			return nil
		},
		StopTimeout: 10 * time.Millisecond,
	}

	cfg := &Config{Name: "test-stop-timeout"}
	svc, err := New(runner, cfg)
	require.NoError(t, err)
	require.NotNil(t, svc)

	require.NoError(t, runner.Start(svc))

	err = runner.Stop(svc)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestRunnerPanicRecovery(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	runner := NewServiceRunner(func(context.Context) error {
		panic("test panic")
	})

	cfg := &Config{Name: "test-panic"}
	svc, err := New(runner, cfg)
	require.NoError(t, err)
	require.NotNil(t, svc)

	require.NoError(t, runner.Start(svc))
	time.Sleep(10 * time.Millisecond)

	err = runner.Stop(svc)
	require.Error(t, err)
	require.Contains(t, err.Error(), "panic")
}

func TestRunnerErrorPropagation(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	runner := NewServiceRunner(func(context.Context) error {
		return errors.New("boom")
	})

	cfg := &Config{Name: "test-error"}
	svc, err := New(runner, cfg)
	require.NoError(t, err)
	require.NotNil(t, svc)

	require.NoError(t, runner.Start(svc))
	time.Sleep(5 * time.Millisecond)

	err = runner.Stop(svc)
	require.EqualError(t, err, "boom")
}

type customRunner struct{}

func (c *customRunner) Run(ctx context.Context) error {
	<-ctx.Done()
	return nil
}

func TestRunnerInterfaceAdapter(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	cfg := &Config{Name: "test-adapter"}

	svc, err := NewFromRunner(&customRunner{}, cfg)
	require.NoError(t, err)
	require.NotNil(t, svc)

	rs.mu.Lock()
	defer rs.mu.Unlock()
	require.IsType(t, &ServiceRunner{}, rs.lastI)
}

func TestRunnerConcurrency(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	runner := NewServiceRunner(func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	})

	cfg := &Config{Name: "test-concurrency"}
	svc, err := New(runner, cfg)
	require.NoError(t, err)

	require.NoError(t, runner.Start(svc))
	require.NoError(t, runner.Start(svc)) // 重复启动应安全返回

	require.NoError(t, runner.Stop(svc))
	require.NoError(t, runner.Stop(svc)) // 重复停止应安全返回
}

func TestRunnerRestartAfterStop(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	var runs atomic.Int32
	runner := NewServiceRunner(func(ctx context.Context) error {
		runs.Add(1)
		<-ctx.Done()
		return nil
	})

	cfg := &Config{Name: "test-restart-after-stop"}
	svc, err := New(runner, cfg)
	require.NoError(t, err)

	require.NoError(t, runner.Start(svc))
	require.NoError(t, runner.Stop(svc))
	require.NoError(t, runner.Start(svc))
	require.NoError(t, runner.Stop(svc))
	require.EqualValues(t, 2, runs.Load())
}

func TestRunnerStartErrorResetsState(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	var attempts atomic.Int32
	runner := &ServiceRunner{
		StartFunc: func(ctx context.Context) error {
			if attempts.Add(1) == 1 {
				return errors.New("boom")
			}
			return nil
		},
		StopFunc: func(ctx context.Context) error {
			return nil
		},
	}

	cfg := &Config{Name: "test-start-error-reset"}
	svc, err := New(runner, cfg)
	require.NoError(t, err)

	err = runner.Start(svc)
	require.EqualError(t, err, "boom")

	require.NoError(t, runner.Start(svc))
	require.NoError(t, runner.Stop(svc))
	require.EqualValues(t, 2, attempts.Load())
}

func TestRunnerConcurrentStartStop(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	runner := NewServiceRunner(func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	})

	cfg := &Config{Name: "test-concurrent-start-stop"}
	svc, err := New(runner, cfg)
	require.NoError(t, err)

	var wg sync.WaitGroup
	errCh := make(chan error, 32)
	for i := 0; i < 16; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			errCh <- runner.Start(svc)
		}()
		go func() {
			defer wg.Done()
			errCh <- runner.Stop(svc)
		}()
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		require.NoError(t, err)
	}
	require.NoError(t, runner.Stop(svc))
}

type traditionalService struct {
	started bool
}

func (t *traditionalService) Start(_ Service) error {
	t.started = true
	return nil
}

func (t *traditionalService) Stop(_ Service) error {
	t.started = false
	return nil
}

func TestBackwardCompatibility(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	svc := &traditionalService{}
	cfg := &Config{Name: "test-traditional"}

	service, err := New(svc, cfg)
	require.NoError(t, err)
	require.NotNil(t, service)
}

func TestStartFuncStopFuncMode(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	startCalled := false
	stopCalled := false

	runner := &ServiceRunner{
		StartFunc: func(ctx context.Context) error {
			startCalled = true
			return ctx.Err()
		},
		StopFunc: func(ctx context.Context) error {
			stopCalled = true
			return ctx.Err()
		},
		StartTimeout: 50 * time.Millisecond,
		StopTimeout:  50 * time.Millisecond,
	}

	cfg := &Config{Name: "test-start-stop-func"}
	svc, err := New(runner, cfg)
	require.NoError(t, err)

	require.NoError(t, runner.Start(svc))
	require.NoError(t, runner.Stop(svc))

	require.True(t, startCalled)
	require.True(t, stopCalled)
}

func TestNilContextHandling(t *testing.T) {
	rs := &runnerSystem{}
	withRunnerSystem(t, rs)

	runner := &ServiceRunner{}
	cfg := &Config{Name: "test-nil-context"}
	svc, err := New(runner, cfg)
	require.NoError(t, err)

	require.NoError(t, runner.Start(svc))
	require.NoError(t, runner.Stop(svc))
}
