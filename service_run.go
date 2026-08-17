// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"context"
	"os/signal"
)

// completer 由 ServiceRunner 实现：RunFunc 结束时关闭通道，让平台 Run() 退出等待。
type completer interface {
	completion() <-chan struct{}
}

func runService(i Interface, s Service, option KeyValue) error {
	if err := i.Start(s); err != nil {
		return err
	}
	option.funcSingle(optionRunWait, defaultRunWait(i))()
	return i.Stop(s)
}

func defaultRunWait(i Interface) func() {
	return func() {
		ctx, stop := signal.NotifyContext(context.Background(), interruptSignals()...)
		defer stop()

		if c, ok := i.(completer); ok {
			if done := c.completion(); done != nil {
				select {
				case <-ctx.Done():
				case <-done:
				}
				return
			}
		}
		<-ctx.Done()
	}
}
