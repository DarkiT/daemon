// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

var (
	cgroupFile    = "/proc/1/cgroup"       //nolint:gochecknoglobals
	mountInfoFile = "/proc/self/mountinfo" //nolint:gochecknoglobals
	dockerEnvFile = "/.dockerenv"          //nolint:gochecknoglobals
	linuxGetPPID  = os.Getppid             //nolint:gochecknoglobals
	linuxProcName = binaryName             //nolint:gochecknoglobals
)

type linuxSystemService struct {
	name        string
	detect      func() bool
	interactive func() bool
	new         func(i Interface, platform string, c *Config) (Service, error)
}

func (sc linuxSystemService) String() string {
	return sc.name
}

func (sc linuxSystemService) Detect() bool {
	return sc.detect()
}

func (sc linuxSystemService) Interactive() bool {
	return sc.interactive()
}

func (sc linuxSystemService) New(i Interface, c *Config) (Service, error) {
	return sc.new(i, sc.String(), c)
}

func init() { //nolint:gochecknoinits
	ChooseSystem(linuxSystemService{
		name:   "linux-systemd",
		detect: isSystemd,
		interactive: func() bool {
			is, _ := isInteractive()
			return is
		},
		new: newSystemdService,
	},
		linuxSystemService{
			name:   "linux-upstart",
			detect: isUpstart,
			interactive: func() bool {
				is, _ := isInteractive()
				return is
			},
			new: newUpstartService,
		},
		linuxSystemService{
			name:   "linux-procd",
			detect: isProcd,
			interactive: func() bool {
				is, _ := isInteractive()
				return is
			},
			new: newProcdService,
		},
		linuxSystemService{
			name:   "linux-openrc",
			detect: isOpenRC,
			interactive: func() bool {
				is, _ := isInteractive()
				return is
			},
			new: newOpenRCService,
		},
		linuxSystemService{
			name:   "linux-rcs",
			detect: isRCS,
			interactive: func() bool {
				is, _ := isInteractive()
				return is
			},
			new: newRCSService,
		},
		linuxSystemService{
			name:   "linux-systemv",
			detect: func() bool { return true },
			interactive: func() bool {
				is, _ := isInteractive()
				return is
			},
			new: newSystemVService,
		},
	)
}

func binaryName(pid int) (string, error) {
	statPath := fmt.Sprintf("/proc/%d/stat", pid)
	dataBytes, err := os.ReadFile(statPath)
	if err != nil {
		return "", err
	}

	// First, parse out the image name
	// /proc/<pid>/stat 的进程名被包在括号内。畸形内容（缺 '(' 或 ')'）会使
	// IndexRune 返回 -1，若不校验就会出现 low>high 的切片越界 panic。此处显式校验。
	data := string(dataBytes)
	open := strings.IndexRune(data, '(')
	if open < 0 {
		return "", fmt.Errorf("malformed stat for pid %d: missing '('", pid)
	}
	binStart := open + 1
	binEnd := strings.IndexRune(data[binStart:], ')')
	if binEnd < 0 {
		return "", fmt.Errorf("malformed stat for pid %d: missing ')'", pid)
	}
	return data[binStart : binStart+binEnd], nil
}

func isInteractive() (bool, error) {
	inContainer, err := isInContainer()
	if err != nil {
		return false, err
	}

	ppid := linuxGetPPID()
	if ppid == 1 {
		procName, err := linuxProcName(1)
		if err != nil {
			return inContainer, nil
		}
		return !isLinuxServiceManagerProcess(procName), nil
	}

	procName, err := linuxProcName(ppid)
	if err != nil {
		return true, nil
	}

	return !isLinuxServiceManagerProcess(procName), nil
}

func isLinuxServiceManagerProcess(name string) bool {
	switch strings.TrimSpace(name) {
	case "systemd", "init", "openrc-init", "procd", "runsvdir", "s6-svscan":
		return true
	default:
		return false
	}
}

