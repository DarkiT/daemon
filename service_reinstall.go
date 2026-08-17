// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type installForcer interface {
	setInstallForce(bool)
}

// Reinstall 覆盖已有服务配置并重新登记，用于发布升级。
// 若实现嵌入 *Config，则临时打开 Force 后走 Install（不先卸载）。
// 否则回退为 uninstall（忽略未安装）+ install，并在原先运行时重新 Start。
func Reinstall(s Service) error {
	if isNilValue(s) {
		return ErrNilService
	}
	if f, ok := s.(installForcer); ok {
		f.setInstallForce(true)
		defer f.setInstallForce(false)
		return s.Install()
	}
	return reinstallFallback(s)
}

func reinstallFallback(s Service) error {
	wasRunning := false
	if st, err := s.Status(); err == nil && st == StatusRunning {
		wasRunning = true
	}
	if err := s.Uninstall(); err != nil && !ignoreUninstallError(err) {
		return err
	}
	if err := s.Install(); err != nil {
		return err
	}
	if wasRunning {
		return s.Start()
	}
	return nil
}

func ignoreUninstallError(err error) bool {
	if err == nil {
		return true
	}
	if errors.Is(err, ErrNotInstalled) || errors.Is(err, os.ErrNotExist) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not installed") ||
		strings.Contains(msg, "no such file") ||
		strings.Contains(msg, "does not exist")
}

func openInstallFile(path string, perm os.FileMode, overwrite bool) (f *os.File, existed bool, err error) {
	_, statErr := os.Stat(path)
	existed = statErr == nil
	if existed && !overwrite {
		return nil, true, fmt.Errorf("%w: %s", ErrAlreadyInstalled, path)
	}
	f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	return f, existed, err
}

func rollbackNewInstallFile(path string, existed bool) error {
	if existed {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
