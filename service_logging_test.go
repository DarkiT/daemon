package service

import (
	"fmt"
	"strings"
	"testing"
)

func TestGenerateLogrotateConfig(t *testing.T) {
	tests := []struct {
		name          string
		svcName       string
		logPath       string
		expectedStart string
	}{
		{
			name:          "explicit path",
			svcName:       "myapp",
			logPath:       "/tmp/myapp.log",
			expectedStart: "/tmp/myapp.log {",
		},
		{
			name:          "default path",
			svcName:       "myapp",
			logPath:       "  ",
			expectedStart: "/var/log/myapp.log {",
		},
		{
			name:          "empty name",
			svcName:       "",
			logPath:       "",
			expectedStart: "/var/log/.log {",
		},
		{
			name:          "special characters",
			svcName:       "my-app_01",
			logPath:       "",
			expectedStart: "/var/log/my-app_01.log {",
		},
	}

	requiredKeywords := []string{
		"daily",
		"rotate 7",
		"missingok",
		"notifempty",
		"compress",
		"delaycompress",
		"copytruncate",
		"dateext",
		"dateformat -%Y%m%d",
		"create 0640 root adm",
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg := GenerateLogrotateConfig(tt.svcName, tt.logPath)

			if !strings.HasPrefix(cfg, tt.expectedStart) {
				t.Fatalf("config start mismatch: want %q, got %q", tt.expectedStart, cfg)
			}

			for _, kw := range requiredKeywords {
				if !strings.Contains(cfg, kw) {
					t.Fatalf("config missing keyword %q in %q", kw, cfg)
				}
			}
		})
	}
}

func TestGenerateSystemdJournalConfig(t *testing.T) {
	tests := []struct {
		name      string
		svcName   string
		expectTag string
	}{
		{
			name:      "normal name",
			svcName:   "myapp",
			expectTag: "myapp",
		},
		{
			name:      "trimmed name",
			svcName:   "  demo-service  ",
			expectTag: "demo-service",
		},
		{
			name:      "empty name fallback",
			svcName:   "",
			expectTag: "service",
		},
	}

	requiredKeywords := []string{
		"[Journal]",
		"Storage=persistent",
		"SystemMaxUse=1G",
		"SystemKeepFree=10%",
		"MaxRetentionSec=2592000",
		"Compress=yes",
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg := GenerateSystemdJournalConfig(tt.svcName)

			expectPath := fmt.Sprintf("/var/log/journal/%s", tt.expectTag)
			if !strings.Contains(cfg, expectPath) {
				t.Fatalf("journald config should mention %q, got %q", expectPath, cfg)
			}

			for _, kw := range requiredKeywords {
				if !strings.Contains(cfg, kw) {
					t.Fatalf("journald config missing keyword %q in %q", kw, cfg)
				}
			}
		})
	}
}

func TestGenerateWindowsEventLogConfig(t *testing.T) {
	tests := []struct {
		name         string
		logName      string
		source       string
		expectLog    string
		expectSource string
	}{
		{
			name:         "explicit log and source",
			logName:      "Application",
			source:       "MyService",
			expectLog:    "Application",
			expectSource: "MyService",
		},
		{
			name:         "trim and reuse logName",
			logName:      "  CustomLog  ",
			source:       "",
			expectLog:    "CustomLog",
			expectSource: "CustomLog",
		},
		{
			name:         "empty log name fallback",
			logName:      "",
			source:       "",
			expectLog:    "Application",
			expectSource: "Application",
		},
		{
			name:         "special characters",
			logName:      "My-App_01",
			source:       "Service-Source",
			expectLog:    "My-App_01",
			expectSource: "Service-Source",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg := GenerateWindowsEventLogConfig(tt.logName, tt.source)

			expectedCreate := fmt.Sprintf("New-EventLog -LogName \"%s\" -Source \"%s\"", tt.expectLog, tt.expectSource)
			if !strings.Contains(cfg, expectedCreate) {
				t.Fatalf("event log create line missing: want %q in %q", expectedCreate, cfg)
			}

			expectedLimit := fmt.Sprintf("Limit-EventLog -LogName \"%s\"", tt.expectLog)
			if !strings.Contains(cfg, expectedLimit) {
				t.Fatalf("event log limit line missing: want %q in %q", expectedLimit, cfg)
			}

			expectedWrite := fmt.Sprintf("Write-EventLog -LogName \"%s\"", tt.expectLog)
			if !strings.Contains(cfg, expectedWrite) {
				t.Fatalf("event log write line missing: want %q in %q", expectedWrite, cfg)
			}

			if !strings.Contains(cfg, fmt.Sprintf("-Source \"%s\"", tt.expectSource)) {
				t.Fatalf("event log write source missing: want %q in %q", tt.expectSource, cfg)
			}
		})
	}
}