// isInContainer checks if the service is being executed in docker or lxc
// container.
func isInContainer() (bool, error) {
	inContainer, err := isInContainerDockerEnv(dockerEnvFile)
	if err != nil {
		return false, err
	}
	if inContainer {
		return true, nil
	}

	inContainer, err = isInContainerCGroup(cgroupFile)
	if err != nil {
		return false, err
	}
	if inContainer {
		return true, nil
	}

	return isInContainerMountInfo(mountInfoFile)
}

func isInContainerDockerEnv(filePath string) (bool, error) {
	_, err := os.Stat(filePath)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	return false, err
}

func isInContainerMountInfo(filePath string) (bool, error) {
	const maxlines = 15 // maximum lines to scan
	f, err := os.Open(filePath)
	if err != nil {
		return false, err
	}
	defer f.Close()
	scan := bufio.NewScanner(f)

	lines := 0
	for scan.Scan() && !(lines > maxlines) {
		if strings.Contains(scan.Text(), "/docker/containers") {
			return true, nil
		}
		lines++
	}
	if err := scan.Err(); err != nil {
		return false, err
	}

	return false, nil
}

func isInContainerCGroup(cgroupPath string) (bool, error) {
	const maxlines = 5 // maximum lines to scan

	f, err := os.Open(cgroupPath)
	if err != nil {
		return false, err
	}
	defer f.Close()
	scan := bufio.NewScanner(f)

	lines := 0
	for scan.Scan() && !(lines > maxlines) {
		if strings.Contains(scan.Text(), "docker") || strings.Contains(scan.Text(), "lxc") {
			return true, nil
		}
		lines++
	}
	if err := scan.Err(); err != nil {
		return false, err
	}

	return false, nil
}

func getTemplateFunctions() map[string]interface{} {
	fns := map[string]interface{}{
		"cmd": func(s string) string {
			return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
		},
		"cmdEscape": func(s string) string {
			return strings.ReplaceAll(s, " ", `\x20`)
		},
		"shquote": shellQuote,
		"trim":    strings.TrimSpace,
		"shcmd": func(path string, args []string) string {
			return shellCommand(path, args)
		},
		// systemdEnv 安全渲染 systemd 的 Environment= 赋值。
		// 为什么需要它：systemd Environment= 是单行指令，若值中含换行(CR/LF)，
		// 换行之后的内容会被 systemd 当作 [Service] 段里新的指令解析
		// (例如注入 ExecStartPost=/bin/evil，开机以 root 执行)——这是一条指令注入路径。
		// 处理方式：先剥离 key/value 中的 CR/LF(换行无法用单行 Environment= 表达，
		// 保留即为注入面)，再对反斜杠与双引号做转义，最后用双引号包裹整条
		// "KEY=VALUE" 赋值。systemd 对双引号内的 \" 和 \\ 会正确反转义，
		// 因此该形式既安全又能被 systemd 正常解析。
		// oneline 去掉 CR/LF，避免描述/用户名字段把后续指令挤到下一行解析。
		"oneline": templateOneline,
		// kv 渲染 "Key=Value\n"；值为空则不输出。
		// 用函数自带换行，避免 {{end}}{{if}} 把两条 unit 指令粘在同一行。
		"kv": templateKV,
		"systemdEnv": func(k, v string) string {
			stripNewlines := strings.NewReplacer("\n", "", "\r", "")
			k = stripNewlines.Replace(k)
			v = stripNewlines.Replace(v)
			v = strings.ReplaceAll(v, `\`, `\\`)
			v = strings.ReplaceAll(v, `"`, `\"`)
			return `"` + k + "=" + v + `"`
		},
	}

	fns["join"] = func(items []string, sep string) string {
		return strings.Join(items, sep)
	}

	fns["concat"] = func(a, b []string) []string {
		out := make([]string, 0, len(a)+len(b))
		out = append(out, a...)
		out = append(out, b...)
		return out
	}

	return fns
}

func templateOneline(s string) string {
	return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}

// templateKV 输出 "Key=Value\n"；空值不输出，保证相邻可选指令不会粘成一行。
func templateKV(key, value string) string {
	key = templateOneline(strings.TrimSpace(key))
	value = templateOneline(strings.TrimSpace(value))
	if key == "" || value == "" {
		return ""
	}
	return key + "=" + value + "\n"
}
