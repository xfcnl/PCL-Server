package backup

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// seedWorld 造一个假的世界目录：world/region/r.0.mca + server.properties + logs。
func seedWorld(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("world/region/r.0.0.mca", "region-data-v1")
	write("world/level.dat", "level-data")
	write("server.properties", "motd=hello\n")
	write("logs/latest.log", "noise")
	write("session.lock", "locked")
	return dir
}

func TestCreateListRestore(t *testing.T) {
	dir := seedWorld(t)

	info, err := Create(context.Background(), dir, "测试 备份")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !strings.Contains(info.File, "manual") && !strings.HasSuffix(info.File, ".zip") {
		t.Fatalf("备份文件名异常: %s", info.File)
	}
	if info.SizeMB <= 0 {
		t.Fatalf("备份大小异常: %v", info.SizeMB)
	}

	list, err := List(dir)
	if err != nil || len(list) != 1 {
		t.Fatalf("List: %v, n=%d", err, len(list))
	}

	// 修改世界后还原，验证内容回滚
	if err := os.WriteFile(filepath.Join(dir, "world", "region", "r.0.0.mca"), []byte("corrupted!"), 0o644); err != nil {
		t.Fatal(err)
	}
	n, err := Restore(context.Background(), dir, info.File)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if n == 0 {
		t.Fatal("还原文件数为 0")
	}
	got, err := os.ReadFile(filepath.Join(dir, "world", "region", "r.0.0.mca"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "region-data-v1" {
		t.Fatalf("还原后内容不对: %q", got)
	}
}

func TestCreateSkipsNoise(t *testing.T) {
	dir := seedWorld(t)
	info, err := Create(context.Background(), dir, "t")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(info.FullPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		name := f.Name
		if strings.HasPrefix(name, "logs/") || strings.HasPrefix(name, "backups/") || strings.HasSuffix(name, ".lock") {
			t.Fatalf("备份里不应包含 %s", name)
		}
	}
}

func TestPrune(t *testing.T) {
	dir := seedWorld(t)
	for i := 0; i < 12; i++ {
		if _, err := Create(context.Background(), dir, "p"); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := List(dir)
	if len(list) != 12 {
		t.Fatalf("准备阶段应有 12 个备份，实际 %d", len(list))
	}
	removed, err := Prune(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 {
		t.Fatalf("应清理 2 个，实际 %d", len(removed))
	}
	list, _ = List(dir)
	if len(list) != 10 {
		t.Fatalf("保留策略后应剩 10 个，实际 %d", len(list))
	}
}

func TestRestoreZipSlip(t *testing.T) {
	dir := t.TempDir()
	bdir := BackupsDir(dir)
	if err := os.MkdirAll(bdir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 构造带 .. 上跳路径的恶意 zip
	zpath := filepath.Join(bdir, "evil.zip")
	zf, err := os.Create(zpath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	hdr := &zip.FileHeader{Name: `..\..\..\evil.txt`}
	if _, err := zw.CreateHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zf.Close()

	outside := filepath.Join(filepath.Dir(dir), "evil.txt")
	_, err = Restore(context.Background(), dir, "evil.zip")
	if err == nil {
		t.Fatal("zip-slip 应被拒绝")
	}
	if _, err := os.Stat(outside); err == nil {
		t.Fatal("不应在实例目录外写出文件")
	}
}
