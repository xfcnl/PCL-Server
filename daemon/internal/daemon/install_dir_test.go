package daemon

import (
	"path/filepath"
	"testing"
)

func TestResolveInstallDir(t *testing.T) {
	// 留空 → 默认根目录下的 <实例名>
	got, err := resolveInstallDir("", "my server")
	if err != nil {
		t.Fatalf("空目录应使用默认值，却报错: %v", err)
	}
	want := filepath.Join(DefaultServersRoot(), "my server")
	if got != want {
		t.Fatalf("默认目录 = %q，期望 %q", got, want)
	}

	// 绝对路径 → 原样（Clean 后）使用
	abs := filepath.Join(t.TempDir(), "custom-server")
	got, err = resolveInstallDir(abs, "ignored-name")
	if err != nil {
		t.Fatalf("绝对路径不应报错: %v", err)
	}
	if got != abs {
		t.Fatalf("自定义目录 = %q，期望 %q", got, abs)
	}

	// 相对路径 → 拒绝
	if _, err := resolveInstallDir("relative/path", "x"); err == nil {
		t.Fatal("相对路径应被拒绝")
	}
}
