package service

import "testing"

func TestValidControlActions(t *testing.T) {
	actions := ValidControlActions()
	if len(actions) != 7 {
		t.Fatalf("expected 7 actions, got %d: %v", len(actions), actions)
	}
	for _, a := range actions {
		if !IsValidControlAction(a) {
			t.Fatalf("ValidControlActions returned %q but IsValidControlAction says invalid", a)
		}
	}
}

func TestIsValidControlAction(t *testing.T) {
	for _, a := range []string{"start", "stop", "restart", "install", "uninstall", "status", "reinstall"} {
		if !IsValidControlAction(a) {
			t.Fatalf("%q should be valid", a)
		}
	}
	for _, a := range []string{"", "reload", "STOP", "foo"} {
		if IsValidControlAction(a) {
			t.Fatalf("%q should be invalid", a)
		}
	}
}
