// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const maxPathSize = 32 * 1024

const (
	version                   = "darwin-launchd"
	defaultDarwinLogDirectory = "/var/log"
)

// launchd 依赖软等待（实验性）相关配置。
const (
	launchdWaitMaxRetries = 30
	launchdWaitInterval   = 2 * time.Second
)

var (
	darwinGetPPID        = os.Getppid    //nolint:gochecknoglobals
	darwinCurrentUser    = user.Current  //nolint:gochecknoglobals
	darwinGetUID         = os.Getuid     //nolint:gochecknoglobals
	darwinRun            = run           //nolint:gochecknoglobals
	darwinRunWithOutput  = runWithOutput //nolint:gochecknoglobals
	darwinProcName       = darwinProcessName
	launchdRunningRegexp = regexp.MustCompile(
		`(?m)(?:\bstate = running\b|\bpid = ([1-9][0-9]*)\b|"PID" = ([1-9][0-9]*);)`,
	) //nolint:gochecknoglobals
)

type darwinSystem struct{}

func (darwinSystem) String() string {
	return version
}

func (darwinSystem) Detect() bool {
	return true
}

func (darwinSystem) Interactive() bool {
	return interactive
}

func (darwinSystem) New(i Interface, c *Config) (Service, error) {
	s := &darwinLaunchdService{
		i:      i,
		Config: c,

		userService: c.Option.bool(optionUserService, optionUserServiceDefault),
	}

	return s, nil
}

func init() {
	ChooseSystem(darwinSystem{})
}

var interactive = false

func init() {
	var err error
	interactive, err = isInteractive()
	if err != nil {
		panic(err)
	}
}

func darwinProcessName(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid pid %d", pid)
	}

	exitCode, out, err := darwinRunWithOutput("ps", "-o", "comm=", "-p", strconv.Itoa(pid))
	if err != nil {
		return "", err
	}
	if exitCode != 0 {
		return "", fmt.Errorf("ps exited with code %d", exitCode)
	}

	name := filepath.Base(strings.TrimSpace(out))
	if name == "" {
		return "", fmt.Errorf("empty process name for pid %d", pid)
	}

	return name, nil
}

func isInteractive() (bool, error) {
	ppid := darwinGetPPID()
	if ppid <= 0 {
		return true, nil
	}

	parentName, err := darwinProcName(ppid)
	if err == nil {
		return parentName != "launchd", nil
	}

	// 兜底保持历史行为：launchd daemon 的父进程通常是 1。
	return ppid != 1, nil
}

type darwinLaunchdService struct {
	i Interface
	*Config

	userService bool
}

func (s *darwinLaunchdService) String() string {
	if len(s.DisplayName) > 0 {
		return s.DisplayName
	}
	return s.Name
}

func (s *darwinLaunchdService) Platform() string {
	return version
}

func (s *darwinLaunchdService) Run() error {
	err := s.i.Start(s)
	if err != nil {
		return err
	}

	s.Option.funcSingle(optionRunWait, func() {
		ctx, stop := signal.NotifyContext(context.Background(),
			syscall.SIGTERM, os.Interrupt)
		defer stop()
		<-ctx.Done()
	})()

	return s.i.Stop(s)
}

func (s *darwinLaunchdService) Logger(errs chan<- error) (Logger, error) {
	if interactive {
		return ConsoleLogger, nil
	}
	return s.SystemLogger(errs)
}

func (s *darwinLaunchdService) SystemLogger(errs chan<- error) (Logger, error) {
	return newSysLogger(s.Name, errs)
}
