// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

// 本文件刻意不带平台约束：rc.d 脚本模板与参数转义不依赖 OpenBSD 的 syscall，
// 放在中性文件里才能在任意平台跑单元测试（渲染结果逐字校验），
// 否则测试只能在 OpenBSD 机器上执行。
package service

import (
	"strings"
	"text/template"
	"time"
)

// quoteArgs 把启动参数转成可安全嵌入 rc.d 脚本的单行形式。
// 每个参数单独加双引号并转义 shell 特殊字符，避免参数里的空格或 $( ) 被脚本解释。
func quoteArgs(args []string) string {
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		quoted = append(quoted, shellQuote(arg))
	}
	return strings.Join(quoted, " ")
}

// rcDscript 是 OpenBSD rc.d(8) 脚本模板。
//
// rc_bg=YES 必须设置：rc.subr 的默认 rc_start 是前台执行，只有置位后才会把
// 进程放到后台，否则 rcctl start 会一直阻塞在守护进程上。
// daemon_logger 让 stdout/stderr 经 logger(1) 落到 syslog。
var rcDscript = `#!/bin/ksh

daemon={{.Path}}
daemon_flags={{.Args}}
{{if .UserName}}daemon_user={{.UserName}}
{{end}}{{if .WorkingDirectory}}daemon_execdir={{.WorkingDirectory}}
{{end}}{{if .Timeout.Start}}daemon_timeout={{seconds .Timeout.Start}}
{{end}}daemon_logger="daemon.info"

. /etc/rc.d/rc.subr

rc_bg=YES
rc_reload=NO

rc_cmd $1
`

// openBSDTemplate 构造 rc.d 脚本模板；custom 非空时用调用方提供的模板体。
// 抽成中性函数便于在任意平台对渲染结果做逐字断言。
func openBSDTemplate(custom string) *template.Template {
	funcs := template.FuncMap{
		"seconds": func(d time.Duration) int64 { return int64(d / time.Second) },
	}
	if custom != "" {
		return template.Must(template.New("").Funcs(funcs).Parse(custom))
	}
	return template.Must(template.New("").Funcs(funcs).Parse(rcDscript))
}
