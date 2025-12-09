// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

//go:build linux || darwin || solaris || aix || freebsd
// +build linux darwin solaris aix freebsd

package service

import (
	"bytes"
	"fmt"
	"io"
	"log/syslog"
	"os/exec"
	"syscall"
)

const defaultLogDirectory = "/var/log"

func newSysLogger(name string, errs chan<- error) (Logger, error) {
	w, err := syslog.New(syslog.LOG_INFO, name)
	if err != nil {
		return nil, err
	}
	return sysLogger{writer: w, errs: errs}, nil
}

type sysLogger struct {
	writer syslogWriter
	errs   chan<- error
}

type syslogWriter interface {
	Err(string) error
	Warning(string) error
	Info(string) error
}

func (s sysLogger) send(err error) error {
	if err != nil && s.errs != nil {
		s.errs <- err
	}
	return err
}

func (s sysLogger) Error(v ...interface{}) error {
	return s.send(s.writer.Err(fmt.Sprint(v...)))
}

func (s sysLogger) Warning(v ...interface{}) error {
	return s.send(s.writer.Warning(fmt.Sprint(v...)))
}

func (s sysLogger) Info(v ...interface{}) error {
	return s.send(s.writer.Info(fmt.Sprint(v...)))
}

func (s sysLogger) Errorf(format string, a ...interface{}) error {
	return s.send(s.writer.Err(fmt.Sprintf(format, a...)))
}

func (s sysLogger) Warningf(format string, a ...interface{}) error {
	return s.send(s.writer.Warning(fmt.Sprintf(format, a...)))
}

func (s sysLogger) Infof(format string, a ...interface{}) error {
	return s.send(s.writer.Info(fmt.Sprintf(format, a...)))
}

func run(command string, arguments ...string) error {
	_, _, err := runCommand(command, false, arguments...)
	return err
}

func runWithOutput(command string, arguments ...string) (int, string, error) {
	return runCommand(command, true, arguments...)
}

func runCommand(command string, readStdout bool, arguments ...string) (int, string, error) {
	cmd := exec.Command(command, arguments...)

	var output string
	var stdout io.ReadCloser
	var err error
	waited := false
	waitCmd := func() (int, string, error) {
		if waited {
			// 已经 Wait 过，避免重复调用引发 "Wait was already called"
			return 0, output, nil
		}
		waited = true
		if err := cmd.Wait(); err != nil {
			exitStatus, ok := isExitError(err)
			if ok {
				// 命令以非零状态退出，返回退出码供调用方判断
				return exitStatus, output, err
			}
			// 其它错误直接返回包装后的信息
			return 0, output, fmt.Errorf("%q failed: %w", command, err)
		}
		return 0, output, nil
	}

	if readStdout {
		// Connect pipe to read Stdout
		stdout, err = cmd.StdoutPipe()
		if err != nil {
			// Failed to connect pipe
			return 0, "", fmt.Errorf("%q failed to connect stdout pipe: %w", command, err)
		}
	}

	// Connect pipe to read Stderr
	stderr, err := cmd.StderrPipe()
	if err != nil {
		// Failed to connect pipe
		return 0, "", fmt.Errorf("%q failed to connect stderr pipe: %w", command, err)
	}

	// Do not use cmd.Run()
	if err := cmd.Start(); err != nil {
		// Problem while copying stdin, stdout, or stderr
		return 0, "", fmt.Errorf("%q failed: %w", command, err)
	}

	// Zero exit status
	// Darwin: launchctl can fail with a zero exit status,
	// so check for empty stderr
	if command == "launchctl" {
		slurp, _ := io.ReadAll(stderr)
		if len(slurp) > 0 && !bytes.HasSuffix(slurp, []byte("Operation now in progress\n")) {
			// 先回收子进程再返回错误，避免僵尸进程
			_, _, _ = waitCmd()
			return 0, "", fmt.Errorf("%q failed with stderr: %s", command, slurp)
		}
	}

	if readStdout {
		out, err := io.ReadAll(stdout)
		if err != nil {
			// Read 失败也要 Wait 保证子进程回收，再返回原始错误
			_, _, _ = waitCmd()
			return 0, "", fmt.Errorf("%q failed while attempting to read stdout: %w", command, err)
		} else if len(out) > 0 {
			output = string(out)
		}
	}

	return waitCmd()
}

func isExitError(err error) (int, bool) {
	if exiterr, ok := err.(*exec.ExitError); ok {
		if status, ok := exiterr.Sys().(syscall.WaitStatus); ok {
			return status.ExitStatus(), true
		}
	}

	return 0, false
}
