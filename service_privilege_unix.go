//go:build !windows
// +build !windows

// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"fmt"
	"os"
)

var installUID = os.Geteuid //nolint:gochecknoglobals

func checkInstallPrivilege(userService bool) error {
	if userService {
		return nil
	}
	if installUID() != 0 {
		return fmt.Errorf("%w: system-level install/uninstall requires root", ErrPermission)
	}
	return nil
}
