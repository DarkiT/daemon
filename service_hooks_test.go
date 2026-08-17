//go:build linux
// +build linux

package service

import (
	"bytes"
	"strings"
	"testing"
	"text/template"
)

// renderSystemdLifecycle 复用真实模板渲染钩子相关片段，便于断言输出内容。
func renderSystemdLifecycle(t *testing.T, cfg *Config) string {
	t.Helper()

	data := &struct {
		*Config
		Path                  string
		HasOutputFileSupport  bool
		ReloadSignal          string
		PIDFile               string
		LimitNOFILE           int
		Restart               string
		RestartSecOption      string
		RestartSecDefault     string
		SuccessExitStatus     string
		LogOutput             bool
		LogDirectory          string
		KillMode              string
		KillSignal            string
		TimeoutStopSec        string
		EnvFile               string
		StartLimitBurst       int
		StartLimitIntervalSec int
		ExecStartPre          []string
		ExecStartPost         []string
		ExecStopPost          []string
		OnFailureUnit         string
		WantedBy              string
		Type                  string
	}{
		Config:                cfg,
		Path:                  "/opt/bin/app",
		HasOutputFileSupport:  true,
		ReloadSignal:          "",
		PIDFile:               "",
		LimitNOFILE:           -1,
		Restart:               "",
		RestartSecOption:      "",
		RestartSecDefault:     "120s",
		SuccessExitStatus:     "",
		LogOutput:             false,
		LogDirectory:          "/var/log",
		KillMode:              "",
		KillSignal:            "",
		TimeoutStopSec:        "",
		EnvFile:               "",
		StartLimitBurst:       0,
		StartLimitIntervalSec: 0,
		ExecStartPre:          optionStringSlice(cfg.Option, optionExecStartPre),
		ExecStartPost:         optionStringSlice(cfg.Option, optionExecStartPost),
		ExecStopPost:          optionStringSlice(cfg.Option, optionExecStopPost),
		OnFailureUnit:         strings.Join(optionStringSlice(cfg.Option, optionOnFailureUnit), " "),
		Type:                  cfg.systemdType(),
	}

	var buf bytes.Buffer
	tpl := template.Must(template.New("systemd").Funcs(getTemplateFunctions()).Parse(systemdScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("render systemd template: %v", err)
	}

	return buf.String()
}

// renderUpstartLifecycle 生成 upstart 配置文本，聚焦 pre/post 钩子内容。
func renderUpstartLifecycle(t *testing.T, cfg *Config) string {
	t.Helper()

	data := &struct {
		*Config
		Path            string
		HasKillStanza   bool
		HasSetUIDStanza bool
		LogOutput       bool
		LogDirectory    string
	}{
		Config:          cfg,
		Path:            "/opt/bin/app",
		HasKillStanza:   true,
		HasSetUIDStanza: true,
		LogOutput:       false,
		LogDirectory:    "/var/log",
	}

	var buf bytes.Buffer
	tpl := template.Must(template.New("upstart").Funcs(getTemplateFunctions()).Parse(upstartScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("render upstart template: %v", err)
	}

	return buf.String()
}

func TestSystemdLifecycleHooks(t *testing.T) {
	tcases := []struct {
		name    string
		option  KeyValue
		want    []string
		notWant []string
	}{
		{
			name: "hooks enabled",
			option: KeyValue{
				OptionExecStartPre:  []interface{}{"-/opt/pre-a.sh", " /opt/pre-b.sh --flag "},
				OptionExecStartPost: "echo post-ok\n /opt/post-ready.sh  ",
				OptionExecStopPost:  []string{" /opt/cleanup.sh ", "-/opt/after-stop.sh --force"},
				OptionOnFailureUnit: []string{"alert@%n.service", "notify.service"},
			},
			want: []string{
				"ExecStartPre=-/opt/pre-a.sh",
				"ExecStartPre=/opt/pre-b.sh --flag",
				"ExecStartPost=echo post-ok",
				"ExecStartPost=/opt/post-ready.sh",
				"ExecStopPost=/opt/cleanup.sh",
				"ExecStopPost=-/opt/after-stop.sh --force",
				"OnFailure=alert@%n.service notify.service",
			},
		},
		{
			name:    "hooks disabled when option empty",
			option:  nil,
			notWant: []string{"ExecStartPre=", "ExecStartPost=", "ExecStopPost=", "OnFailure="},
		},
	}

	for _, tc := range tcases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Name: "svc", Description: "demo", Option: tc.option}
			content := renderSystemdLifecycle(t, cfg)

			for _, expect := range tc.want {
				if !strings.Contains(content, expect) {
					t.Fatalf("want %q in systemd unit, got: %s", expect, content)
				}
			}

			for _, reject := range tc.notWant {
				if strings.Contains(content, reject) {
					t.Fatalf("unexpected %q in systemd unit: %s", reject, content)
				}
			}

			if len(tc.want) > 0 {
				idxPre := strings.Index(content, "ExecStartPre=-/opt/pre-a.sh")
				idxStart := strings.Index(content, "ExecStart=/opt/bin/app")
				if idxPre == -1 || idxStart == -1 || idxPre > idxStart {
					t.Fatalf("ExecStartPre 应位于 ExecStart 之前，content=%s", content)
				}
			}
		})
	}
}

func TestUpstartLifecycleHooks(t *testing.T) {
	tcases := []struct {
		name    string
		option  KeyValue
		want    []string
		notWant []string
	}{
		{
			name: "custom hooks preserved",
			option: KeyValue{
				OptionPreStartScript: "echo prepare\nexport FLAG=1",
				OptionPostStopScript: "echo cleanup && rm -f /tmp/demo.pid",
			},
			want: []string{
				"echo prepare",
				"export FLAG=1",
				"post-stop script",
				"echo cleanup && rm -f /tmp/demo.pid",
			},
		},
		{
			name:    "no hooks when option nil",
			option:  nil,
			want:    []string{"test -x /opt/bin/app || { stop; exit 0; }"}, // 保留默认探测
			notWant: []string{"echo prepare", "post-stop script", "rm -f /tmp/demo.pid"},
		},
	}

	for _, tc := range tcases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Name: "svc", Description: "demo", Option: tc.option}
			content := renderUpstartLifecycle(t, cfg)

			for _, expect := range tc.want {
				if !strings.Contains(content, expect) {
					t.Fatalf("want %q in upstart config, got: %s", expect, content)
				}
			}

			for _, reject := range tc.notWant {
				if strings.Contains(content, reject) {
					t.Fatalf("unexpected %q in upstart config: %s", reject, content)
				}
			}
		})
	}
}
