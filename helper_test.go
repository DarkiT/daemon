package service

import (
	"os"
	"path/filepath"
	"testing"
)

// writeExecutable 在测试目录下创建可执行脚本。
func writeExecutable(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

type stubInterface struct {
	startErr error
	stopErr  error
	startN   int
	stopN    int
}

func (s *stubInterface) Start(Service) error {
	s.startN++
	return s.startErr
}

func (s *stubInterface) Stop(Service) error {
	s.stopN++
	return s.stopErr
}
