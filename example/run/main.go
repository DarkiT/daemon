// run 展示 service.Run + 函数式选项的最简入口。
//
//	go run .                  # 前台运行，Ctrl+C 退出
//	sudo go run . install     # 安装为系统服务
//	sudo go run . status
//	sudo go run . start
//	sudo go run . stop
//	sudo go run . reinstall   # 覆盖升级已有 unit
//	sudo go run . uninstall
package main

import (
	"context"
	"log"
	"time"

	service "github.com/darkit/daemon" //nolint:depguard
)

func main() {
	err := service.Run(func(ctx context.Context) error {
		if err := service.Ready(); err != nil {
			return err
		}
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case now := <-ticker.C:
				log.Printf("running on %s at %s", service.Platform(), now.Format(time.RFC3339))
			case <-ctx.Done():
				return nil
			}
		}
	},
		service.WithName("GoServiceExampleRun"),
		service.WithDisplayName("Go Service Example (Run)"),
		service.WithDescription("用 service.Run 与函数式选项注册的跨平台示例。"),
		service.WithAfter("network.target"),
		service.WithRestart("on-failure"),
		service.WithRestartSec(3*time.Second),
		service.WithNotify(true),
	)
	if err != nil {
		log.Fatal(err)
	}
}
