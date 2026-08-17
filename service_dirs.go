// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"os"
	"path/filepath"
)

func (c *Config) beginInstall() error {
	if err := checkInstallPrivilege(c.isUserService()); err != nil {
		return err
	}
	return c.prepareRuntimeDirs()
}

func (c *Config) beginUninstall() error {
	return checkInstallPrivilege(c.isUserService())
}

func (c *Config) prepareRuntimeDirs() error {
	if c == nil {
		return nil
	}
	for _, dir := range c.runtimeDirs() {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if c.UserName != "" && shouldChownRuntimeDir(dir) {
			if err := chownPathToUser(dir, c.UserName); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Config) runtimeDirs() []string {
	var dirs []string
	if c.WorkingDirectory != "" {
		dirs = append(dirs, c.WorkingDirectory)
	}
	if logDir := c.Option.string(optionLogDirectory, ""); logDir != "" {
		dirs = append(dirs, logDir)
	} else if c.Option.bool(optionLogOutput, optionLogOutputDefault) {
		dirs = append(dirs, filepath.Join(platformLogDirectory(), c.Name))
	}
	if pid := c.Option.string(optionPIDFile, ""); pid != "" {
		dirs = append(dirs, filepath.Dir(pid))
	}
	return dirs
}

func shouldChownRuntimeDir(path string) bool {
	switch filepath.Clean(path) {
	case "/", "/var", "/var/log", "/var/run", "/run", "/tmp", "/var/tmp",
		`C:\`, `C:\Windows`, `C:\Windows\System32`:
		return false
	default:
		return true
	}
}
