package service

import "strings"

// shellEscape 转义环境变量值用于 shell 脚本（双引号包裹）。
// 双引号上下文需要转义的字符：$ " \ `
func shellEscape(val string) string {
	// 必须先转义单个反斜杠再转义引号，否则后续插入的转义反斜杠会被二次转义。
	// 修正前误把「两个连续反斜杠」当匹配目标(`\\`->`\\\\`)，导致单个反斜杠(如值以 \ 结尾)未被转义，
	// 生成的 export KEY="...\" 闭引号被吞掉，脚本损坏乃至 root 下命令注入。
	val = strings.ReplaceAll(val, `\`, `\\`)
	val = strings.ReplaceAll(val, "\"", "\\\"")
	val = strings.ReplaceAll(val, "$", "\\$")
	val = strings.ReplaceAll(val, "`", "\\`")
	return "\"" + val + "\""
}

// shellQuote 保留旧命名，内部调用 shellEscape。
func shellQuote(val string) string {
	return shellEscape(val)
}

// shellQuoteForCommand 返回可直接放入 su -c "..." 的片段。
// 形如 \"arg\"，对必要字符做最小转义，避免双重转义。
func shellQuoteForCommand(val string) string {
	val = strings.ReplaceAll(val, `\`, `\\`)
	val = strings.ReplaceAll(val, "\"", "\\\"")
	val = strings.ReplaceAll(val, "$", "\\$")
	val = strings.ReplaceAll(val, "`", "\\`")
	return "\\\"" + val + "\\\""
}

// shellCommand 生成可安全嵌入 su -c "..." 的 exec 命令串。
func shellCommand(path string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, shellQuoteForCommand(path))
	for _, arg := range args {
		parts = append(parts, shellQuoteForCommand(arg))
	}
	return "exec " + strings.Join(parts, " ")
}
