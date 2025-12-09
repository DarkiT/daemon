//go:build linux
// +build linux

package service

import (
	"bytes"
	"strings"
	"testing"
	"text/template"
	"time"
)

// renderSystemdUnit 生成 systemd 配置内容，便于针对模板行为进行断言。
func renderSystemdUnit(t *testing.T, cfg *Config) string {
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
	}{
		Config:                cfg,
		Path:                  "/usr/bin/app",
		HasOutputFileSupport:  true,
		ReloadSignal:          cfg.Option.string(optionReloadSignal, ""),
		PIDFile:               cfg.Option.string(optionPIDFile, ""),
		LimitNOFILE:           cfg.Option.int(optionLimitNOFILE, optionLimitNOFILEDefault),
		Restart:               cfg.Option.string(optionRestart, "always"),
		RestartSecOption:      cfg.Option.string(optionRestartSec, ""),
		RestartSecDefault:     "120s",
		SuccessExitStatus:     cfg.Option.string(optionSuccessExitStatus, ""),
		LogOutput:             cfg.Option.bool(optionLogOutput, optionLogOutputDefault),
		LogDirectory:          cfg.Option.string(optionLogDirectory, defaultLogDirectory),
		KillMode:              cfg.Option.string(optionKillMode, ""),
		KillSignal:            cfg.Option.string(optionKillSignal, ""),
		TimeoutStopSec:        cfg.Option.string(optionTimeoutStopSec, ""),
		EnvFile:               "",
		StartLimitBurst:       cfg.Option.int(OptionStartLimitBurst, 10),
		StartLimitIntervalSec: cfg.Option.int(OptionStartLimitIntervalSec, 5),
		ExecStartPre:          optionStringSlice(cfg.Option, optionExecStartPre),
		ExecStartPost:         optionStringSlice(cfg.Option, optionExecStartPost),
		ExecStopPost:          optionStringSlice(cfg.Option, optionExecStopPost),
		OnFailureUnit:         strings.Join(optionStringSlice(cfg.Option, optionOnFailureUnit), " "),
	}

	var buf bytes.Buffer
	tpl := template.Must(template.New("systemd").Funcs(getTemplateFunctions()).Parse(systemdScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute systemd template: %v", err)
	}

	return buf.String()
}

func assertContains(t *testing.T, content string, expects []string) {
	t.Helper()
	for _, s := range expects {
		if !strings.Contains(content, s) {
			t.Fatalf("content missing %q", s)
		}
	}
}

func assertNotContains(t *testing.T, content string, forbids []string) {
	t.Helper()
	for _, s := range forbids {
		if strings.Contains(content, s) {
			t.Fatalf("content should not include %q", s)
		}
	}
}

func TestTimeoutConfigZeroValues(t *testing.T) {
	cases := []struct {
		name           string
		cfg            Config
		wantContains   []string
		wantNotContain []string
	}{
		{
			name: "zero timeouts use defaults",
			cfg: Config{
				Name:        "demo",
				Description: "demo service",
			},
			wantContains:   []string{"RestartSec=120s"},
			wantNotContain: []string{"TimeoutStartSec=", "TimeoutStopSec="},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content := renderSystemdUnit(t, &tc.cfg)
			assertContains(t, content, tc.wantContains)
			assertNotContains(t, content, tc.wantNotContain)
		})
	}
}

func TestSystemdTimeoutTemplate(t *testing.T) {
	cases := []struct {
		name           string
		cfg            Config
		wantContains   []string
		wantNotContain []string
	}{
		{
			name: "explicit start stop restart",
			cfg: Config{
				Name:        "svc",
				Description: "demo",
				Timeout: TimeoutConfig{
					Start:   5 * time.Second,
					Stop:    7 * time.Second,
					Restart: 11 * time.Second,
				},
			},
			wantContains:   []string{"TimeoutStartSec=5", "TimeoutStopSec=7", "RestartSec=11"},
			wantNotContain: []string{"RestartSec=120s"},
		},
		{
			name: "option restart sec overrides config",
			cfg: Config{
				Name:        "svc",
				Description: "demo",
				Timeout:     TimeoutConfig{Restart: 9 * time.Second},
				Option:      KeyValue{optionRestartSec: "17s"},
			},
			wantContains:   []string{"RestartSec=17s"},
			wantNotContain: []string{"RestartSec=9"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content := renderSystemdUnit(t, &tc.cfg)
			assertContains(t, content, tc.wantContains)
			assertNotContains(t, content, tc.wantNotContain)
		})
	}
}

func TestSystemdRestartOptions(t *testing.T) {
	cases := []struct {
		name         string
		cfg          Config
		wantContains []string
		wantExclude  []string
	}{
		{
			name: "defaults applied",
			cfg:  Config{Name: "svc", Description: "demo"},
			wantContains: []string{
				"Restart=always",
				"RestartSec=120s",
				"StartLimitBurst=10",
				"StartLimitIntervalSec=5",
			},
		},
		{
			name: "custom restart options",
			cfg: Config{
				Name:        "svc",
				Description: "demo",
				Option: KeyValue{
					optionRestart:               "on-failure",
					optionRestartSec:            "30s",
					OptionStartLimitBurst:       3,
					OptionStartLimitIntervalSec: 60,
				},
			},
			wantContains: []string{
				"Restart=on-failure",
				"RestartSec=30s",
				"StartLimitBurst=3",
				"StartLimitIntervalSec=60",
			},
			wantExclude: []string{"RestartSec=120s"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content := renderSystemdUnit(t, &tc.cfg)
			assertContains(t, content, tc.wantContains)
			assertNotContains(t, content, tc.wantExclude)
		})
	}
}
