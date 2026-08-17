package service

import "testing"

type forceInstallStub struct {
	*Config
	controlStub
	sawForce bool
}

func (f *forceInstallStub) Install() error {
	f.sawForce = f.Force
	return f.controlStub.Install()
}

func TestReinstallUsesForceWhenConfigEmbedded(t *testing.T) {
	s := &forceInstallStub{Config: &Config{Name: "reinstall"}}
	if err := Reinstall(s); err != nil {
		t.Fatalf("Reinstall: %v", err)
	}
	if !s.sawForce {
		t.Fatal("expected Install to see Force=true")
	}
	if s.Force {
		t.Fatal("Force should be restored after Reinstall")
	}
	if len(s.calls) != 1 || s.calls[0] != "install" {
		t.Fatalf("expected single install, got %v", s.calls)
	}
}

func TestReinstallNilService(t *testing.T) {
	if err := Reinstall(nil); err == nil {
		t.Fatal("expected ErrNilService")
	}
}
