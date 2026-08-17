// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"sync"
	"time"
)

var (
	readyMu sync.Mutex
	readyCh chan struct{}
)

func resetReadyWait() {
	readyMu.Lock()
	readyCh = make(chan struct{})
	readyMu.Unlock()
}

func signalReadyWait() {
	readyMu.Lock()
	ch := readyCh
	readyMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func waitReady(timeout time.Duration) {
	readyMu.Lock()
	ch := readyCh
	readyMu.Unlock()
	if ch == nil {
		return
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	select {
	case <-ch:
	case <-time.After(timeout):
	}
}

// Ready 通知服务管理器：业务已就绪。
// systemd 在 NOTIFY_SOCKET 存在时发送 READY=1；Windows 在 Type=notify 时解除 StartPending。
// 非通知模式或前台运行时为空操作。
func Ready() error {
	signalReadyWait()
	return notifyReady()
}
