package service_test

import (
	"context"
	"fmt"
	"time"

	service "github.com/darkit/daemon" //nolint:depguard
)

type exampleRunner struct{}

func (exampleRunner) Run(ctx context.Context) error {
	for i := 0; i < 3; i++ {
		fmt.Printf("working %d\n", i+1)
		time.Sleep(10 * time.Millisecond)
	}
	return nil
}

// Example_runnerBasic 展示使用 NewServiceRunner 快速构建服务。
func Example_runnerBasic() {
	runner := service.NewServiceRunner(func(ctx context.Context) error {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()

		for i := 0; i < 3; i++ {
			select {
			case <-ticker.C:
				fmt.Printf("tick %d\n", i+1)
			case <-ctx.Done():
				return nil
			}
		}
		return nil
	})

	// 直接调用 RunFunc 模拟运行。
	_ = runner.RunFunc(context.Background())

	// Output:
	// tick 1
	// tick 2
	// tick 3
}

// Example_runnerInterface 展示实现 Runner 接口。
func Example_runnerInterface() {
	var svc service.Runner = &exampleRunner{}
	_ = svc.Run(context.Background())

	// Output:
	// working 1
	// working 2
	// working 3
}

// Example_configOptions 展示函数式选项构造跨平台配置。
func Example_configOptions() {
	cfg, err := service.NewConfig(
		service.WithName("demo"),
		service.WithDisplayName("Demo Service"),
		service.WithAfter("network.target"),
		service.WithRequire("postgresql"),
		service.WithRestart("on-failure"),
		service.WithUserService(false),
	)
	if err != nil {
		fmt.Println("config error")
		return
	}
	fmt.Println(cfg.Name, len(cfg.StructuredDeps))

	// Output:
	// demo 2
}

// Example_runnerWithTimeout 展示自定义超时配置。
func Example_runnerWithTimeout() {
	runner := service.NewServiceRunner(func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})

	// 自定义超时
	runner.StartTimeout = 5 * time.Second
	runner.StopTimeout = 3 * time.Second

	fmt.Println("配置完成")

	// Output:
	// 配置完成
}
