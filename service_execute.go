// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
)

// commandArgs 返回进程控制参数，测试可替换。
var commandArgs = func() []string { //nolint:gochecknoglobals
	if len(os.Args) < 2 {
		return nil
	}
	return os.Args[1:]
}

// statusOutput 为 status 动作的输出目标，测试可替换。
var statusOutput io.Writer = os.Stdout //nolint:gochecknoglobals

type funcRunner func(context.Context) error

func (f funcRunner) Run(ctx context.Context) error {
	return f(ctx)
}

// Execute 根据 args 运行服务或执行控制动作。
// 仅当首个参数（或 --service/--service=）是合法控制动作时才拦截；
// 业务参数如 --config 会落到 Run，避免吞掉应用自己的 flag。
func Execute(s Service, args ...string) error {
	if isNilValue(s) {
		return ErrNilService
	}
	action, ok := takeControlAction(args)
	if !ok {
		return s.Run()
	}
	return Control(s, action)
}

func takeControlAction(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	if IsValidControlAction(args[0]) {
		return args[0], true
	}
	switch args[0] {
	case "--service", "-service":
		if len(args) > 1 && IsValidControlAction(args[1]) {
			return args[1], true
		}
		return "", false
	}
	if v, ok := strings.CutPrefix(args[0], "--service="); ok && IsValidControlAction(v) {
		return v, true
	}
	if v, ok := strings.CutPrefix(args[0], "-service="); ok && IsValidControlAction(v) {
		return v, true
	}
	return "", false
}

func writeStatus(s Service) error {
	st, err := s.Status()
	if err != nil {
		return fmt.Errorf("Failed to status %v: %w", s, err)
	}
	_, err = fmt.Fprintln(statusOutput, st.String())
	return err
}

// Run 是最简洁的服务入口：用 run 函数与选项创建服务，再按命令行参数 Execute。
//
//	err := service.Run(func(ctx context.Context) error {
//	    <-ctx.Done()
//	    return nil
//	}, service.WithName("myservice"), service.WithAfter("network.target"))
func Run(fn func(context.Context) error, opts ...ConfigOption) error {
	if fn == nil {
		return ErrNilRunner
	}
	cfg, err := NewConfig(opts...)
	if err != nil {
		return err
	}
	s, err := NewFromRunner(funcRunner(fn), cfg)
	if err != nil {
		return err
	}
	return Execute(s, commandArgs()...)
}

// NewService 统一创建入口，接受 Interface、Runner 或 func(context.Context) error。
// 若实现同时满足 Interface 与 Runner，优先走 Interface（显式 Start/Stop）。
func NewService(impl any, c *Config) (Service, error) {
	if impl == nil || isNilValue(impl) {
		return nil, ErrNilServiceInterface
	}
	switch v := impl.(type) {
	case Interface:
		return newWithInterface(v, c)
	case Runner:
		return NewFromRunner(v, c)
	case func(context.Context) error:
		return NewFromRunner(funcRunner(v), c)
	default:
		return nil, ErrUnsupportedImplementation
	}
}
