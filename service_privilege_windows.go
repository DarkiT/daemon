//go:build windows
// +build windows

// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func checkInstallPrivilege(userService bool) error {
	if userService {
		return nil
	}
	if !isWindowsAdmin() {
		return fmt.Errorf("%w: system-level install/uninstall requires Administrator", ErrPermission)
	}
	return nil
}

func isWindowsAdmin() bool {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}
