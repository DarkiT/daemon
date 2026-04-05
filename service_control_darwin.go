//go:build darwin
// +build darwin

// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"os"
	"strconv"
	"strings"
)

func (s *darwinLaunchdService) launchctlUID() (string, error) {
	current, err := darwinCurrentUser()
	if err == nil && current != nil && strings.TrimSpace(current.Uid) != "" {
		return strings.TrimSpace(current.Uid), nil
	}

	return strconv.Itoa(darwinGetUID()), nil
}

func (s *darwinLaunchdService) launchctlDomain() (string, error) {
	if !s.userService {
		return "system", nil
	}

	uid, err := s.launchctlUID()
	if err != nil {
		return "", err
	}

	guiDomain := "gui/" + uid
	exitCode, _, err := darwinRunWithOutput("launchctl", "print", guiDomain)
	if exitCode == 0 && err == nil {
		return guiDomain, nil
	}

	return "user/" + uid, nil
}

func (s *darwinLaunchdService) serviceTarget() (string, error) {
	domain, err := s.launchctlDomain()
	if err != nil {
		return "", err
	}

	return domain + "/" + s.Name, nil
}

func (s *darwinLaunchdService) serviceTargets() ([]string, error) {
	if !s.userService {
		return []string{"system/" + s.Name}, nil
	}

	uid, err := s.launchctlUID()
	if err != nil {
		return nil, err
	}

	return []string{
		"gui/" + uid + "/" + s.Name,
		"user/" + uid + "/" + s.Name,
	}, nil
}

func (s *darwinLaunchdService) resolvedServiceTarget() (string, bool, error) {
	targets, err := s.serviceTargets()
	if err != nil {
		return "", false, err
	}

	for _, target := range targets {
		exitCode, _, err := darwinRunWithOutput("launchctl", "print", target)
		if exitCode == 0 && err == nil {
			return target, true, nil
		}
	}

	target, err := s.serviceTarget()
	if err != nil {
		return "", false, err
	}

	return target, false, nil
}

func (s *darwinLaunchdService) Status() (Status, error) {
	exitCode, out, err := s.printServiceTarget()
	if exitCode == 0 && err == nil {
		if launchdRunningRegexp.MatchString(out) {
			return StatusRunning, nil
		}
		return StatusStopped, nil
	}

	confPath, err := s.getServiceFilePath()
	if err != nil {
		return StatusUnknown, err
	}

	if _, err = os.Stat(confPath); err == nil {
		return StatusStopped, nil
	}

	return StatusUnknown, ErrNotInstalled
}

func (s *darwinLaunchdService) Start() error {
	confPath, err := s.getServiceFilePath()
	if err != nil {
		return err
	}

	domain, err := s.launchctlDomain()
	if err != nil {
		return err
	}

	target, loaded, err := s.resolvedServiceTarget()
	if err != nil {
		return err
	}

	if !loaded {
		if err := darwinRun("launchctl", "bootstrap", domain, confPath); err != nil {
			exitCode, _, statusErr := s.printServiceTarget()
			if !(exitCode == 0 && statusErr == nil) {
				return err
			}
		}
	}

	return darwinRun("launchctl", "kickstart", target)
}

func (s *darwinLaunchdService) Stop() error {
	target, _, err := s.resolvedServiceTarget()
	if err != nil {
		return err
	}
	return darwinRun("launchctl", "bootout", target)
}

func (s *darwinLaunchdService) Restart() error {
	if err := s.Stop(); err != nil {
		return err
	}
	return s.Start()
}

func (s *darwinLaunchdService) printServiceTarget() (int, string, error) {
	target, err := s.serviceTarget()
	if err != nil {
		return 0, "", err
	}

	return darwinRunWithOutput("launchctl", "print", target)
}
