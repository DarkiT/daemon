// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

//go:build darwin
// +build darwin

package service

import (
	"bytes"
	"errors"
	"os/user"
	"testing"
	"text/template"
	"time"

	"github.com/google/go-cmp/cmp"
)

func TestDarwinLaunchdRender(t *testing.T) {
	base := Config{
		Name:             "ServiceName",
		DisplayName:      "ServiceDisplayName",
		Description:      "ServiceDescription",
		Executable:       "/usr/local/bin/executable",
		WorkingDirectory: "/usr/local/bin",
	}

	makeConfig := func(option KeyValue) *Config {
		cfg := base // copy base
		cfg.Option = option
		return &cfg
	}

	makePlist := func(cfg *Config, m map[string]interface{}) string {
		functions := template.FuncMap{
			"bool": func(v bool) string {
				if v {
					return "true"
				}
				return "false"
			},
		}
		cm := make(map[string]interface{})
		for k, v := range m {
			cm[k] = v
		}
		cm[optionSessionCreate] = optionSessionCreateDefault
		cm[optionKeepAlive] = optionKeepAliveDefault
		cm[optionRunAtLoad] = optionRunAtLoadDefault
		cm["Name"] = cfg.Name
		cm["Path"] = cfg.Executable
		cm["ProgramArguments"] = append([]string{cfg.Executable}, cfg.Arguments...)
		cm["WorkingDirectory"] = cfg.WorkingDirectory
		cm["StandardOutPath"] = "/var/log/" + cfg.Name + ".out.log"
		cm["StandardErrorPath"] = "/var/log/" + cfg.Name + ".err.log"
		cm["Config"] = cfg

		tmpl := template.Must(template.New("").Funcs(functions).Parse(launchdConfig))
		var buf bytes.Buffer
		err := tmpl.Execute(&buf, cm)
		if err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}

	tests := []struct {
		name  string
		cfg   *Config
		plist string
	}{
		{
			name:  "nil options",
			cfg:   makeConfig(nil),
			plist: makePlist(makeConfig(nil), nil),
		},
		{
			name:  "empty options",
			cfg:   makeConfig(map[string]interface{}{}),
			plist: makePlist(makeConfig(nil), nil),
		},
		{
			name: "with Timeout.Stop",
			cfg: func() *Config {
				cfg := makeConfig(nil)
				cfg.Timeout.Stop = 30 * time.Second
				return cfg
			}(),
			plist: func() string {
				cfg := makeConfig(nil)
				cfg.Timeout.Stop = 30 * time.Second
				return makePlist(cfg, nil)
			}(),
		},
		{
			name: "with Timeout.Restart",
			cfg: func() *Config {
				cfg := makeConfig(nil)
				cfg.Timeout.Restart = 45 * time.Second
				return cfg
			}(),
			plist: func() string {
				cfg := makeConfig(nil)
				cfg.Timeout.Restart = 45 * time.Second
				return makePlist(cfg, nil)
			}(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dsvc := &darwinLaunchdService{
				Config:      tc.cfg,
				userService: tc.cfg.Option.bool(optionUserService, optionUserServiceDefault),
			}

			var buf bytes.Buffer
			err := dsvc.render(&buf)
			if err != nil {
				t.Fatal(err)
			}
			plist := buf.String()
			diff := cmp.Diff(tc.plist, plist)
			if diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestDarwinResolvedServiceTarget(t *testing.T) {
	oldCurrentUser, oldGetUID, oldRunWithOutput := darwinCurrentUser, darwinGetUID, darwinRunWithOutput
	t.Cleanup(func() {
		darwinCurrentUser = oldCurrentUser
		darwinGetUID = oldGetUID
		darwinRunWithOutput = oldRunWithOutput
	})

	darwinCurrentUser = func() (*user.User, error) {
		return &user.User{Uid: "501"}, nil
	}
	darwinGetUID = func() int { return 501 }
	darwinRunWithOutput = func(command string, arguments ...string) (int, string, error) {
		if len(arguments) == 2 && arguments[0] == "print" && arguments[1] == "gui/501/svc" {
			return 1, "", errors.New("not loaded in gui domain")
		}
		if len(arguments) == 2 && arguments[0] == "print" && arguments[1] == "user/501/svc" {
			return 0, "state = running", nil
		}
		return 1, "", errors.New("unexpected target")
	}

	svc := &darwinLaunchdService{
		Config:      &Config{Name: "svc", Option: KeyValue{optionUserService: true}},
		userService: true,
	}

	target, loaded, err := svc.resolvedServiceTarget()
	if err != nil {
		t.Fatalf("resolvedServiceTarget err: %v", err)
	}
	if !loaded {
		t.Fatalf("expected loaded service target")
	}
	if target != "user/501/svc" {
		t.Fatalf("unexpected target %q", target)
	}
}

func TestDarwinLaunchdRunningRegexp(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want bool
	}{
		{name: "state running", out: "state = running", want: true},
		{name: "modern pid", out: "pid = 123", want: true},
		{name: "legacy pid", out: "\"PID\" = 456;", want: true},
		{name: "stopped", out: "state = waiting", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := launchdRunningRegexp.MatchString(tc.out); got != tc.want {
				t.Fatalf("want %v, got %v for %q", tc.want, got, tc.out)
			}
		})
	}
}

func TestDarwinIsInteractiveUsesParentProcessName(t *testing.T) {
	oldGetPPID, oldProcName := darwinGetPPID, darwinProcName
	t.Cleanup(func() {
		darwinGetPPID = oldGetPPID
		darwinProcName = oldProcName
	})

	tests := []struct {
		name     string
		ppid     int
		procName string
		procErr  error
		want     bool
	}{
		{name: "launchd parent", ppid: 321, procName: "/sbin/launchd", want: false},
		{name: "shell parent", ppid: 321, procName: "/bin/zsh", want: true},
		{name: "fallback to ppid one", ppid: 1, procErr: errors.New("ps failed"), want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			darwinGetPPID = func() int { return tc.ppid }
			darwinProcName = func(pid int) (string, error) {
				if pid != tc.ppid {
					t.Fatalf("unexpected pid: %d", pid)
				}
				return tc.procName, tc.procErr
			}

			got, err := isInteractive()
			if err != nil {
				t.Fatalf("isInteractive err: %v", err)
			}
			if got != tc.want {
				t.Fatalf("want %v, got %v", tc.want, got)
			}
		})
	}
}
