//go:build windows
// +build windows

// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

func platformLogDirectory() string {
	return `C:\ProgramData`
}

func chownPathToUser(string, string) error {
	return nil
}
