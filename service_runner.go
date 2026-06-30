// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Runner 定义简化的服务运行模型。
// 实现该接口的类型应通过 NewFromRunner 创建服务实例。
type Runner interface {
	Run(ctx context.Context) error
}

// ServiceRunner 提供函数式服务运行辅助。
type ServiceRunner struct {
	// RunFunc 在独立 goroutine 中运行，当 ctx 取消时应退出。
	// 如果同时设置了 StartFunc，则 RunFunc 优先级更高。
	RunFunc func(ctx context.Context) error

	// StartFunc 在服务启动时执行，应快速返回。
	StartFunc func(ctx context.Context) error

	// StopFunc 在服务停止时执行，应快速清理资源。
	StopFunc func(ctx context.Context) error

	// StartTimeout 指定启动超时时间，默认 10 秒。
	StartTimeout time.Duration

	// StopTimeout 指定停止超时时间，默认 10 秒。
	StopTimeout time.Duration

	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	errCh  chan error
	done   chan struct{}
}

// NewServiceRunner 创建一个新的 ServiceRunner，并附带默认超时配置。
func NewServiceRunner(runFunc func(ctx context.Context) error) *ServiceRunner {
	return &ServiceRunner{
		RunFunc:      runFunc,
		StartTimeout: 10 * time.Second,
		StopTimeout:  10 * time.Second,
	}
}

func (r *ServiceRunner) resetLocked() {
	r.ctx = nil
	r.cancel = nil
	r.errCh = nil
	r.done = nil
}

func (r *ServiceRunner) resetIfCurrent(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.ctx == ctx {
		r.resetLocked()
	}
}

// Start 启动服务，实现 Interface.Start。
func (r *ServiceRunner) Start(_ Service) error {
	r.mu.Lock()
	if r.ctx != nil {
		r.mu.Unlock()
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	done := make(chan struct{})
	r.ctx = ctx
	r.cancel = cancel
	r.errCh = errCh
	r.done = done
	runFunc := r.RunFunc
	startFunc := r.StartFunc
	startTimeout := r.StartTimeout
	r.mu.Unlock()

	if runFunc != nil {
		go r.runWithRecovery(ctx, runFunc, errCh, done)
		return nil
	}

	if startFunc != nil {
		startCtx := ctx
		if startTimeout > 0 {
			var cancelStart context.CancelFunc
			startCtx, cancelStart = context.WithTimeout(ctx, startTimeout)
			defer cancelStart()
		}
		if err := startFunc(startCtx); err != nil {
			cancel()
			r.resetIfCurrent(ctx)
			return err
		}
	}

	return nil
}

// Stop 停止服务，实现 Interface.Stop。
func (r *ServiceRunner) Stop(_ Service) error {
	r.mu.Lock()
	if r.ctx == nil {
		r.mu.Unlock()
		return nil
	}
	ctx := r.ctx
	cancel := r.cancel
	errCh := r.errCh
	done := r.done
	runFunc := r.RunFunc
	stopFunc := r.StopFunc
	stopTimeout := r.StopTimeout
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	if runFunc != nil {
		stopCtx := context.Background()
		if stopTimeout > 0 {
			var cancelStop context.CancelFunc
			stopCtx, cancelStop = context.WithTimeout(stopCtx, stopTimeout)
			defer cancelStop()
		}

		select {
		case <-done:
		case <-stopCtx.Done():
			// 超时分支也需 reset，否则 r.ctx 残留导致后续 Start 静默不启动，服务无法重启。
			r.resetIfCurrent(ctx)
			return stopCtx.Err()
		}

		var runErr error
		select {
		case runErr = <-errCh:
		default:
		}
		r.resetIfCurrent(ctx)
		return runErr
	}

	if stopFunc != nil {
		stopCtx := context.Background()
		if stopTimeout > 0 {
			var cancelStop context.CancelFunc
			stopCtx, cancelStop = context.WithTimeout(stopCtx, stopTimeout)
			defer cancelStop()
		}
		if err := stopFunc(stopCtx); err != nil {
			return err
		}
		r.resetIfCurrent(ctx)
		return nil
	}

	r.resetIfCurrent(ctx)
	return nil
}

func (r *ServiceRunner) runWithRecovery(
	ctx context.Context, runFunc func(context.Context) error, errCh chan error, done chan struct{},
) {
	defer close(done)
	defer func() {
		if rec := recover(); rec != nil {
			select {
			case errCh <- fmt.Errorf("panic in RunFunc: %v", rec):
			default:
			}
		}
	}()

	if err := runFunc(ctx); err != nil {
		select {
		case errCh <- err:
		default:
		}
	}
}
