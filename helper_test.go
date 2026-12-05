package service

import (
	"os"
	"path/filepath"
	"testing"
)

// mockRootInstall 让安装权限检查在测试中跳过 root 校验。
// 系统级安装测试在临时目录里模拟写入 /etc/init.d 等路径，
// 不应依赖 CI runner 的真实 uid。
func mockRootInstall(t *testing.T) {
	t.Helper()
	orig := installUID
	installUID = func() int { return 0 }
	t.Cleanup(func() { installUID = orig })
}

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
