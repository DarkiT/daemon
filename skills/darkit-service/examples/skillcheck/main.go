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
			service.After("network.target"),
			service.Require("postgresql.service"),
			service.Before("audit.service"),
			service.Want("redis.service"),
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
			service.OptionUserService:           false,
			service.OptionKeepAlive:             true,
			service.OptionRunAtLoad:             true,
			service.OptionKillMode:              "mixed",
			service.OptionLimitNOFILE:           65536,
			service.OptionLogOutput:             true,
			service.OptionLogDirectory:          "/var/log/app",
			service.OptionPIDFile:               "/run/app.pid",
		},
	}

	s, err := service.New(&program{}, cfg)
	if err != nil {
		log.Fatal(err)
	}

	// 控制：无参则 Run，有参则 Control
	if len(os.Args) > 1 && !service.IsValidControlAction(os.Args[1]) {
		log.Fatalf("usage: %v", service.ValidControlActions())
	}
	_, _ = service.NewConfig(service.WithName("myservice"), service.WithAfter("network.target"))
	_, _ = service.NewService(&program{}, cfg)
	_ = service.OptionUserService
	_ = service.ErrUnknownControlAction
	_ = service.ErrInvalidName
	_ = service.StatusRunning.String()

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
