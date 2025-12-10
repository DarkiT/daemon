//go:build linux || darwin || solaris || aix || freebsd

package service

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// helperCommand returns command/args that trigger TestHelperProcess.
func helperCommand(mode string, extra ...string) (string, []string) {
	args := append([]string{"-test.run=TestHelperProcess", "--", mode}, extra...)
	return os.Args[0], args
}

func TestHelperProcess(t *testing.T) { //nolint:revive
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	idx := 0
	for i, a := range os.Args {
		if a == "--" {
			idx = i
			break
		}
	}
	if idx == 0 || len(os.Args) <= idx+1 {
		fmt.Fprintln(os.Stderr, "missing mode")
		os.Exit(2)
	}

	mode := os.Args[idx+1]
	switch mode {
	case "success":
		fmt.Print("ok")
		os.Exit(0)
	case "exit3":
		fmt.Fprintln(os.Stderr, "bad")
		os.Exit(3)
	case "stdout":
		fmt.Print(strings.Join(os.Args[idx+2:], " "))
		os.Exit(0)
	default:
		os.Exit(1)
	}
}

func TestRunCommandSuccess(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	cmd, args := helperCommand("success")
	exit, out, err := runCommand(cmd, true, args...)
	if err != nil || exit != 0 || out != "ok" {
		t.Fatalf("unexpected result exit=%d out=%q err=%v", exit, out, err)
	}
}

func TestRunCommandMissing(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	if _, _, err := runCommand("definitely-missing-command", false); err == nil {
		t.Fatalf("expected error for missing command")
	}
}

func TestRunCommandExitStatus(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	cmd, args := helperCommand("exit3")
	exit, _, err := runCommand(cmd, false, args...)
	if exit != 3 {
		t.Fatalf("expected exit 3, got %d", exit)
	}
	if err == nil {
		t.Fatalf("expected error")
	}
}

func TestRunCommandStdoutRead(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	cmd, args := helperCommand("stdout", "hello", "world")
	exit, out, err := runCommand(cmd, true, args...)
	if err != nil || exit != 0 || out != "hello world" {
		t.Fatalf("unexpected stdout result exit=%d out=%q err=%v", exit, out, err)
	}
}
