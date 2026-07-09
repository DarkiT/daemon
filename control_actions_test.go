package service

import "testing"

func TestValidControlActions(t *testing.T) {
	actions := ValidControlActions()
	if len(actions) != 5 {
		t.Fatalf("expected 5 actions, got %d: %v", len(actions), actions)
	}
	for _, a := range actions {
		if !IsValidControlAction(a) {
			t.Fatalf("ValidControlActions returned %q but IsValidControlAction says invalid", a)
		}
	}
}

func TestIsValidControlAction(t *testing.T) {
	for _, a := range []string{"start", "stop", "restart", "install", "uninstall"} {
		if !IsValidControlAction(a) {
			t.Fatalf("%q should be valid", a)
		}
	}
	for _, a := range []string{"", "status", "reload", "STOP", "foo"} {
		if IsValidControlAction(a) {
			t.Fatalf("%q should be invalid", a)
		}
	}
}
