//go:build linux || darwin || solaris || aix || freebsd

package service

import "testing"

type fakeSyslogWriter struct {
	calls []string
}

func (f *fakeSyslogWriter) Err(s string) error {
	f.calls = append(f.calls, "err:"+s)
	return nil
}

func (f *fakeSyslogWriter) Warning(s string) error {
	f.calls = append(f.calls, "warn:"+s)
	return nil
}

func (f *fakeSyslogWriter) Info(s string) error {
	f.calls = append(f.calls, "info:"+s)
	return nil
}

func TestSysLoggerMethods(t *testing.T) {
	fw := &fakeSyslogWriter{}
	errs := make(chan error, 2)
	logger := sysLogger{writer: fw, errs: errs}

	_ = logger.Error("a")
	_ = logger.Warning("b")
	_ = logger.Info("c")
	_ = logger.Errorf("%s", "d")
	_ = logger.Warningf("%s", "e")
	_ = logger.Infof("%s", "f")

	if len(fw.calls) != 6 {
		t.Fatalf("expected 6 calls, got %d", len(fw.calls))
	}
}
