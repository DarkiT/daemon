// 发行版容器里的 systemctl 桩：按生成的 unit 真正拉起/停止进程，
// 并在 Type=notify 时接收 READY=1，供 e2e 验证控制路径。
package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	logPath    = "/tmp/systemctl.log"
	unitDir    = "/etc/systemd/system"
	pidDir     = "/run/e2e-svc"
	notifySock = "/tmp/e2e-notify.sock"
	notifyOK   = "/tmp/e2e-notify.ok"
)

func main() {
	args := os.Args[1:]
	logf(strings.Join(args, " "))
	if err := dispatch(args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func dispatch(args []string) error {
	if len(args) == 0 {
		return nil
	}
	if args[0] == "--version" {
		fmt.Println("systemd 255 (e2e-stub)")
		return nil
	}
	action, unit := parseAction(args)
	switch action {
	case "enable", "disable", "daemon-reload":
		return nil
	case "start":
		return startUnit(unit)
	case "stop":
		return stopUnit(unit)
	case "restart":
		_ = stopUnit(unit)
		return startUnit(unit)
	case "is-active":
		if running(unit) {
			fmt.Println("active")
			return nil
		}
		fmt.Println("inactive")
		os.Exit(3)
	case "list-unit-files":
		name := unit
		if name == "" && len(args) > 0 {
			name = args[len(args)-1]
		}
		if _, err := os.Stat(filepath.Join(unitDir, name)); err == nil {
			fmt.Printf("%s enabled\n", name)
		}
		return nil
	default:
		return nil
	}
	return nil
}

func parseAction(args []string) (action, unit string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--user" || a == "-t" || a == "service" {
			if a == "-t" {
				i++
			}
			continue
		}
		if action == "" {
			action = a
			continue
		}
		if unit == "" && !strings.HasPrefix(a, "-") {
			unit = a
		}
	}
	return action, unit
}

func startUnit(unit string) error {
	if unit == "" {
		return fmt.Errorf("start: missing unit")
	}
	if running(unit) {
		return nil
	}
	execStart, typ, err := parseUnit(unit)
	if err != nil {
		return err
	}
	fields := strings.Fields(execStart)
	if len(fields) == 0 {
		return fmt.Errorf("empty ExecStart in %s", unit)
	}
	cmd := exec.Command(fields[0], fields[1:]...)
	logFile, err := os.OpenFile("/tmp/e2e-svc.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if typ == "notify" {
		_ = os.Remove(notifyOK)
		conn, err := openNotifySocket()
		if err != nil {
			return err
		}
		cmd.Env = append(os.Environ(), "NOTIFY_SOCKET="+notifySock)
		go readNotify(conn)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(pidFile(unit), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644); err != nil {
		return err
	}
	if typ == "notify" {
		waitNotify(3 * time.Second)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func stopUnit(unit string) error {
	pid, err := readPID(unit)
	if err != nil {
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err == nil {
		_ = proc.Signal(os.Interrupt)
		time.Sleep(200 * time.Millisecond)
		_ = proc.Kill()
	}
	_ = os.Remove(pidFile(unit))
	return nil
}

func running(unit string) bool {
	pid, err := readPID(unit)
	if err != nil {
		return false
	}
	return processExists(pid)
}

func processExists(pid int) bool {
	_, err := os.Stat(fmt.Sprintf("/proc/%d", pid))
	return err == nil
}

func readPID(unit string) (int, error) {
	b, err := os.ReadFile(pidFile(unit))
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(b)))
}

func pidFile(unit string) string {
	return filepath.Join(pidDir, unit+".pid")
}

func parseUnit(unit string) (execStart, typ string, err error) {
	data, err := os.ReadFile(filepath.Join(unitDir, unit))
	if err != nil {
		return "", "", err
	}
	typ = "simple"
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "ExecStart="):
			execStart = strings.TrimPrefix(line, "ExecStart=")
		case strings.HasPrefix(line, "Type="):
			typ = strings.TrimPrefix(line, "Type=")
		}
	}
	if execStart == "" {
		return "", "", fmt.Errorf("ExecStart not found in %s", unit)
	}
	return execStart, typ, nil
}

func openNotifySocket() (*net.UnixConn, error) {
	_ = os.Remove(notifySock)
	return net.ListenUnixgram("unixgram", &net.UnixAddr{Name: notifySock, Net: "unixgram"})
}

func readNotify(conn *net.UnixConn) {
	defer conn.Close()
	buf := make([]byte, 256)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, err := conn.Read(buf)
	if err != nil {
		return
	}
	if strings.Contains(string(buf[:n]), "READY=1") {
		_ = os.WriteFile(notifyOK, []byte("READY=1\n"), 0o644)
	}
}

func waitNotify(d time.Duration) {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(notifyOK); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func logf(line string) {
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(f, line)
	_ = f.Close()
}
