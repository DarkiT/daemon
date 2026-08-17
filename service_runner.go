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

// completion 供平台 Run() 在 RunFunc 提前结束时退出等待。
// 仅 RunFunc 模式在启动后返回有效通道；StartFunc 模式返回 nil，保持信号等待。
func (r *ServiceRunner) completion() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.RunFunc == nil {
		return nil
	}
	return r.done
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
			// 超时：旧 RunFunc goroutine 尚未退出。若此刻同步 reset，后续 Start 会看到
			// r.ctx==nil 而用新 ctx 再起一个 goroutine，与仍存活的旧 goroutine 并发运行
			// 并造成泄漏。改为异步等待旧 goroutine 真正退出（done 关闭）后再 reset：
			// 在其退出前 r.ctx 保持非空，Start 变为幂等 no-op，杜绝并发双跑；退出后
			// 自动 reset 以允许重启。resetIfCurrent 仅在 r.ctx 仍等于旧 ctx 时才生效，
			// 若期间已被替换则安全跳过。
			go func() {
				<-done
				r.resetIfCurrent(ctx)
			}()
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

// runWithRecovery 在独立 goroutine 中执行 RunFunc，捕获 panic 并将错误送入 errCh。
//
// 平台层 Run() 通过 completer 同时等待信号与本函数关闭的 done 通道。
// RunFunc 提前返回时 done 关闭，Run() 随即调用 Stop 并退出，避免空壳守护进程。
// 仅 StartFunc 模式没有 completion 通道，仍按信号等待。
func (r *ServiceRunner) runWithRecovery(
	ctx context.Context, runFunc func(context.Context) error, errCh chan error, done chan struct{},
) {
	defer close(done)
	defer func() {
		if rec := recover(); rec != nil {
			// panic 恒为异常退出：记录后送入 errCh 供 Stop 读取。
			_ = ConsoleLogger.Errorf("RunFunc panicked before Stop: %v", rec)
			select {
			case errCh <- fmt.Errorf("panic in RunFunc: %v", rec):
			default:
			}
		}
	}()

	err := runFunc(ctx)

	// ctx 尚未取消即退出：记录后由平台 Run() 通过 completion 通道收尾。
	if ctx.Err() == nil {
		if err != nil {
			_ = ConsoleLogger.Errorf("RunFunc exited early with error before Stop: %v", err)
		} else {
			_ = ConsoleLogger.Warning("RunFunc returned before Stop was requested")
		}
	}

	if err != nil {
		select {
		case errCh <- err:
		default:
		}
	}
}
