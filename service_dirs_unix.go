//go:build !windows
// +build !windows

// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"os"
	"os/user"
	"strconv"
)

func platformLogDirectory() string {
	return defaultLogDirectory
}

func chownPathToUser(path, userName string) error {
	if userName == "" {
		return nil
	}
	u, err := user.Lookup(userName)
	if err != nil {
		return err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return err
	}
	return os.Chown(path, uid, gid)
}
