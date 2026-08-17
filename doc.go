// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

// Package service 提供跨平台服务（守护进程）管理框架。
//
// 它统一封装 Windows Service、Linux 各类 service manager 与 macOS launchd
// 的安装、启动、停止、重启、状态查询和运行时生命周期。
//
// 新代码建议优先使用 package 级 Run / NewConfig / NewService：
//
//	err := service.Run(func(ctx context.Context) error {
//	    <-ctx.Done()
//	    return nil
//	}, service.WithName("myservice"), service.WithAfter("network.target"))
//
// 也可用 Runner 配合 NewFromRunner，或 NewServiceRunner 创建函数式服务。
// 详细用法与平台能力差异见 README。
package service // import "github.com/darkit/daemon"
