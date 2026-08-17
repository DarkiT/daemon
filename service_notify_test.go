package service

import (
	"testing"
	"time"
)

func TestReadyWithoutNotifySocket(t *testing.T) {
	t.Setenv("NOTIFY_SOCKET", "")
	if err := Ready(); err != nil {
		t.Fatalf("Ready() without socket: %v", err)
	}
}

func TestWaitReadyTimeoutAndSignal(t *testing.T) {
	resetReadyWait()
	done := make(chan struct{})
	go func() {
		waitReady(20 * time.Millisecond)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waitReady did not time out")
	}

	resetReadyWait()
	go func() {
		time.Sleep(5 * time.Millisecond)
		_ = Ready()
	}()
	waitReady(time.Second)
}
