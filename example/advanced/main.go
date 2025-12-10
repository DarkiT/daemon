// 高级示例：展示 StructuredDeps、TimeoutConfig 与生命周期钩子用法。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"time"

	service "github.com/darkit/daemon" //nolint:depguard
)

var (
	logger service.Logger
	errCh  chan error
)

// program 实现 service.Interface，封装生命周期钩子调用。
type program struct {
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// Start 在服务启动时被调用，应尽快返回。
func (p *program) Start(_ service.Service) error {
	if err := p.beforeStartHook(); err != nil {
		return fmt.Errorf("before start hook failed: %w", err)
	}

	p.ctx, p.cancel = context.WithCancel(context.Background())
	p.done = make(chan struct{})

	// 业务逻辑放在单独 goroutine，避免阻塞。
	go func() {
		defer close(p.done)
		if err := p.run(); err != nil {
			_ = logger.Error(err)
		}
		p.afterStopHook()
	}()

	p.afterStartHook()
	return nil
}

// run 模拟主循环，定期输出心跳，可替换为真实工作负载。
func (p *program) run() error {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	_ = logger.Infof("工作循环启动，平台=%s", service.Platform())

	for {
		select {
		case now := <-ticker.C:
			if err := p.onHeartbeat(now); err != nil {
				return err
			}
		case <-p.ctx.Done():
			_ = logger.Info("收到取消信号，准备退出")
			return nil
		}
	}
}

// Stop 在服务停止时调用，需在超时时间内返回。
func (p *program) Stop(_ service.Service) error {
	if err := p.beforeStopHook(); err != nil {
		return fmt.Errorf("before stop hook failed: %w", err)
	}

	if p.cancel != nil {
		p.cancel()
	}

	select {
	case <-p.done:
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("worker 停止超时，可能仍在清理")
	}
}

// ---------- 生命周期钩子示例 ----------

func (p *program) beforeStartHook() error {
	// 这里可以做依赖检查、配置校验等准备工作。
	_ = logger.Info("beforeStartHook: 校验配置与依赖")
	return nil
}

func (p *program) afterStartHook() {
	_ = logger.Infof("afterStartHook: 服务进入运行态，%s 模式", modeString())
}

func (p *program) beforeStopHook() error {
	_ = logger.Info("beforeStopHook: 接收到停止请求，开始收尾")
	return nil
}

func (p *program) afterStopHook() {
	_ = logger.Info("afterStopHook: 清理完成，安全退出")
}

func (p *program) onHeartbeat(now time.Time) error {
	// 在这里可以执行健康检查、上报或业务任务。
	_ = logger.Infof("心跳: %s", now.Format(time.RFC3339))
	return nil
}

// modeString 辅助输出当前运行模式。
func modeString() string {
	if service.Interactive() {
		return "交互/开发"
	}
	return "服务管理器"
}

func main() {
	svcFlag := flag.String("service", "", "控制系统服务：install|uninstall|start|stop|restart")
	flag.Parse()

	// 使用 StructuredDeps 展示跨平台依赖描述（示例名称需按实际平台调整）。
	// 对 Windows 安装服务时，请将 "network.target" 换成本机实际存在的服务名（如 "Tcpip"）。
	// Linux/systemd 通常有 network.target；若安装失败，请改成合适的目标。
	svcConfig := &service.Config{
		Name:        "GoServiceExampleAdvanced",
		DisplayName: "Go Service Example (Advanced)",
		Description: "展示 StructuredDeps、TimeoutConfig 及生命周期钩子的完整示例。",
		StructuredDeps: []service.Dependency{
			{Name: "network.target", Type: service.DependencyAfter},
			{Name: "remote-fs.target", Type: service.DependencyWant},
		},
		Timeout: service.TimeoutConfig{
			Start:   20 * time.Second,
			Stop:    10 * time.Second,
			Restart: 5 * time.Second,
		},
		Option: service.KeyValue{
			// systemd: 在主进程启动前打印一行日志，演示平台钩子。
			service.OptionExecStartPre: []string{"/bin/echo", "pre-start hook"},
			// systemd: 成功退出时继续重启，方便演示。
			service.OptionRestart:    "on-success",
			service.OptionRestartSec: 3,
		},
	}

	prg := &program{}
	svc, err := service.New(prg, svcConfig)
	if err != nil {
		log.Fatalf("create service failed: %v", err)
	}

	errCh = make(chan error, 8)
	logger, err = svc.Logger(errCh)
	if err != nil {
		log.Fatalf("init logger failed: %v", err)
	}

	go func() {
		for err := range errCh {
			log.Printf("service log error: %v", err)
		}
	}()

	if *svcFlag != "" {
		if err := service.Control(svc, *svcFlag); err != nil {
			log.Fatalf("service control (%s) failed: %v", *svcFlag, err)
		}
		return
	}

	if err := svc.Run(); err != nil {
		_ = logger.Errorf("service exit with error: %v", err)
	}
}
