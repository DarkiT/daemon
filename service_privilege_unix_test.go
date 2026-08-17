//go:build !windows
// +build !windows

package service

import (
	"errors"
	"testing"
)

func TestCheckInstallPrivilege(t *testing.T) {
	orig := installUID
	t.Cleanup(func() { installUID = orig })

	installUID = func() int { return 1000 }
	if err := checkInstallPrivilege(false); !errors.Is(err, ErrPermission) {
		t.Fatalf("non-root system install: %v", err)
	}
	if err := checkInstallPrivilege(true); err != nil {
		t.Fatalf("user service should skip privilege: %v", err)
	}

	installUID = func() int { return 0 }
	if err := checkInstallPrivilege(false); err != nil {
		t.Fatalf("root system install: %v", err)
	}
}
