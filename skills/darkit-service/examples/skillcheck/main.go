// Command skillcheck 仅用于编译期校验 darkit-service 技能文档中出现的 API 是否真实存在。
// 它不做断言、不真正安装服务，通过 `go build -tags skillcheck` 即证明技能示例可照抄。
//
//go:build skillcheck

package main

import (
	"context"
	"log"
	"os"
	"time"

	service "github.com/darkit/daemon"
)

type program struct{}

func (p *program) Start(s service.Service) error { go p.run(); return nil }
func (p *program) Stop(s service.Service) error  { return nil }
func (p *program) run()                          {}

func main() {
	cfg := &service.Config{
		Name:              "myservice",
		DisplayName:       "My Service",
		Description:       "示例服务",
		UserName:          "svc",
		Arguments:         []string{"-f", "/etc/app.conf"},
		WorkingDirectory:  "/var/lib/app",
		EnvVars:           map[string]string{"ENV": "prod"},
		Timeout:           service.TimeoutConfig{Start: 30 * time.Second, Stop: 20 * time.Second, Restart: 5 * time.Second},
		AllowSudoFallback: true,
		StructuredDeps: []service.Dependency{
			{Name: "network.target", Type: service.DependencyAfter},
			{Name: "postgresql.service", Type: service.DependencyRequire},
			{Name: "audit.service", Type: service.DependencyBefore},
			{Name: "redis.service", Type: service.DependencyWant},
		},
		Option: service.KeyValue{
			service.OptionRestart:               "on-failure",
			service.OptionRestartSec:            "30s",
			service.OptionStartLimitBurst:       3,
			service.OptionStartLimitIntervalSec: 60,
			service.OptionExecStartPre:          []string{"/opt/pre.sh"},
			service.OptionExecStartPost:         []string{"/opt/post.sh"},
			service.OptionExecStopPost:          []string{"/opt/cleanup.sh"},
			service.OptionOnFailureUnit:         "alert@%n.service",
			service.OptionPreStartScript:        "",
			service.OptionPostStopScript:        "",
			"UserService":                       false,
			"KeepAlive":                         true,
			"RunAtLoad":                         true,
			"KillMode":                          "mixed",
			"LimitNOFILE":                       65536,
			"LogOutput":                         true,
			"LogDirectory":                      "/var/log/app",
			"PIDFile":                           "/run/app.pid",
		},
	}

	s, err := service.New(&program{}, cfg)
	if err != nil {
		log.Fatal(err)
	}

	// 控制
	if len(os.Args) > 1 {
		action := os.Args[1]
		if !service.IsValidControlAction(action) {
			log.Fatalf("usage: %v", service.ValidControlActions())
		}
		if err := service.Control(s, action); err != nil {
			log.Fatal(err)
		}
		return
	}

	// 状态
	if st, err := s.Status(); err == nil {
		switch st {
		case service.StatusRunning, service.StatusStopped, service.StatusUnknown:
		}
	}
	_ = service.ErrNotInstalled
	_ = s.Platform()
	_ = s.String()

	// 动作常量
	_ = []string{
		service.ControlActionInstall, service.ControlActionUninstall,
		service.ControlActionStart, service.ControlActionStop, service.ControlActionRestart,
	}

	// ServiceRunner 模式
	runner := service.NewServiceRunner(func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	})
	_, _ = service.New(runner, cfg)

	if err := s.Run(); err != nil {
		log.Fatal(err)
	}
}
