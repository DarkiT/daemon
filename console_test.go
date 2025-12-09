package service

import (
	"bytes"
	"log"
	"testing"
)

func TestConsoleLoggerWrites(t *testing.T) {
	var buf bytes.Buffer
	origInfo, origWarn, origErr := ConsoleLogger.info, ConsoleLogger.warn, ConsoleLogger.err
	ConsoleLogger.info = log.New(&buf, "", 0)
	ConsoleLogger.warn = log.New(&buf, "", 0)
	ConsoleLogger.err = log.New(&buf, "", 0)
	t.Cleanup(func() {
		ConsoleLogger.info, ConsoleLogger.warn, ConsoleLogger.err = origInfo, origWarn, origErr
	})

	if err := ConsoleLogger.Infof("%s", "info"); err != nil {
		t.Fatalf("Infof err %v", err)
	}
	if err := ConsoleLogger.Warning("warn"); err != nil {
		t.Fatalf("Warning err %v", err)
	}
	if err := ConsoleLogger.Error("err"); err != nil {
		t.Fatalf("Error err %v", err)
	}
	if err := ConsoleLogger.Infof("formatted %d", 1); err != nil {
		t.Fatalf("Infof second err %v", err)
	}
	if err := ConsoleLogger.Warningf("warn %s", "f"); err != nil {
		t.Fatalf("Warningf err %v", err)
	}
	if err := ConsoleLogger.Info("info"); err != nil {
		t.Fatalf("Info err %v", err)
	}
	if err := ConsoleLogger.Infof("info"); err != nil {
		t.Fatalf("Info err %v", err)
	}
	if err := ConsoleLogger.Errorf("err %s", "f"); err != nil {
		t.Fatalf("Errorf err %v", err)
	}
	if buf.Len() == 0 {
		t.Fatalf("expected log output")
	}
}
